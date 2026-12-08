package english

import "testing"

func TestRevisedRankedKeepsMixedView(t *testing.T) {
	d, err := NewRanked([]Entry{
		{Text: "dk", Weight: 5, CorpusOnly: true},
		{Text: "png", Weight: 5, CorpusOnly: true},
		{Text: "help", Weight: 80},
		{Text: "www", Weight: 9, CorpusOnly: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := d.Revised([]string{"png"}, nil, func(string) float64 { return 1 })
	for _, c := range []struct {
		word         string
		full, hidden bool
	}{{"dk", true, true}, {"www", true, true}, {"png", true, false}, {"help", true, false}} {
		if r.Has(c.word) != c.full || r.Mixed().Has(c.word) == c.hidden {
			t.Errorf("%s：完整 %v、混打 %v", c.word, r.Has(c.word), r.Mixed().Has(c.word))
		}
	}
	if !r.PriorsRanked() || r.Ranked() {
		t.Fatal("排序換掉了，NearCommon 的先驗仍是詞頻字典")
	}
}
