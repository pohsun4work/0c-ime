package session

import (
	"fmt"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func TestGridCrossesPagesInSameColumn(t *testing.T) {
	for _, cols := range []int{2, 3, 4, 5} {
		for _, tc := range []struct {
			count, at int
			key       string
			want      int
		}{
			{24, 9 / cols * cols, proto.KeyDown, 10},
			{24, 11, proto.KeyUp, min(9/cols*cols+1, 9)},
			{12, 9, proto.KeyDown, min(10+9%cols, 11)}, // missing column clamps to the last item
		} {
			t.Run(fmt.Sprintf("%d/%d/%s", cols, tc.at, tc.key), func(t *testing.T) {
				s := newSession()
				s.CandidateColumns = cols
				items := make([]string, tc.count)
				for i := range items {
					items[i] = fmt.Sprint(i)
				}
				s.openSymbols(items, 0, 0, false)
				s.cand.cursor = tc.at
				key(s, tc.key)
				if s.cand.cursor != tc.want {
					t.Fatalf("cursor=%d, want %d", s.cand.cursor, tc.want)
				}
			})
		}
	}
}

func TestGridWordLengthBoundariesPreserveAnchor(t *testing.T) {
	for _, before := range []bool{false, true} {
		s := cursorSession()
		s.CandidateColumns, s.CandidateBeforeCursor = 5, before
		symbolSyl(s, "ㄈㄥ")
		symbolSyl(s, "ㄐㄧㄥˇ")
		if !before {
			key(s, proto.KeyLeft)
			key(s, proto.KeyLeft)
		}
		// ↓ 先開游標旁那個字，Tab 換成整個詞（P8）。
		single := 0
		if before {
			single = 1
		}
		cursorRange(t, key(s, proto.KeyDown), single, 1)
		snap := key(s, proto.KeyTab)
		cursorRange(t, snap, 0, 2)
		// 一列放得下整份清單：↓ 繞回第一個、↑ 繞到最後一個，都不換詞長。
		snap = key(s, proto.KeyDown)
		cursorRange(t, snap, 0, 2)
		if snap.Candidates.Highlight != 0 {
			t.Fatal("wrapping must start at the first candidate")
		}
		snap = key(s, proto.KeyUp)
		cursorRange(t, snap, 0, 2)
		if s.cand.cursor != len(s.cand.items)-1 {
			t.Fatal("up must wrap to the last candidate of the same length")
		}
	}
}

func TestGridPaletteWrapsAndHorizontalKeysStayInRow(t *testing.T) {
	for _, kind := range []string{"emoji", "kaomoji"} {
		s := paletteSession()
		s.openEmoji(kind)
		s.cand.cursor = len(s.cand.items) - 1
		key(s, proto.KeyDown)
		if s.cand.cursor != 0 {
			t.Fatal("palette must wrap to its first item")
		}
		key(s, proto.KeyLeft)
		if s.cand.cursor != 0 {
			t.Fatal("left must stay in row")
		}
		key(s, proto.KeyUp)
		if s.cand.cursor != len(s.cand.items)-1 {
			t.Fatal("palette must wrap to its last item")
		}
		s.cand.cursor = s.candidateColumns() - 1
		key(s, proto.KeyRight)
		if s.cand.cursor != s.candidateColumns()-1 {
			t.Fatal("right must stay in row")
		}
	}
}

func TestCandidateTitleNamesReplacementAndWordLengthShortcut(t *testing.T) {
	for _, columns := range []int{1, 5} {
		s := cursorSession()
		s.CandidateColumns = columns
		symbolSyl(s, "ㄈㄥ")
		symbolSyl(s, "ㄐㄧㄥˇ")
		key(s, proto.KeyLeft)
		key(s, proto.KeyLeft)
		key(s, proto.KeyDown)
		cursorChoose(t, s, key(s, proto.KeyTab), "風景")
		single := key(s, proto.KeyDown)
		if single.Candidates.Title != "修改「風」 · Tab 切換詞長" {
			t.Fatalf("single-character heading: %q", single.Candidates.Title)
		}
		first := key(s, proto.KeyTab)
		if first.Candidates.Title != "修改「風景」 · Tab 切換詞長" {
			t.Fatalf("whole-word heading: %q", first.Candidates.Title)
		}
		selected := cursorChoose(t, s, first, "風景")
		if selected.Text() != first.Text() || selected.Commit != "" {
			t.Fatal("showing range must not change the composition")
		}
	}
}

func TestCandidateTitleAfterRawPhoneticPrefix(t *testing.T) {
	s := cursorSession()
	s.CandidateBeforeCursor = true
	// A missing reading may reach the fallback through restored/edited composition.
	s.insert(zhuyin.Syllable("ㄗㄨˇ")) // one syllable displays several runes
	s.insert(zhuyin.Syllable("ㄈㄥ"))
	snap := key(s, proto.KeyDown)
	cursorRange(t, snap, 1, 1)
	if snap.Candidates.Title != "修改「ㄈㄥ」" { // ㄗㄨˇㄈㄥ 不是詞，Tab 換不到別的詞長
		t.Fatalf("range after multi-rune phonetic prefix: %q (preedit %q)", snap.Candidates.Title, snap.Text())
	}
}
