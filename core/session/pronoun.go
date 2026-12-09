package session

import (
	"slices"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/personal"
)

// applyPronounHabit 讓顯示路徑的代名詞性別只依使用者習慣（見 personal/pronoun.go）：
// 統計解碼或神經選字因語境選了「她」「妳」而沒有習慣支持時改回中性字，
// 有習慣支持而顯示中性字時改成變體。本次組字中手選的位置不動。
func (s *Session) applyPronounHabit() {
	s.path = s.pronounPath(s.path)
}

// pronounPath 回傳依習慣調整代名詞後的路徑；沒有變動時回傳原切片。
func (s *Session) pronounPath(path []decode.Seg) []decode.Seg {
	var segs []personal.Seg
	var index []int
	for i, g := range path {
		if !s.literals[g.Start] {
			segs = append(segs, personal.Seg{Word: g.Word, Start: g.Start, End: g.End, Partial: g.Partial})
			index = append(index, i)
		}
	}
	out, cloned := path, false
	for _, site := range s.model.PronounSites(segs) {
		g := segs[site.Seg]
		if s.lockedAt(g.Start + site.Offset) {
			continue
		}
		if s.model.PronounVariant(site.Neutral, site.Cues) == site.Variant {
			continue
		}
		if !cloned {
			out, cloned = slices.Clone(path), true
		}
		i := index[site.Seg]
		out[i].Word = personal.SwapPronoun(out[i].Word, site.Offset)
	}
	return out
}

func (s *Session) lockedAt(pos int) bool {
	for at, lock := range s.locks {
		if at <= pos && pos < at+lock.Len {
			return true
		}
	}
	return false
}

// orderPronounCandidates 讓候選視窗中同組代名詞的兩種寫法依習慣排列：沒有習慣時中性字在前，
// 免得開候選直接確認就選到語境猜的「她」。使用者選過而釘選的字不移動。
func (s *Session) orderPronounCandidates(items []decode.Candidate, pos, length int, pinned func(string) bool) {
	var segs []personal.Seg
	for _, g := range s.path {
		if !s.literals[g.Start] && (g.End <= pos || g.Start >= pos+length) {
			segs = append(segs, personal.Seg{Word: g.Word, Start: g.Start, End: g.End, Partial: g.Partial})
		}
	}
	at := map[string]int{}
	for i, c := range items {
		at[c.Entry.Surface] = i
	}
	for i := range items {
		w := items[i].Entry.Surface
		probe := append(slices.Clone(segs), personal.Seg{Word: w, Start: pos, End: pos + length})
		for _, site := range s.model.PronounSites(probe) {
			if site.Seg != len(probe)-1 {
				continue
			}
			j, ok := at[personal.SwapPronoun(w, site.Offset)]
			if !ok || j < i || pinned(w) {
				break // 只從排在前面的那一個處理
			}
			if s.model.PronounVariant(site.Neutral, site.Cues) != site.Variant {
				items[i], items[j] = items[j], items[i]
				at[items[i].Entry.Surface], at[items[j].Entry.Surface] = i, j
			}
			break
		}
	}
}
