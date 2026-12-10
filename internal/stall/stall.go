// Package stall 是引擎的卡住紀錄：記憶體留最近的請求計時與事件，有請求超過門檻才把前後寫進 engine.log。
// 寫進來的一律不含按鍵與文字。
package stall

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/internal/neural"
)

const (
	Threshold    = 80 * time.Millisecond
	keepRequests = 128
	keepEvents   = 32
	keepCalls    = 256
	before       = 10 * time.Second
	after        = 2 * time.Second
	eventWindow  = 2 * time.Minute
	heldEvent    = 10 * time.Millisecond
	maxBytes     = 4 << 20
)

// Prefix 與 engine.log 裡引擎原本 log 的開頭相同（main 的 log.New 也用它）。
const Prefix = "0c-server: "

type request struct {
	seq   uint64
	t     ipc.Timing
	calls []neural.Observation
}

type event struct {
	seq  uint64
	at   time.Time
	text string
}

type Recorder struct {
	path  string
	after func(time.Duration, func())

	mu       sync.Mutex
	requests []request
	events   []event
	calls    []neural.Observation
	pending  bool
	from     time.Time
	seq      uint64
	written  uint64
	eventSeq uint64
	eventsTo uint64

	fileMu sync.Mutex
}

func New(path string) *Recorder {
	return &Recorder{path: path, after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

func (r *Recorder) Write(p []byte) (int, error) {
	r.append(string(p))
	return len(p), nil
}

// Neural 給 neural.Config.Observe。呼叫要發生在請求持有引擎鎖的期間，才會歸到那個請求。
func (r *Recorder) Neural(o neural.Observation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, o)
	if len(r.calls) > keepCalls {
		r.calls = r.calls[len(r.calls)-keepCalls:]
	}
}

func (r *Recorder) Held(name string, held time.Duration) {
	if held >= heldEvent {
		r.Event("引擎鎖：%s 佔 %s ms", name, Ms(held))
	}
}

func (r *Recorder) Event(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.eventSeq++
	r.events = append(r.events, event{r.eventSeq, time.Now(), fmt.Sprintf(format, args...)})
	if len(r.events) > keepEvents {
		r.events = r.events[len(r.events)-keepEvents:]
	}
}

func (r *Recorder) Conn(opened bool, conns int) {
	format := "連線結束（剩 %d 條）"
	if opened {
		format = "連線開始（共 %d 條）"
	}
	r.Event(format, conns)
}

func (r *Recorder) Request(t ipc.Timing) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	req := request{seq: r.seq, t: t}
	if !t.Engine.Locked.IsZero() {
		end := t.Engine.Locked.Add(t.Engine.Hold)
		kept := r.calls[:0]
		for _, c := range r.calls {
			switch {
			case !c.Start.Before(t.Engine.Locked) && !c.Start.After(end):
				req.calls = append(req.calls, c)
			case c.Start.After(t.Done.Add(-before)):
				kept = append(kept, c)
			}
		}
		r.calls = kept
	}
	r.requests = append(r.requests, req)
	if len(r.requests) > keepRequests {
		r.requests = r.requests[len(r.requests)-keepRequests:]
	}
	if t.Total() < Threshold || r.pending {
		return
	}
	r.pending = true
	r.from = t.Received.Add(-before)
	r.after(after, r.Flush)
}

func (r *Recorder) Flush() {
	r.mu.Lock()
	if !r.pending {
		r.mu.Unlock()
		return
	}
	r.pending = false
	now := time.Now()
	from := r.from
	var events []event
	for _, e := range r.events {
		if e.seq > r.eventsTo && e.at.After(now.Add(-eventWindow)) {
			events = append(events, e)
		}
	}
	var requests []request
	for _, q := range r.requests {
		if q.seq > r.written && !q.t.Received.Before(from) {
			requests = append(requests, q)
		}
	}
	r.written, r.eventsTo = r.seq, r.eventSeq
	r.mu.Unlock()

	var b strings.Builder
	line(&b, from, fmt.Sprintf("卡住紀錄：有請求超過 %d ms（＊）", Threshold.Milliseconds()))
	for _, e := range events {
		line(&b, e.at, "事件 "+e.text)
	}
	for _, q := range requests {
		line(&b, q.t.Received, describe(q))
	}
	r.append(b.String())
}

func line(b *strings.Builder, at time.Time, text string) {
	fmt.Fprintf(b, "%s%s t=%d %s\n", Prefix, at.Format("2006/01/02 15:04:05.000000"), at.UnixMilli(), text)
}

func Ms(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }

var kinds = map[string]string{"score": "選字", "texts": "混打", "punct": "補標點"}

func outcome(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, rerank.ErrDeadline):
		return "遲到"
	case errors.Is(err, neural.ErrTimeout):
		return "逾時"
	case errors.Is(err, neural.ErrUnavailable):
		return "停用中"
	}
	return "沒評分"
}

func describe(q request) string {
	t := q.t
	var b strings.Builder
	if t.Total() >= Threshold {
		b.WriteString("＊")
	}
	b.WriteString("請求 ")
	b.WriteString(t.Op)
	if t.Type != "" {
		b.WriteString(" " + t.Type)
	}
	if t.Key != "" {
		b.WriteString(" " + t.Key)
	}
	if t.Op == ipc.OpHandle {
		fmt.Fprintf(&b, " 組字 %d 字", t.Preedit)
	}
	b.WriteString("｜")
	if !t.Engine.Locked.IsZero() {
		fmt.Fprintf(&b, "等鎖 %s 處理 %s ", Ms(t.Engine.Wait), Ms(t.Engine.Hold))
	}
	if t.Hooks > 0 {
		fmt.Fprintf(&b, "存檔 %s ", Ms(t.Hooks))
	}
	fmt.Fprintf(&b, "回寫 %s 共 %s ms", Ms(t.Write), Ms(t.Total()))
	if t.Failed {
		b.WriteString(" 失敗")
	}
	for i, c := range q.calls {
		if i == 0 {
			b.WriteString("｜")
		} else {
			b.WriteString("、")
		}
		fmt.Fprintf(&b, "%s %s", kinds[c.Kind], Ms(c.Total))
		if c.Settle >= time.Millisecond {
			fmt.Fprintf(&b, "（先等上一個 %s）", Ms(c.Settle))
		}
		if o := outcome(c.Err); o != "" {
			b.WriteString(" " + o)
		}
	}
	return b.String()
}

func (r *Recorder) append(text string) {
	if r.path == "" || text == "" {
		return
	}
	r.fileMu.Lock()
	defer r.fileMu.Unlock()
	if st, err := os.Stat(r.path); err == nil && st.Size() > maxBytes {
		_ = os.Remove(r.path)
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(text)
}
