package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// bracketType 照順序送按鍵：「我」「想」打注音，其他照鍵名送
func bracketType(s *Session, ks ...string) proto.Snapshot {
	var snap proto.Snapshot
	for _, k := range ks {
		switch k {
		case "我":
			snap = typeSyl(s, "ㄨㄛˇ")
		case "想":
			snap = typeSyl(s, "ㄒㄧㄤˇ")
		default:
			snap = key(s, k)
		}
	}
	return snap
}

func TestOpenBracketAutoCloses(t *testing.T) {
	for _, tc := range []struct {
		keys   []string
		text   string
		cursor int
	}{
		{[]string{"("}, "()", 1},
		{[]string{"我", "(", "我"}, "我(我)", 3},
		{[]string{"(", "我", ")"}, "(我)", 3},
		{[]string{"(", "我", proto.KeyCtrlParenRight}, "(我)", 3},
		{[]string{proto.KeyCtrlBracketLeft, "我", "]"}, "「我」", 3},
		{[]string{"[", "我", proto.KeyCtrlBracketRight}, "[我]", 3},
		{[]string{proto.KeyCtrlBracketLeft, "我", ")"}, "「我)」", 3},
		{[]string{proto.KeyCtrlLess, "我", "a", ">"}, "《我a>》", 4},
		{[]string{"f", "(", "a", "[", "0", "]", ")"}, "f(a[0])", 7},
		{[]string{proto.KeyCtrlBracketLeft, proto.KeyCtrlParenLeft, "我"}, "「（我）」", 3},
		{[]string{"(", proto.KeyDelete}, "(", 1},
		{[]string{"(", proto.KeyEnd}, "()", 2},
	} {
		s := newSession()
		snap := bracketType(s, tc.keys...)
		if snap.Text() != tc.text || snap.Cursor.Rune != tc.cursor {
			t.Errorf("%q：%q 游標 %d，要 %q 游標 %d", tc.keys, snap.Text(), snap.Cursor.Rune, tc.text, tc.cursor)
		}
	}
}

func TestBackspaceRightAfterAutoClose(t *testing.T) {
	s := newSession()
	if snap := bracketType(s, "我", "(", proto.KeyBackspace); snap.Text() != "我" || snap.Cursor.Rune != 1 {
		t.Fatalf("剛補完退格：%+v", snap)
	}
	s = newSession()
	if snap := bracketType(s, "我", "(", "我", proto.KeyBackspace, proto.KeyBackspace); snap.Text() != "我)" || snap.Cursor.Rune != 1 {
		t.Fatalf("打過字再刪回來：%+v", snap)
	}
}

func TestEnglishModeDoesNotAutoClose(t *testing.T) {
	s := newSession()
	typeSyl(s, "ㄨㄛˇ")
	s.Handle(proto.Request{Type: proto.Mode, On: true})
	if snap := key(s, "("); snap.Text() != "我(" {
		t.Fatalf("英文模式：%+v", snap)
	}
}

func TestClosingBracketFollowsSameKey(t *testing.T) {
	pick := func(s *Session, text string) {
		t.Helper()
		key(s, proto.KeyDown)
		pickText(t, s, text)
	}
	s := newSession()
	key(s, "[")
	pick(s, "「")
	typeSyl(s, "ㄨㄛˇ")
	key(s, "[")
	pick(s, "『")
	typeSyl(s, "ㄒㄧㄤˇ")
	if snap := bracketType(s, "]", "]"); snap.Text() != "「我『想』」" || snap.Cursor.Rune != 6 {
		t.Fatalf("[ [：%+v", snap)
	}
	s = newSession()
	key(s, "(")
	pick(s, "（")
	typeSyl(s, "ㄨㄛˇ")
	key(s, "[")
	pick(s, "「")
	typeSyl(s, "ㄒㄧㄤˇ")
	if snap := bracketType(s, "]", ")"); snap.Text() != "（我「想」）" {
		t.Fatalf("( [：%+v", snap)
	}
	s = newSession()
	key(s, proto.KeyCtrlBraceLeft)
	pick(s, "『")
	key(s, proto.KeyDelete)
	if snap := key(s, proto.KeyCtrlBraceRight); snap.Text() != "『』" {
		t.Fatalf("『 再按 Ctrl+Shift+]：%+v", snap)
	}
}

func TestDownSwapsAutoClosedPartner(t *testing.T) {
	s := newSession()
	key(s, proto.KeyCtrlLess)
	key(s, proto.KeyDown)
	if snap := pickText(t, s, "〈"); snap.Text() != "〈〉" || snap.Cursor.Rune != 1 {
		t.Fatalf("↓ 〈：%+v", snap)
	}
	key(s, proto.KeyDown)
	if snap := pickText(t, s, "＜"); snap.Text() != "＜" || snap.Cursor.Rune != 1 {
		t.Fatalf("↓ ＜：%+v", snap)
	}
	s = newSession()
	s.CandidateBeforeCursor = true
	bracketType(s, proto.KeyCtrlParenLeft, "我", proto.KeyCtrlBracketLeft, "想", "]", ")")
	s.Handle(proto.Request{Type: proto.Cursor, To: 3})
	key(s, proto.KeyDown)
	if snap := pickText(t, s, "『"); snap.Text() != "（我『想』）" {
		t.Fatalf("多層：%+v", snap)
	}
	s = newSession()
	s.CandidateBeforeCursor = true
	s.insertLiteral("（")
	typeSyl(s, "ㄨㄛˇ")
	s.insertLiteral("）")
	s.Handle(proto.Request{Type: proto.Cursor, To: 1})
	key(s, proto.KeyDown)
	if snap := pickText(t, s, "〔"); snap.Text() != "〔我〕" {
		t.Fatalf("不是按鍵打的括號：%+v", snap)
	}
}

func TestAutoClosedTailCountsAsEnd(t *testing.T) {
	s := newSession()
	snap := bracketType(s, "(", "我", "想", proto.KeyDown)
	if snap.Candidates == nil || snap.Candidates.Start != 2 {
		t.Fatalf("↓：%+v", snap.Candidates)
	}
	s = newSession()
	mixedType(s, "ji3(10")
	if snap := key(s, proto.KeyRight); snap.Text() != "我(10)" || snap.Cursor.Rune != 4 {
		t.Fatalf("→：%+v", snap)
	}
}

func TestOpenBracketWrapsMarkedRange(t *testing.T) {
	s := newSession()
	s.Preview02 = true
	bracketType(s, "我", "我", "想", proto.KeyShiftLeft, proto.KeyShiftLeft)
	snap := key(s, "(")
	if snap.Text() != "我(我想)" || snap.Cursor.Rune != 5 || snap.Commit != "" || s.mark != nil {
		t.Fatalf("標示後打 (：%+v", snap)
	}
	if !slices.ContainsFunc(snap.Preedit, func(p proto.Segment) bool { return p.Style != "marked" }) {
		t.Fatalf("標示要取消：%+v", snap.Preedit)
	}
}

func TestClosingBracketKeepsKeyHandling(t *testing.T) {
	s := englishVocabSession(t, true, "ls")
	if snap := mixedType(s, "(ls)"); snap.Text() != "(ls)" {
		t.Fatalf("我的詞彙的英文詞：%+v", snap)
	}
	s = newSession()
	s.Preview02 = true
	snap := bracketType(s, "(", "我", "想", proto.KeyShiftLeft, proto.KeyShiftLeft, ")")
	if snap.Text() != "()我想)" || s.mark != nil {
		t.Fatalf("標示後打 )：%+v", snap)
	}
}

func TestCommitReportsCaret(t *testing.T) {
	for _, tc := range []struct {
		keys   []string
		commit string
		caret  int
	}{
		{[]string{"我", "想", proto.KeyLeft}, "我想", 1},
		{[]string{"我", "("}, "我()", 2},
		{[]string{"我", "想"}, "我想", 2},
	} {
		s := newSession()
		bracketType(s, tc.keys...)
		a := s.Handle(proto.Request{Type: proto.Commit, On: true})
		if a.Commit != tc.commit || a.CommitCaret == nil || *a.CommitCaret != tc.caret {
			t.Errorf("%v：%+v", tc.keys, a)
		}
	}
}

func TestCommitCaretOnlyWhenAsked(t *testing.T) {
	s := newSession()
	bracketType(s, "我", "(")
	if a := s.Handle(proto.Request{Type: proto.Commit}); a.Commit != "我()" || a.CommitCaret != nil {
		t.Fatalf("%+v", a)
	}
}

func TestWrapPairFollowsKey(t *testing.T) {
	for _, tc := range []struct {
		key, open, close string
		full             bool
	}{
		{"(", "(", ")", false},
		{proto.KeyCtrlBracketLeft, "「", "」", false},
		{proto.KeyCtrlLess, "《", "》", false},
		{"[", "［", "］", true},
		{"<", "《", "》", true},
		{"<", "", "", false},
		{")", "", "", false},
		{"a", "", "", false},
	} {
		s := newSession()
		if tc.full {
			key(s, proto.KeyShiftSpace)
		}
		a := s.Handle(proto.Request{Type: proto.Wrap, Key: tc.key})
		if tc.open == "" {
			if a.Wrap != nil || a.Handled {
				t.Errorf("%q 不配對：%+v", tc.key, a)
			}
			continue
		}
		if a.Wrap == nil || a.Wrap.Open != tc.open || a.Wrap.Close != tc.close || a.Text() != "" || a.Commit != "" {
			t.Errorf("%q：%+v", tc.key, a)
		}
	}
	s := newSession()
	s.Handle(proto.Request{Type: proto.Mode, On: true})
	if a := s.Handle(proto.Request{Type: proto.Wrap, Key: "("}); a.Wrap != nil {
		t.Errorf("英文模式交給程式：%+v", a)
	}
}
