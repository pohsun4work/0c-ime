package english

import (
	"errors"
	"slices"
)

// Revised 回傳加上 add、拿掉 remove 的詞頻字典，其餘詞的權重、寫法、縮寫與台灣常用英文照舊。
// 加進來的詞照常推薦，混打也認得（不算只來自語料的詞），權重至少是 weight。只接受桌面的詞頻字典（NewRanked、資料包格式 2）。
func (d *Dictionary) Revised(add, remove []string, weight float64) (*Dictionary, error) {
	if !d.Ranked() || d.col != nil {
		return nil, errors.New("只能修改詞頻字典")
	}
	drop := map[string]bool{}
	for _, text := range remove {
		drop[text] = true
	}
	promote := map[string]bool{}
	var fresh []string // 原本沒有的詞，照字典序併進去
	for _, text := range add {
		if _, ok := d.lookup(text); ok {
			promote[text] = true
		} else {
			fresh = append(fresh, text)
		}
	}
	slices.Sort(fresh)
	r := newRanked(len(d.words) + len(fresh))
	display := 0 // displayAt 遞增，跟著 i 走
	for i, w := range d.words {
		for len(fresh) > 0 && fresh[0] < w.Text {
			if err := r.addRanked(Entry{Text: fresh[0], Weight: weight}); err != nil {
				return nil, err
			}
			fresh = fresh[1:]
		}
		if drop[w.Text] {
			continue
		}
		e := Entry{Text: w.Text, Weight: w.Weight, NoSuggest: d.noSuggest[i], Protected: d.protected[i], CorpusOnly: d.corpusOnly[i]}
		for display < len(d.displayAt) && int(d.displayAt[display]) < i {
			display++
		}
		if display < len(d.displayAt) && int(d.displayAt[display]) == i {
			e.Display = d.display[display]
		}
		if promote[w.Text] {
			e.Weight, e.NoSuggest, e.CorpusOnly = max(e.Weight, weight), false, false
		}
		if err := r.addRanked(e); err != nil {
			return nil, err
		}
	}
	for _, text := range fresh {
		if err := r.addRanked(Entry{Text: text, Weight: weight}); err != nil {
			return nil, err
		}
	}
	return r.finishRanked()
}
