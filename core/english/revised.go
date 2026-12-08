package english

import (
	"errors"
	"slices"
)

// AddedWeight 是 Revised 加進來、原本不在字典裡的詞的權重：ESDB size 50 的常用詞那一級（englishpack 的 esdbRankedWeight）。
const AddedWeight = 39

// Revised 回傳加上 add、拿掉 remove 的詞頻字典，其餘詞的權重、寫法、縮寫與台灣常用英文照舊。
// 加進來的詞照常推薦，混打也認得（不算只來自語料的詞）；原本就有的保留權重。只接受桌面的詞頻字典（NewRanked、資料包格式 2）。
func (d *Dictionary) Revised(add, remove []string) (*Dictionary, error) {
	if !d.Ranked() || d.col != nil {
		return nil, errors.New("只能修改詞頻字典")
	}
	entries := make([]Entry, 0, len(d.words)+len(add))
	for i, w := range d.words {
		if slices.Contains(remove, w.Text) {
			continue
		}
		e := Entry{Text: w.Text, Weight: w.Weight, NoSuggest: d.noSuggest[i], Protected: d.protected[i], CorpusOnly: d.corpusOnly[i]}
		if common := d.common(i); common != w.Text {
			e.Display = common
		}
		if slices.Contains(add, w.Text) {
			e.NoSuggest, e.CorpusOnly = false, false
		}
		entries = append(entries, e)
	}
	for _, text := range add {
		if _, ok := d.lookup(text); !ok {
			entries = append(entries, Entry{Text: text, Weight: AddedWeight})
		}
	}
	return NewRanked(entries)
}
