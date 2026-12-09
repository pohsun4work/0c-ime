package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// positionalKeysSession 收 #274 要用的讀音，每個讀音再補 12 個同音字，同音字超過一頁（真實資料包的 ㄅㄛˊ 有 149 個）。
func positionalKeysSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	add := func(w, r string, p float64) {
		lex.Add(lexicon.Entry{Surface: w, Reading: zhuyin.ParseReading(r), PRW: 1})
		sys.SetUni(w, p)
	}
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"博", "ㄅㄛˊ", 5e-4}, {"的", "ㄉㄜ˙", 1.6e-2}, {"定", "ㄉㄧㄥˋ", 4e-4}, {"外", "ㄨㄞˋ", 3e-4}, {"見", "ㄐㄧㄢˋ", 4e-4},
		{"我", "ㄨㄛˇ", 2e-3}, {"好", "ㄏㄠˇ", 1e-3}, {"至", "ㄓˋ", 5e-4}, {"跌", "ㄉㄧㄝ", 1e-4}, {"好的", "ㄏㄠˇ ㄉㄜ˙", 5e-4},
	} {
		add(e.w, e.r, e.p)
	}
	// 同音字用私用區字元當詞面，機率都比上面的字低，排在第一個之後
	next := rune(0xE000)
	for _, r := range []string{"ㄅㄛˊ", "ㄉㄜ˙", "ㄉㄧㄥˋ", "ㄨㄞˋ", "ㄐㄧㄢˋ", "ㄨㄛˇ", "ㄓˋ", "ㄉㄧㄝ"} {
		for i := range 12 {
			add(string(next), r, 1e-5/float64(i+1))
			next++
		}
	}
	s := New(personal.NewModel(lex, sys))
	var words []english.Word
	for _, w := range []string{"a", "hello"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	s.English = english.New(words)
	return s
}

// 中英混打出的字（照位置組的 i16 博、k27 的，照順序打的 ji3 我，數字鍵的 54 至）按 ↓，第一個是畫面上的字，
// 最後是注音、原按鍵，選了變回原按鍵。
func TestMixedRawKeysLast(t *testing.T) {
	for _, tc := range []struct{ keys, first, raw, commit string }{
		{"i16", "博", "i16", "i16"}, {"k27", "的", "k27", "k27"}, {"u2/4", "定", "u2/4", "u2/4"}, {"2/u4", "定", "2/u4", "2/u4"},
		{"9j4", "外", "9j4", "9j4"}, {"ur04", "見", "ur04", "ur04"}, {"u2, ", "跌", "u2, ", "u2, "},
		{"ji3k27", "的", "k27", "我k27"}, {"ji3", "我", "ji3", "ji3"}, {"54", "至", "54", "54"},
	} {
		s := positionalKeysSession()
		mixedType(s, tc.keys)
		key(s, proto.KeyDown)
		got := texts(allItems(s))
		if len(got) < 3 || got[0] != tc.first || got[len(got)-1] != tc.raw || zhuyin.ClassOf([]rune(got[len(got)-2])[0]) == zhuyin.None {
			t.Errorf("%q 按 ↓：%q，要第一個 %s、最後是注音、%q", tc.keys, got, tc.first, tc.raw)
			continue
		}
		pickText(t, s, tc.raw)
		if commit := key(s, proto.KeyEnter).Commit; commit != tc.commit {
			t.Errorf("%q 選原按鍵後提交 %q，要 %q", tc.keys, commit, tc.commit)
		}
	}
}

// 照位置組出的字在詞裡（cl3k27 的「好的」）時，↓ 開的詞清單最後是整串原按鍵，Tab 換到的單字清單最後是 k27。
func TestMixedRawKeysLastInWord(t *testing.T) {
	s := positionalKeysSession()
	mixedType(s, "cl3k27")
	key(s, proto.KeyDown)
	if got := texts(allItems(s)); len(got) < 2 || got[0] != "好的" || got[len(got)-1] != "cl3k27" {
		t.Errorf("cl3k27 按 ↓：%q，要第一個 好的、最後一個 cl3k27", got)
	}
	key(s, proto.KeyTab)
	if got := texts(allItems(s)); len(got) < 2 || got[0] != "的" || got[len(got)-1] != "k27" {
		t.Fatalf("cl3k27 按 ↓ Tab：%q，要第一個 的、最後一個 k27", got)
	}
}
