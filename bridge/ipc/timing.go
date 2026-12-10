package ipc

import (
	"time"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/engine"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// Timing 是一個請求的計時與類別，不含按鍵與文字。
type Timing struct {
	Op       string
	Type     string // handle 的請求種類
	Key      string // handle 按鍵的類別（KeyClass）
	Preedit  int    // 回覆的組字區字數
	Received time.Time
	Engine   engine.Timing
	Hooks    time.Duration // 回覆前的存檔排程與組字中加詞的存檔
	Write    time.Duration
	Done     time.Time
	Failed   bool
}

func (t Timing) Total() time.Duration { return t.Done.Sub(t.Received) }

// KeyClass 是按鍵請求的類別：字母、空白、數字、標點、其他。
func KeyClass(req proto.Request) string {
	if req.Type != proto.Key {
		return ""
	}
	k := req.Key
	if r, ok := proto.KeypadChar(k); ok {
		k = string(r)
	}
	if _, ok := proto.CtrlPunct(k); ok {
		return "標點"
	}
	r, size := utf8.DecodeRuneInString(k)
	if size == 0 || size != len(k) {
		return "其他"
	}
	switch {
	case r == ' ':
		return "空白"
	case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
		return "字母"
	case r >= '0' && r <= '9':
		return "數字"
	case r > ' ' && r <= '~':
		return "標點"
	}
	return "其他"
}
