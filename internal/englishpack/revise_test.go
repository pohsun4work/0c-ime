package englishpack

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
)

func TestRevise(t *testing.T) {
	base, err := english.NewRanked([]english.Entry{{Text: "ck", Weight: 10}, {Text: "constant", Weight: 60}, {Text: "wwww", Weight: 3, CorpusOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Revise(base)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Has("png") || !d.Mixed().Has("png") || !d.Suggestible("png") || len(d.Corrections("png", 1)) > 0 {
		t.Fatal("png 要是英文詞，不再修正成別的字")
	}
	if d.Has("ck") || d.Has("wwww") || !d.Has("constant") {
		t.Fatal("拿掉 ck、wwww，其他照舊")
	}
}
