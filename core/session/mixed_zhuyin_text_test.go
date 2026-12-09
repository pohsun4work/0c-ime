package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 注音文（ㄏㄏ、我ㄉ天、ㄌ、ㄇ）在中英混打下的打法（#190 客戶回信、#208）。
func zhuyinTextSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"我", "ㄨㄛˇ", 1e-2}, {"天", "ㄊㄧㄢ", 3e-3}, {"的", "ㄉㄜ˙", 2e-2}, {"吃", "ㄔ", 2e-3}, {"好", "ㄏㄠˇ", 5e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	s := New(personal.NewModel(lex, sys))
	return s
}

// 一聲沒有字的單獨聲母（c ㄏ、x ㄌ）按空白出原按鍵加空白（規格「組字區」：r␣ 是 r␣），跟 2␣ 一樣。
func TestMixedLoneInitialSpaceKeepsKeys(t *testing.T) {
	s := zhuyinTextSession()
	if snap := keys(s, "c", " ", "c", " "); snap.Text() != "c c " {
		t.Fatalf("c␣c␣ 應為 c␣c␣：%q", snap.Text())
	}
	if snap := key(s, proto.KeyEnter); snap.Commit != "c c " {
		t.Fatalf("提交 %q", snap.Commit)
	}
	assertNoZhuyinLearned(t, s, "ㄏ")

	s = zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	if snap := keys(s, "x", " ", "w", "u", "0", " "); snap.Text() != "我x 天" {
		t.Fatalf("我x␣天：%q", snap.Text())
	}

	// 不變：組得成字的一聲（t␣ 吃）、英文 a 照舊、英文字照舊有空白。
	s = zhuyinTextSession()
	if snap := keys(s, "t", " "); snap.Text() != "吃" {
		t.Fatalf("t␣ 照舊是吃：%q", snap.Text())
	}
	s = zhuyinTextSession()
	s.English = english.New([]english.Word{{Text: "a", Weight: 100}, {Text: "hello", Weight: 100}})
	if snap := keys(s, "a", " "); snap.Text() != "a " {
		t.Fatalf("a␣ 照舊是英文 a：%q", snap.Text())
	}
	if snap := keys(s, "h", "e", "l", "l", "o", " "); snap.Text() != "a hello " {
		t.Fatalf("英文字照舊接空白：%q", snap.Text())
	}
	// 一聲沒有字的 2（ㄉ）接空白照舊出原按鍵加空白（規格「數字」）。
	s = zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	if snap := keys(s, "2", " "); snap.Text() != "我2 " {
		t.Fatalf("我2␣ 照舊是數字：%q", snap.Text())
	}
}

// #208：↓ 選了注音解釋（2 → ㄉ）之後接著打下一個字，以前併成同一串按鍵照字面顯示（我2wu0），打不出「我ㄉ天」。
// 現在接著的鍵和選好的注音組不成同一個音節時，選好的注音原樣留下，這一鍵開始新的音節；接空白時空白當一聲吃掉。
func TestMixedPhoneticChoiceThenNextSyllable(t *testing.T) {
	s := zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, "2")
	items := downItems(key(s, proto.KeyDown))
	if len(items) < 2 || items[0] != "ㄉ" || items[1] != "2" {
		t.Fatalf("2 按 ↓ 應為 ㄉ、2：%q", items)
	}
	pickText(t, s, "ㄉ")
	if snap := keys(s, "w", "u", "0", " "); snap.Text() != "我ㄉ天" {
		t.Fatalf("我 2 ↓ㄉ wu0␣ 應為 我ㄉ天：%q", snap.Text())
	}
	if snap := key(s, proto.KeyEnter); snap.Commit != "我ㄉ天" {
		t.Fatalf("提交 %q", snap.Commit)
	}

	// 選了 ㄉ 再按空白：不多空白。
	s = zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	keys(s, "2", proto.KeyDown)
	pickText(t, s, "ㄉ")
	if snap := key(s, " "); snap.Text() != "我ㄉ" {
		t.Fatalf("2 ↓ㄉ␣ 應為 我ㄉ：%q", snap.Text())
	}
	if snap := keys(s, "1", proto.KeyDown); !slices.Contains(downItems(snap), "ㄅ") {
		t.Fatalf("1 按 ↓ 應有 ㄅ：%q", downItems(snap))
	}
	pickText(t, s, "ㄅ")
	if snap := keys(s, "t", " "); snap.Text() != "我ㄉㄅ吃" {
		t.Fatalf("我ㄉㄅ吃：%q", snap.Text())
	}

	// 接著的鍵和選好的注音組得成音節時照舊接著組字（ㄉ＋ㄜ＋輕聲＝的）。
	s = zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	keys(s, "2", proto.KeyDown)
	pickText(t, s, "ㄉ")
	if snap := keys(s, "k", "7"); snap.Text() != "我的" {
		t.Fatalf("2 ↓ㄉ k7 應為 我的：%q", snap.Text())
	}
}

// #208：照字面留下的單一注音鍵（我2␣ 的 2、句首的 - 與 1）按 ↓，第一項仍是原字，第二項是它的注音符號（比照 #153 的聲調鍵）。
// 屬於數字或英數的（2026、3.5、a1）不加。
func TestMixedLiteralPhoneticKeyDownOffersSymbol(t *testing.T) {
	s := zhuyinTextSession()
	typeSyl(s, "ㄨㄛˇ")
	keys(s, "2", " ")
	s.Handle(proto.Request{Type: proto.Cursor, To: 1})
	items := downItems(key(s, proto.KeyDown))
	if len(items) < 2 || items[0] != "2" || items[1] != "ㄉ" {
		t.Fatalf("我2␣ 的 2 按 ↓ 應為 2、ㄉ：%q", items)
	}
	// 後面那個空白一併拿掉，細節見 mixed_zhuyin_habit_test.go。
	if snap := s.Handle(proto.Request{Type: proto.Select, Index: 1}); snap.Text() != "我ㄉ" {
		t.Fatalf("選 ㄉ：%q", snap.Text())
	}

	for k, want := range map[string]string{"1": "ㄅ", "-": "ㄦ", ",": "ㄝ"} {
		s := zhuyinTextSession()
		keys(s, k, " ")
		s.Handle(proto.Request{Type: proto.Cursor, To: 0})
		items := downItems(key(s, proto.KeyDown))
		if len(items) < 2 || items[0] != k || items[1] != want {
			t.Fatalf("句首 %s␣ 按 ↓ 應為 %s、%s：%q", k, k, want, items)
		}
	}

	// 數字的一部分不單獨加注音：開整串 2026 的清單，注音是整串組成的 ㄉㄢˊ。
	s = zhuyinTextSession()
	keys(s, "2", "0", "2", "6", " ")
	s.Handle(proto.Request{Type: proto.Cursor, To: 0})
	if snap := key(s, proto.KeyDown); !slices.Equal(downItems(snap), []string{"2026", "ㄉㄢˊ"}) || snap.Text() != "2026 " {
		t.Fatalf("2026 的 2 ↓：%q %q", snap.Text(), downItems(snap))
	}
}
