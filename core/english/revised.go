package english

import (
	"cmp"
	"slices"
)

// Revised 回傳加上 add、拿掉 remove、改用 prior 排序的字典。不推薦的標記照舊，加進來的詞照常推薦；
// NearCommon 照樣看原本的先驗。原本是詞頻字典時，Mixed 照樣藏只來自語料的短詞（#358）。
func (d *Dictionary) Revised(add, remove []string, prior func(text string) float64) *Dictionary {
	if d == nil {
		return nil
	}
	words := make([]Word, 0, len(d.words)+len(add))
	var blocked []string
	for i, w := range d.words {
		if slices.Contains(remove, w.Text) {
			continue
		}
		words = append(words, Word{w.Text, prior(w.Text)})
		if d.noSuggest[i] && !slices.Contains(add, w.Text) {
			blocked = append(blocked, w.Text)
		}
	}
	for _, text := range add {
		words = append(words, Word{text, prior(text)})
	}
	r := NewFiltered(words, blocked)
	r.priors = cmp.Or(d.priors, d)
	if d.Ranked() {
		// 詞頻字典的混打視圖（Mixed）照樣藏只來自語料的短詞；加進來的詞不藏。
		corpus := map[string]bool{}
		for i, w := range d.words {
			if d.corpusOnly[i] && !slices.Contains(add, w.Text) {
				corpus[w.Text] = true
			}
		}
		r.corpusOnly = make([]bool, len(r.words))
		for i, w := range r.words {
			r.corpusOnly[i] = corpus[w.Text]
		}
		r.buildMixed()
	}
	return r
}

// PriorsRanked：NearCommon 看的先驗是詞頻字典（Revised 換過排序的也算）。
func (d *Dictionary) PriorsRanked() bool { return d != nil && cmp.Or(d.priors, d).Ranked() }
