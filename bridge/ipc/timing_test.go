package ipc

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

func TestKeyClass(t *testing.T) {
	for key, want := range map[string]string{
		"j": "字母", "Q": "字母", " ": "空白", "3": "數字", "KP3": "數字", "KP+": "標點",
		",": "標點", "-": "標點", "Ctrl+,": "標點", "Enter": "其他", "ShiftSpace": "其他", "Left": "其他",
	} {
		if got := KeyClass(proto.Request{Type: proto.Key, Key: key}); got != want {
			t.Errorf("%q：%q，要 %q", key, got, want)
		}
	}
	if got := KeyClass(proto.Request{Type: proto.Backspace}); got != "" {
		t.Errorf("不是按鍵請求不分類：%q", got)
	}
}

func TestHandleTimingHasClassAndPreeditLength(t *testing.T) {
	srv := &Server{Engine: toyEngine(t)}
	sessions := map[uint64]bool{}
	id := srv.do(Envelope{Op: OpOpen, Version: proto.Version}, sessions, new(bool), new(Timing)).Session
	var tm Timing
	r := srv.do(Envelope{Op: OpHandle, Session: id, Req: &proto.Request{Type: proto.Key, Key: "j"}}, sessions, new(bool), &tm)
	if !r.OK || tm.Type != proto.Key || tm.Key != "字母" || tm.Preedit == 0 || tm.Engine.Locked.IsZero() {
		t.Fatalf("計時要有請求種類、按鍵類別、組字字數與拿到鎖的時刻：%+v", tm)
	}
}
