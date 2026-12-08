package english

import "testing"

func TestRevisedKeepsRankedData(t *testing.T) {
	d, err := NewRanked([]Entry{
		{Text: "ck", Weight: 10},
		{Text: "dk", Weight: 5, CorpusOnly: true},
		{Text: "help", Weight: 80},
		{Text: "iphone", Display: "iPhone", Weight: 86, Protected: true},
		{Text: "jpg", Weight: 5, CorpusOnly: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Revised([]string{"jpg", "png"}, []string{"ck"})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Ranked() || r.Has("ck") || r.Display("iphone") != "iPhone" || !r.Protected("iphone") || r.Prior("help") != 80 {
		t.Fatal("拿掉 ck，其餘照舊")
	}
	for _, c := range []struct {
		word  string
		mixed bool
	}{{"dk", false}, {"jpg", true}, {"png", true}} {
		if !r.Has(c.word) || r.Mixed().Has(c.word) != c.mixed {
			t.Errorf("%s：完整 %v、混打 %v", c.word, r.Has(c.word), r.Mixed().Has(c.word))
		}
	}
	if r.Prior("png") != AddedWeight || r.Prior("jpg") != 5 {
		t.Fatal("新加的詞用 AddedWeight，原本就有的保留權重")
	}
	if _, err := New([]Word{{Text: "help", Weight: 1}}).Revised(nil, nil); err == nil {
		t.Fatal("舊字典不接受")
	}
}
