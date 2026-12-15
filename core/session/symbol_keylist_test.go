package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func openItems(t *testing.T, s *Session) []string {
	t.Helper()
	key(s, proto.KeyDown)
	if s.cand == nil {
		t.Fatal("↓ 沒開清單")
	}
	var out []string
	for _, c := range s.cand.items {
		out = append(out, c.Entry.Surface)
	}
	return out
}

func TestSymbolDownListFollowsKey(t *testing.T) {
	for _, tc := range []struct {
		full bool
		key  string
		want string
	}{
		{false, proto.KeyCtrlComma, "，、﹐﹑"}, {false, proto.KeyCtrlPeriod, "。·‧﹒．"}, {false, proto.KeyCtrlSemicolon, "；﹔"}, {false, proto.KeyCtrlQuote, "、‘’′"},
		{false, proto.KeyCtrlExclaim, "！﹗"}, {false, proto.KeyCtrlColon, "：︰﹕"}, {false, proto.KeyCtrlQuestion, "？﹖"},
		{false, proto.KeyCtrlBracketLeft, "「【『〔︹︻﹁﹃﹝［｢"}, {false, proto.KeyCtrlBraceLeft, "【「『〔︹︻﹁﹃﹝［｢"}, {false, proto.KeyCtrlLess, "《〈＜"},
		{true, "!", "！﹗"}, {true, ":", "：︰﹕"}, {true, "?", "？﹖"},
		{true, "~", "～﹋﹌"}, {true, "@", "＠⊕⊙㊣﹫"}, {true, "#", "＃﹟"}, {true, "%", "％﹪"}, {true, "^", "︿〈《︽﹤＜"}, {true, "&", "＆﹠"},
		{true, "*", "＊×※╳﹡"}, {true, "(", "（︵﹙"}, {true, ")", "）︶﹚"}, {true, "+", "＋±﹢"}, {true, "{", "｛︷﹛"}, {true, "}", "｝︸﹜"},
		{true, "|", "｜↑↓∣∥︱︳︴"}, {true, "=", "＝≒≠≡≦≧﹦"}, {true, "[", "［「【『〔︹︻﹁﹃﹝｢"}, {true, "]", "］」】』〕︺︼﹂﹄﹞｣"},
		{true, "\\", "＼↖↘﹨"}, {true, "'", "’‘′‵、"},
	} {
		s := newSession()
		if tc.full {
			key(s, proto.KeyShiftSpace)
		}
		typeSyl(s, "ㄨㄛˇ")
		key(s, tc.key)
		if got := openItems(t, s); !slices.Equal(got, runes(tc.want)) {
			t.Errorf("%q（全形 %v）↓：%v，要 %v", tc.key, tc.full, got, runes(tc.want))
		}
	}
}

func TestSymbolDownListKeepsKeyAfterPick(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyCtrlComma)
	openItems(t, s)
	pickText(t, s, "、")
	if got := openItems(t, s); !slices.Equal(got, runes("、，﹐﹑")) {
		t.Fatalf("Ctrl+, 選 、 再 ↓：%v", got)
	}
	s = newSession()
	key(s, proto.KeyShiftSpace)
	key(s, "]")
	if got := openItems(t, s); !slices.Equal(got, runes("］」】』〕︺︼﹂﹄﹞｣")) {
		t.Fatalf("全形 ] ↓：%v", got)
	}
	s = newSession()
	key(s, proto.KeyShiftSpace)
	key(s, "[")
	key(s, proto.KeyEnd)
	if got := openItems(t, s); !slices.Equal(got, runes("］」】』〕︺︼﹂﹄﹞｣")) {
		t.Fatalf("全形 [ 補上的 ］ ↓ 照 ] 那顆鍵：%v", got)
	}
}

func TestUpFollowsDownListOrder(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyCtrlComma)
	openItems(t, s)
	pickText(t, s, "﹐")
	key(s, proto.KeyLeft)
	key(s, proto.KeyRight)
	if got := ups(t, s, 1); got[0] != "我，" {
		t.Fatalf("﹐ 移開再回來 ↑：%q", got)
	}
}

func TestSymbolFromNameKeepsNameList(t *testing.T) {
	s := newSession()
	lex := s.model.Lex.(*lexicon.Mem)
	for _, e := range []struct{ w, r string }{{"箭頭", "ㄐㄧㄢˋ ㄊㄡˊ"}, {"右箭頭", "ㄧㄡˋ ㄐㄧㄢˋ ㄊㄡˊ"}} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		s.model.LM.(*lm.Mem).SetUni(e.w, 0.01)
	}
	typeSyl(s, "ㄐㄧㄢˋ")
	typeSyl(s, "ㄊㄡˊ")
	openItems(t, s)
	pickText(t, s, "→")
	if got := openItems(t, s); !slices.Equal(got, symbolNames["箭頭"]) {
		t.Fatalf("箭頭 選 → 再 ↓：%v", got)
	}
	key(s, proto.KeyEscape)
	if got := ups(t, s, 1); got[0] != "←" {
		t.Fatalf("→ ↑：%q", got)
	}
	key(s, proto.KeyEscape)

	s = newSession()
	lex = s.model.Lex.(*lexicon.Mem)
	for _, e := range []struct{ w, r string }{{"右箭頭", "ㄧㄡˋ ㄐㄧㄢˋ ㄊㄡˊ"}} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		s.model.LM.(*lm.Mem).SetUni(e.w, 0.01)
	}
	typeSyl(s, "ㄧㄡˋ")
	typeSyl(s, "ㄐㄧㄢˋ")
	typeSyl(s, "ㄊㄡˊ")
	openItems(t, s)
	pickText(t, s, "→")
	if got := openItems(t, s); !slices.Equal(got, runes("→⇒➡")) {
		t.Fatalf("右箭頭 選 → 再 ↓：%v", got)
	}
}

func TestFreshBracketFollowsSymbolSwaps(t *testing.T) {
	s := newSession()
	key(s, proto.KeyCtrlLess)
	for _, step := range []struct{ pick, text string }{{"〈", "〈〉"}, {"＜", "＜"}, {"《", "《》"}} {
		openItems(t, s)
		if snap := pickText(t, s, step.pick); snap.Text() != step.text || snap.Cursor.Rune != 1 {
			t.Fatalf("↓ 選 %s：%q 游標 %d，要 %q", step.pick, snap.Text(), snap.Cursor.Rune, step.text)
		}
	}
	if snap := key(s, proto.KeyBackspace); snap.Text() != "" {
		t.Fatalf("只換過符號，退格兩個都刪：%q", snap.Text())
	}

	s = newSession()
	key(s, proto.KeyCtrlLess)
	if got := ups(t, s, 3); !slices.Equal(got, []string{"〈〉", "＜", "《》"}) {
		t.Fatalf("↑ 轉一圈：%q", got)
	}
	if snap := key(s, proto.KeyBackspace); snap.Text() != "" {
		t.Fatalf("↑ 換過，退格兩個都刪：%q", snap.Text())
	}

	s = newSession()
	typeSyl(s, "ㄨㄛˇ")
	key(s, "(")
	openItems(t, s)
	key(s, proto.KeyEscape)
	if snap := key(s, proto.KeyBackspace); snap.Text() != "我" {
		t.Fatalf("↓ 再 Esc，退格兩個都刪：%q", snap.Text())
	}
}

func TestTypedBracketKeepsCloseOnSwap(t *testing.T) {
	s := newSession()
	key(s, proto.KeyCtrlLess)
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyHome)
	openItems(t, s)
	if snap := pickText(t, s, "＜"); snap.Text() != "＜我》" {
		t.Fatalf("打過字換成 ＜：%q", snap.Text())
	}
	key(s, proto.KeyLeft)
	openItems(t, s)
	if snap := pickText(t, s, "〈"); snap.Text() != "〈我〉" {
		t.Fatalf("換回 〈 另一半跟著換：%q", snap.Text())
	}
	key(s, proto.KeyLeft)
	openItems(t, s)
	pickText(t, s, "＜")
	key(s, proto.KeyLeft)
	openItems(t, s)
	if snap := pickText(t, s, "《"); snap.Text() != "《我》" {
		t.Fatalf("換回 《：%q", snap.Text())
	}
}

func TestLooseHalfDoesNotPair(t *testing.T) {
	s := newSession()
	key(s, proto.KeyCtrlLess)
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyCtrlGreater)
	key(s, proto.KeyHome)
	openItems(t, s)
	pickText(t, s, "＜")
	key(s, proto.KeyEnd)
	key(s, proto.KeyLeft)
	if snap := key(s, proto.KeyCtrlGreater); snap.Text() != "＜我》》" {
		t.Fatalf("＜ 不跟後打的 》 配：%q", snap.Text())
	}
}

func TestLooseAutoCloseIsNotSkipped(t *testing.T) {
	s := newSession()
	key(s, proto.KeyCtrlLess)
	typeSyl(s, "ㄨㄛˇ")
	key(s, proto.KeyEnd)
	openItems(t, s)
	if snap := pickText(t, s, "＞"); snap.Text() != "《我＞" {
		t.Fatalf("補上的 》 換成 ＞：%q", snap.Text())
	}
	key(s, proto.KeyLeft)
	if snap := key(s, proto.KeyCtrlGreater); snap.Text() != "《我》＞" {
		t.Fatalf("＞ 不是補上的閉括號，不跳過：%q", snap.Text())
	}
}

func TestCaretPicksBecomeCommaBrackets(t *testing.T) {
	for _, tc := range []struct{ pick, want string }{{"〈", "我〈我〉"}, {"《", "我《我》"}, {"︽", "我︽我︾"}} {
		s := newSession()
		key(s, proto.KeyShiftSpace)
		typeSyl(s, "ㄨㄛˇ")
		key(s, "^")
		openItems(t, s)
		if snap := pickText(t, s, tc.pick); snap.Text() != "我"+tc.pick {
			t.Fatalf("︿ ↓ 選 %s 不補閉括號：%q", tc.pick, snap.Text())
		}
		typeSyl(s, "ㄨㄛˇ")
		if snap := key(s, proto.KeyCtrlGreater); snap.Text() != tc.want {
			t.Fatalf("︿ ↓ 選 %s 由 Ctrl+Shift+. 配：%q，要 %q", tc.pick, snap.Text(), tc.want)
		}
	}
}
