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

// compositionSession 收規格「組字區」「小視窗」例子用到的字；英文字典有 a、i、ok、go、so、some、up、upon、for、in、ao 開頭的 aortic。
func compositionSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct{ w, r string }{
		{"我", "ㄨㄛˇ"}, {"交", "ㄐㄧㄠ"}, {"女", "ㄋㄩˇ"}, {"均", "ㄐㄩㄣ"}, {"你", "ㄋㄧˇ"}, {"誰", "ㄕㄟˊ"},
		{"內", "ㄋㄟˋ"}, {"梅", "ㄇㄟˊ"}, {"名", "ㄇㄧㄥˊ"}, {"應", "ㄧㄥ"}, {"喔", "ㄛ"}, {"音", "ㄧㄣ"}, {"印", "ㄧㄣˋ"},
		{"單", "ㄉㄢ"}, {"但", "ㄉㄢˋ"}, {"想", "ㄒㄧㄤˇ"}, {"膽", "ㄉㄢˇ"}, {"很", "ㄏㄣˇ"}, {"深", "ㄕㄣ"}, {"思", "ㄙ"}, {"蘇", "ㄙㄨ"},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, 1e-3)
	}
	s := New(personal.NewModel(lex, sys))
	var words []english.Word
	for _, w := range []string{"a", "i", "ok", "go", "google", "so", "some", "up", "upon", "for", "in", "aortic"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	s.English = english.New(words)
	return s
}

// 縮寫清單（規則第 1 層）顯示英文、接空白照英文，蓋過排正與合併；聲調鍵照常組字。
func TestAbbreviationListStaysEnglish(t *testing.T) {
	for _, tc := range []struct{ keys, shown, space string }{
		{"url", "url", "url "}, {"ms", "ms", "ms "}, {"kb", "kb", "kb "}, {"us", "us", "us "}, {"rpm", "rpm", "rpm "},
	} {
		s := compositionSession()
		if got := mixedType(s, tc.keys).Text(); got != tc.shown {
			t.Errorf("%s 顯示 %q，要 %q", tc.keys, got, tc.shown)
		}
		if got := key(s, " ").Text(); got != tc.space {
			t.Errorf("%s␣ 是 %q，要 %q", tc.keys, got, tc.space)
		}
	}
	if got := mixedType(compositionSession(), "ms3").Text(); got != "女" {
		t.Errorf("ms3 是 %q，要 女", got)
	}
}

// 組得成字的顯示注音，英文詞、英文詞的開頭也是；一聲沒有字的英文詞小視窗給原按鍵，空白出原按鍵加空白，
// 其他一聲沒有字的空白留注音（a 開頭也是）。
func TestCompositionShowsZhuyin(t *testing.T) {
	for _, tc := range []struct{ keys, shown, popup, space string }{
		{"go", "ㄕㄟ", "go", "go "},
		{"so", "ㄋㄟ", "so", "so "},
		{"ao", "ㄇㄟ", "", "ㄇㄟ"},
		{"au/", "ㄇㄧㄥ", "", "ㄇㄧㄥ"},
		{"up", "ㄧㄣ", "", "音"},
		{"i", "ㄛ", "", "喔"},
		{"a", "a", "", "a "},
		{"r", "ㄐ", "", "r "},
		{"n", "ㄙ", "", "思"},
	} {
		s := compositionSession()
		snap := mixedType(s, tc.keys)
		if snap.Text() != tc.shown || snap.Suggestion != tc.popup {
			t.Errorf("%s 顯示 %q〔%s〕，要 %q〔%s〕", tc.keys, snap.Text(), snap.Suggestion, tc.shown, tc.popup)
		}
		if got := key(s, " ").Text(); got != tc.space {
			t.Errorf("%s␣ 是 %q，要 %q", tc.keys, got, tc.space)
		}
	}
	s := compositionSession()
	mixedType(s, "go")
	if snap := key(s, proto.KeyTab); snap.Text() != "go" || snap.Suggestion != "google" {
		t.Errorf("go Tab：%q〔%s〕，要 go〔google〕", snap.Text(), snap.Suggestion)
	}
	if got := mixedType(compositionSession(), "go6").Text(); got != "誰" {
		t.Errorf("go6 是 %q，要 誰", got)
	}
	s = compositionSession()
	mixedType(s, "ao")
	if snap := key(s, proto.KeyRight); snap.Text() != "ao" || snap.Suggestion != "aortic" {
		t.Errorf("ao →：%q〔%s〕，要 ao〔aortic〕", snap.Text(), snap.Suggestion)
	}
}

// 前面是英文時：兩個字母以上、一聲沒有字的英文詞照英文顯示（ok go）；單獨一個字母照注音（ok ㄛ、空白 ok 喔）。
func TestCompositionAfterEnglish(t *testing.T) {
	for _, tc := range []struct{ keys, shown string }{
		{"ok go", "ok go"}, {"ok i", "ok ㄛ"}, {"ok i ", "ok 喔"}, {"ji3i", "我ㄛ"},
	} {
		if got := mixedType(compositionSession(), tc.keys).Text(); got != tc.shown {
			t.Errorf("%s：%q，要 %q", tc.keys, got, tc.shown)
		}
	}
}

// 退格前是英文詞、縮寫或數字的，退格留下的照字面；組不成音節的亂碼（vuj）、畫面是注音的照一般打字判斷。
func TestCompositionBackspaceKeepsKeys(t *testing.T) {
	for _, tc := range []struct{ keys, more, want string }{
		{"202", "", "20"},
		{"202", "4", "204"},
		{"cpu", "3", "cp3"},
		{"cpi", "u", "cpu"},
		{"ji3npm", "", "我np"},
		{"ji3vuj", ";3", "我想"},
		{"20", "03", "膽"},
		{"gjn", "", "ㄙ"},
	} {
		s := compositionSession()
		mixedType(s, tc.keys)
		snap := key(s, proto.KeyBackspace)
		if tc.more != "" {
			snap = mixedType(s, tc.more)
		}
		if got := snap.Text(); got != tc.want {
			t.Errorf("%s 退格再打 %q：%q，要 %q", tc.keys, tc.more, got, tc.want)
		}
	}
}

// 失焦（外殼結束組字）：還沒按空白、沒選過的注音丟掉，按空白留下的注音照畫面送出。
func TestCompositionFocusLoss(t *testing.T) {
	for _, tc := range []struct{ keys, commit string }{
		{"ji3gjn", "我"}, {"ji3au/ ", "我ㄇㄧㄥ"},
	} {
		s := compositionSession()
		mixedType(s, tc.keys)
		if got := s.Handle(proto.Request{Type: proto.Commit}).Commit; got != tc.commit {
			t.Errorf("%q 失焦送出 %q，要 %q", tc.keys, got, tc.commit)
		}
	}
}
