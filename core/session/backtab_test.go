package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// 候選開著時 Tab、Shift+Tab 一樣在詞和游標旁的字之間換；「下一個候選」的 Tab 則往回移一格。
func TestBackTabReversesCandidateTab(t *testing.T) {
	open := func(tab string) *Session {
		s := cursorSession()
		s.InputStyle.CandidateTab = tab
		symbolSyl(s, "ㄈㄥ")
		symbolSyl(s, "ㄐㄧㄥˇ")
		s.Handle(proto.Request{Type: proto.Cursor, To: 0})
		if snap := key(s, proto.KeyDown); snap.Candidates == nil || snap.Candidates.Length != 2 {
			t.Fatalf("游標在詞頭 ↓ 要開整個詞：%+v", snap.Candidates)
		}
		return s
	}
	for _, k := range []string{proto.KeyTab, proto.KeyBackTab} {
		s := open("length")
		for _, want := range []int{1, 2} {
			if snap := key(s, k); snap.Candidates == nil || snap.Commit != "" || snap.Candidates.Length != want {
				t.Fatalf("%s 要換成 %d 個字：%+v", k, want, snap)
			}
		}
	}
	s := open("next")
	key(s, proto.KeyTab)
	if snap := key(s, proto.KeyBackTab); snap.Candidates == nil || snap.Candidates.Highlight != 0 {
		t.Fatalf("next：Tab 再 Shift+Tab 要回到第一個：%+v", snap.Candidates)
	}
}
