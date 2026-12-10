package stall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/engine"
	"github.com/0c-biggo/0c-ime/internal/neural"
)

func testRecorder(t *testing.T) (*Recorder, *[]func()) {
	t.Helper()
	r := New(filepath.Join(t.TempDir(), "engine.log"))
	var scheduled []func()
	r.after = func(_ time.Duration, f func()) { scheduled = append(scheduled, f) }
	return r, &scheduled
}

func handle(at time.Time, key string, hold time.Duration) ipc.Timing {
	locked := at.Add(time.Millisecond)
	return ipc.Timing{Op: ipc.OpHandle, Type: "key", Key: key, Preedit: 3, Received: at,
		Engine: engine.Timing{Wait: time.Millisecond, Locked: locked, Hold: hold}, Done: locked.Add(hold + time.Millisecond)}
}

func read(t *testing.T, r *Recorder) string {
	t.Helper()
	b, err := os.ReadFile(r.path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFastRequestsAreNotWritten(t *testing.T) {
	r, scheduled := testRecorder(t)
	now := time.Now()
	for i := range 200 {
		r.Request(handle(now.Add(time.Duration(i)*100*time.Millisecond), "字母", 20*time.Millisecond))
	}
	if len(*scheduled) != 0 || read(t, r) != "" {
		t.Fatalf("快的請求不寫檔：排了 %d 次、檔案 %q", len(*scheduled), read(t, r))
	}
}

func TestSlowRequestWritesWindowWithCallsAndEvents(t *testing.T) {
	r, scheduled := testRecorder(t)
	now := time.Now()
	r.Held("存檔前複製", 30*time.Millisecond)
	r.Held("數 session", time.Millisecond)
	r.Request(handle(now.Add(-20*time.Second), "數字", 10*time.Millisecond))
	r.Request(handle(now.Add(-5*time.Second), "空白", 10*time.Millisecond))
	slow := handle(now, "字母", 120*time.Millisecond)
	r.Neural(neural.Observation{Kind: "texts", Start: slow.Engine.Locked.Add(time.Millisecond), Total: 100 * time.Millisecond, Settle: 40 * time.Millisecond, Err: neural.ErrTimeout})
	r.Neural(neural.Observation{Kind: "score", Start: slow.Engine.Locked.Add(-time.Hour), Total: time.Millisecond})
	r.Request(slow)
	if len(*scheduled) != 1 {
		t.Fatalf("超過門檻排一次寫檔，排了 %d 次", len(*scheduled))
	}
	r.Request(handle(now.Add(time.Second), "標點", 200*time.Millisecond))
	if len(*scheduled) != 1 {
		t.Fatalf("等著寫的期間再卡不另排：排了 %d 次", len(*scheduled))
	}
	(*scheduled)[0]()
	got := read(t, r)
	for _, want := range []string{"卡住紀錄", "事件 引擎鎖：存檔前複製 佔 30.0 ms", "請求 handle key 空白 組字 3 字", "＊請求 handle key 字母", "混打 100.0（先等上一個 40.0） 逾時", "＊請求 handle key 標點"} {
		if !strings.Contains(got, want) {
			t.Errorf("紀錄少了 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "數字") || strings.Contains(got, "選字") || strings.Contains(got, "數 session") {
		t.Errorf("卡住前 10 秒以外的請求、不屬於這個請求的呼叫、佔鎖很短的操作不寫：\n%s", got)
	}
}

func TestNextStallDoesNotRepeatWrittenRequests(t *testing.T) {
	r, scheduled := testRecorder(t)
	now := time.Now()
	r.Request(handle(now.Add(-2*time.Second), "空白", 10*time.Millisecond))
	r.Request(handle(now, "字母", 100*time.Millisecond))
	(*scheduled)[0]()
	r.Event("連線開始（共 1 條）")
	r.Request(handle(time.Now(), "數字", 100*time.Millisecond))
	(*scheduled)[1]()
	got := read(t, r)
	if n := strings.Count(got, "空白"); n != 1 {
		t.Errorf("寫過的請求不重寫，空白那筆出現 %d 次：\n%s", n, got)
	}
	if n := strings.Count(got, "連線開始"); n != 1 {
		t.Errorf("事件寫一次，出現 %d 次：\n%s", n, got)
	}
}

func TestStallInFlightDuringFlushIsWritten(t *testing.T) {
	r, scheduled := testRecorder(t)
	now := time.Now()
	r.Request(handle(now.Add(-3*time.Second), "字母", 100*time.Millisecond))
	hung := handle(now.Add(-time.Second), "空白", 3*time.Second)
	(*scheduled)[0]()
	r.Request(hung)
	(*scheduled)[1]()
	if got := read(t, r); !strings.Contains(got, "＊請求 handle key 空白") {
		t.Fatalf("上一次寫檔時還在處理的請求也要寫：\n%s", got)
	}
}

func TestLogFileIsCapped(t *testing.T) {
	r, _ := testRecorder(t)
	if err := os.WriteFile(r.path, make([]byte, maxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Write([]byte("0c-server: 神經 worker 已重啟（第 1 次）\n"))
	if got := read(t, r); got != "0c-server: 神經 worker 已重啟（第 1 次）\n" {
		t.Fatalf("超過上限刪掉重來，剩 %d bytes", len(got))
	}
}
