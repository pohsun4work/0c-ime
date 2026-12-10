package session

import (
	"cmp"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 規格「數字」：上排數字照順序組得成音節的顯示注音（2 → ㄉ、20 → ㄉㄢ），Enter 照畫面送出；要數字按 → 或 ↓ 選原按鍵。
// 拼不成音節、數字寫法、已經是中文的組字照字面。
func TestMixedDigitsShowReading(t *testing.T) {
	for _, tc := range []struct{ keys, show string }{
		{"2", "ㄉ"}, // ㄉ 自己沒有字：顯示注音，空白是「2 」
		{"20", "ㄉㄢ"},
		{"18", "ㄅㄚ"},
		{"10", "ㄅㄢ"},
		{"5", "ㄓ"},
		{"202", "202"}, // 打 2026 的途中：拼不成就照字面
		{"2026", "2026"},
		{"100", "100"},
		{"15", "15"},
		{"05", "05"},   // 順序顛倒
		{"318", "318"}, // 18 緊接在字面的 3 後面
		{"3.18", "3.18"},
		{"3.5", "3.5"},
		{"6", "6"}, // 單一聲調鍵
		{"ji320", "我ㄉㄢ"},
		{"ji3 20", "我 ㄉㄢ"},
		{"ji3u.3 20", "我有 ㄉㄢ"},
		{"hello 20", "hello ㄉㄢ"},
		{"15 20", "15 ㄉㄢ"},
		{"2;", "ㄉㄤ"}, // #116 不是數字寫法的按鍵
		{"2.", "ㄉㄡ"},
		{"ji3,2.", "我,ㄉㄡ"}, // 標點照字面，後段是中文
		{",20", ",20"},
		{"5pm", "5pm"},
	} {
		s := deferredNumberSession()
		if got := mixedType(s, tc.keys).Text(); got != tc.show {
			t.Errorf("%q 顯示 %q，要 %q", tc.keys, got, tc.show)
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.show {
			t.Errorf("%q Enter %q，要 %q", tc.keys, got, tc.show)
		}
	}
}

// 空白照畫面：數字鍵顯示成讀音時空白出中文、一聲沒有字的出原按鍵（2 的 ㄉ 是「2 」），不留注音；照字面時空白不增加中文字。
func TestMixedDigitsSpaceFollowsShown(t *testing.T) {
	for _, keys := range []string{
		"2", "20", "18", "10", "5", "8", "9", "0", "1", "202", "2026", "100", "12", "15", "05", "81", "318", "3.18",
		"ji320", "ji3 20", "hello 20", "15 20", "20 18", "6 18", "2;", "1;", "5/", "2.", "5.", "1.", "10.", "ji3,2.",
		",20", "-20", "10:30", "1,000", "5 15", "1 5 12", "5 5", "8 8", "1 5 8", "5 2;",
	} {
		s := deferredNumberSession()
		before := mixedType(s, keys)
		after := key(s, " ")
		chinese := hanCount(after.Text()) > hanCount(before.Text())
		if shown := hasZhuyin(before.Text()); !shown && chinese || hasZhuyin(after.Text()) {
			t.Errorf("%q 顯示 %q，空白後 %q", keys, before.Text(), after.Text())
		}
	}
}

// 顯示成讀音的數字跟修正讀音（gjn 的 ㄙㄨ）一樣是還沒打完的注音：失焦結束組字時丟掉（#322），
// 單按 Shift 切英文時收起來、馬上切回放回去（#90）。
func TestMixedDigitsReadingIsPendingZhuyin(t *testing.T) {
	for _, tc := range []struct{ keys, shown, left string }{
		{"20", "ㄉㄢ", ""}, {"ji3 20", "我 ㄉㄢ", "我 "}, {"hello 20", "hello ㄉㄢ", "hello "}, {"2.", "ㄉㄡ", ""},
	} {
		s := deferredNumberSession()
		mixedType(s, tc.keys)
		if got := s.Handle(proto.Request{Type: proto.Commit}).Commit; got != tc.left {
			t.Errorf("%q 失焦送出 %q，要 %q", tc.keys, got, tc.left)
		}
		s = deferredNumberSession()
		mixedType(s, tc.keys)
		if got := s.Handle(proto.Request{Type: proto.Toggle}).Text(); got != tc.left {
			t.Errorf("%q 切英文後 %q，要 %q", tc.keys, got, tc.left)
		}
		if got := s.Handle(proto.Request{Type: proto.Toggle, Restore: true}).Text(); got != tc.shown {
			t.Errorf("%q 切回注音 %q，要 %q", tc.keys, got, tc.shown)
		}
	}
}

// ↓ 選了原按鍵就照字面，不再顯示讀音，也不跳換回讀音的小視窗（Tab 不動）。
func TestMixedDigitsChosenKeysStay(t *testing.T) {
	s := deferredNumberSession()
	mixedType(s, "20")
	if snap := key(s, proto.KeyDown); snap.Candidates == nil {
		t.Fatalf("候選沒開：%+v", snap)
	}
	if snap := pickText(t, s, "20"); snap.Text() != "20" || snap.Suggestion != "" {
		t.Fatalf("選了原按鍵：%q 小視窗 %q", snap.Text(), snap.Suggestion)
	}
	if got := key(s, proto.KeyTab).Text(); got != "20" {
		t.Fatalf("選了之後 Tab：%q", got)
	}
	if got := key(s, proto.KeyEnter).Commit; got != "20" {
		t.Fatalf("Enter 提交 %q", got)
	}
}

// 數字顯示成注音時不跳小視窗、Tab 不動（規格「小視窗」：10 可能是 班、半、辦），要數字按 → 或 ↓。
func TestMixedDigitsNoPopup(t *testing.T) {
	for _, tc := range []struct{ keys, shown, popup string }{{"5", "ㄓ", ""}, {"10", "ㄅㄢ", ""}} {
		s := deferredNumberSession()
		if snap := mixedType(s, tc.keys); snap.Text() != tc.shown || snap.Suggestion != tc.popup {
			t.Errorf("%q 顯示 %q 小視窗 %q，要 %q〔%q〕", tc.keys, snap.Text(), snap.Suggestion, tc.shown, tc.popup)
		}
		if got, want := key(s, proto.KeyTab).Text(), cmp.Or(tc.popup, tc.shown); got != want {
			t.Errorf("%q Tab：%q，要 %q", tc.keys, got, want)
		}
	}
}

func hanCount(text string) int {
	n := 0
	for _, r := range text {
		if zhuyin.IsHan(r) {
			n++
		}
	}
	return n
}

// 規格「數字」：整串上排數字鍵 4 個以上照數字；第一個字打了聲調的，沒有前文時組不成詞照數字，接著打的鍵讓最後的數字組字時放回來；
// 錢符號後面照數字、其他符號後面照注音；退格照畫面刪一個注音。
func TestMixedDigitRules(t *testing.T) {
	for _, tc := range []struct{ keys, show string }{
		{"2104", "2104"},
		{"2040", "2040"}, // 204 但 後面接 0：沒有前文、但ㄢ 組不成詞照數字
		{"20400", "20400"},
		{"2042u03", "但點"},    // 2 跟 u03 組成 點：不是整串數字鍵
		{"5610 ", "值班"},      // 56 直 跟 10 組成 值班：照字
		{"5610m06", "5610元"}, // 10 接 m 組不成 班、照數字送出：照字的理由不在了，整串改回數字（不是 直10元）
		{"ji3(10", "我(ㄅㄢ)"},
		{"ji3(10 ", "我(班)"},
		{"$20", "$20"},
		{"20\b", "ㄉ"},
	} {
		s := deferredNumberSession()
		var snap proto.Snapshot
		for _, k := range tc.keys {
			if k == '\b' {
				snap = key(s, proto.KeyBackspace)
				continue
			}
			snap = key(s, string(k))
		}
		if snap.Text() != tc.show {
			t.Errorf("%q 顯示 %q，要 %q", tc.keys, snap.Text(), tc.show)
		}
	}
}
