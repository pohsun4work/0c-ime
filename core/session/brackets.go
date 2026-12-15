package session

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

type bracketTag struct {
	key   byte // '[' '(' '<'
	open  bool
	auto  bool
	loose bool // 現在是不配對的符號：不跟別的括號配，換回括號時照 key 找回另一半
}

func (t bracketTag) autoClose() bool { return t.auto && !t.loose }

const bracketOpens, bracketCloses = "([{「【『〔︹︻﹁﹃﹝［｢（〈《｛“‘︽", ")]}」】』〕︺︼﹂﹄﹞］｣）〉》｝”’︾"

var bracketGlyphs = func() map[string]string {
	pairs := map[string]string{}
	open, close := []rune(bracketOpens), []rune(bracketCloses)
	for i := range open {
		pairs[string(open[i])] = string(close[i])
		pairs[string(close[i])] = string(open[i])
	}
	return pairs
}()

func isOpenGlyph(text string) bool {
	return utf8.RuneCountInString(text) == 1 && strings.Contains(bracketOpens, text)
}

func (s *Session) bracketKeyOf(k string) (key byte, open, ok bool) {
	switch k {
	case "[", "{", proto.KeyCtrlBracketLeft, proto.KeyCtrlBraceLeft:
		return '[', true, true
	case "]", "}", proto.KeyCtrlBracketRight, proto.KeyCtrlBraceRight:
		return '[', false, true
	case "(", proto.KeyCtrlParenLeft:
		return '(', true, true
	case ")", proto.KeyCtrlParenRight:
		return '(', false, true
	case proto.KeyCtrlLess:
		return '<', true, true
	case proto.KeyCtrlGreater:
		return '<', false, true
	case "<", ">":
		return '<', k == "<", s.fullWidth
	}
	return 0, false, false
}

func (s *Session) setBracket(at int, tag bracketTag) {
	s.brackets = maps.Clone(s.brackets) // 外殼淺複製整個 session 試查候選（copy_session_test.go），不能原地改
	if s.brackets == nil {
		s.brackets = map[int]bracketTag{}
	}
	s.brackets[at] = tag
}

func (s *Session) bracketKey(k string, key byte, open bool) (handled bool, commit string) {
	if s.mark != nil && open && s.wrapMarked(k, key) {
		return true, ""
	}
	before := len(s.syls)
	handled, commit = s.plainKey(k)
	if commit != "" || len(s.syls) <= before || s.cursor == 0 || !s.literals[s.cursor-1] {
		return handled, commit
	}
	text := string(s.syls[s.cursor-1])
	if _, paired := bracketGlyphs[text]; !paired || isOpenGlyph(text) != open {
		return handled, commit
	}
	if open {
		s.setBracket(s.cursor-1, bracketTag{key: key, open: true})
		s.insertCloseGlyph(bracketGlyphs[text])
		s.markKeySymbol(s.cursor-1, closeKeys[k])
		s.setBracket(s.cursor-1, bracketTag{key: key, auto: true})
		s.cursor--
		s.justClosed = true
	} else {
		s.closeBracket(key, text)
	}
	return handled, commit
}

func (s *Session) insertCloseGlyph(text string) {
	s.insertLiteral(text)
	if r := []rune(text); len(r) == 1 && r[0] < utf8.RuneSelf {
		if full, ok := layout.Standard.Punct(r[0]); ok {
			s.setLiteralKey(s.cursor-1, full)
		}
	}
}

func (s *Session) closeBracket(key byte, text string) {
	if at := s.scanBracket(s.cursor-2, -1, string(key), true); at >= 0 {
		if partner := bracketGlyphs[string(s.syls[at])]; partner != text {
			s.eraseBeforeCursor()
			s.insertCloseGlyph(partner)
		}
	}
	s.setBracket(s.cursor-1, bracketTag{key: key})
	if tag := s.brackets[s.cursor]; tag.autoClose() && tag.key == key {
		s.eraseAt(s.cursor)
	}
}

func (s *Session) eraseAt(at int) {
	cursor := s.cursor
	s.cursor = at + 1
	s.eraseBeforeCursor()
	s.cursor = cursor
	if cursor > at {
		s.cursor--
	}
}

// bracketAt 的 kind：鍵打的是鍵，其他是 "glyph"＋開括號字形，兩種不能撞名
func (s *Session) bracketAt(at int) (kind string, open, ok bool) {
	if tag, ok := s.brackets[at]; ok {
		return string(tag.key), tag.open, !tag.loose
	}
	g := string(s.syls[at])
	partner, paired := bracketGlyphs[g]
	if !paired || !s.literals[at] {
		return "", false, false
	}
	if isOpenGlyph(g) {
		return "glyph" + g, true, true
	}
	return "glyph" + partner, false, true
}

func (s *Session) matchingBracket(pos int) int {
	kind, open, ok := s.bracketAt(pos)
	if !ok {
		return -1
	}
	if open {
		return s.scanBracket(pos+1, 1, kind, false)
	}
	return s.scanBracket(pos-1, -1, kind, true)
}

// scanBracket 從 from 往 step 方向找 kind 這種括號裡還沒配對的 open 那一半
func (s *Session) scanBracket(from, step int, kind string, open bool) int {
	depth := 0
	for at := from; at >= 0 && at < len(s.syls); at += step {
		k, o, ok := s.bracketAt(at)
		if !ok || k != kind {
			continue
		}
		if o != open {
			depth++
		} else if depth == 0 {
			return at
		} else {
			depth--
		}
	}
	return -1
}

// replaceBracket 要在選取替換 pos 之前呼叫；回傳的收尾在替換完成後呼叫
// fresh：pos 是剛補完閉括號的開括號，之後只用 ↓、↑ 換過符號
func (s *Session) replaceBracket(pos int, text string, fresh bool) func() {
	old := string(s.syls[pos])
	tag, tagged := s.brackets[pos]
	if _, ok := bracketGlyphs[old]; !ok && !tagged {
		return func() {}
	}
	open := isOpenGlyph(old)
	at := s.matchingBracket(pos)
	if tag.loose {
		open = tag.open
		if open {
			at = s.scanBracket(pos+1, 1, string(tag.key), false)
		} else {
			at = s.scanBracket(pos-1, -1, string(tag.key), true)
		}
	}
	partner, paired := bracketGlyphs[text]
	if paired && isOpenGlyph(text) == open {
		if at >= 0 && (tag.loose || string(s.syls[at]) == bracketGlyphs[old]) {
			s.syls = slices.Clone(s.syls) // 同 setBracket，不原地改
			s.syls[at] = zhuyin.Syllable(partner)
			s.path = slices.Clone(s.path)
			for i, g := range s.path {
				if g.Start == at && g.End == at+1 {
					s.path[i].Word = partner
				}
			}
			if _, ok := s.literalKeys[at]; ok {
				s.literalKeys = maps.Clone(s.literalKeys)
				delete(s.literalKeys, at)
			}
		}
		return func() {
			if tagged {
				tag.loose = false
				s.setBracket(pos, tag)
			}
			if fresh && tag.open && at < 0 {
				cursor := s.cursor
				s.cursor = pos + 1
				s.insertCloseGlyph(partner)
				s.setBracket(pos+1, bracketTag{key: tag.key, auto: true})
				if cursor > pos+1 {
					cursor++
				}
				s.cursor = cursor
			}
		}
	}
	return func() {
		if fresh && at >= 0 && s.brackets[at].autoClose() {
			s.eraseAt(at)
		}
		if tagged {
			tag.loose = true
			s.setBracket(pos, tag)
		}
	}
}

func (s *Session) dropAutoClose() {
	if s.justClosed && s.brackets[s.cursor-1].open && s.brackets[s.cursor].autoClose() {
		s.eraseAt(s.cursor)
	}
}

func (s *Session) keepsJustClosed(r proto.Request) bool {
	switch {
	case r.Type == proto.Select:
		return s.cand != nil
	case r.Type != proto.Key:
		return false
	case r.Key == proto.KeyDown || r.Key == proto.KeyUp:
		return true
	case s.cand == nil:
		return false
	}
	switch r.Key {
	case proto.KeyPageUp, proto.KeyPageDown, proto.KeyEscape, proto.KeyEnter, " ":
		return true
	}
	return len(r.Key) == 1 && r.Key[0] >= '0' && r.Key[0] <= '9'
}

func (s *Session) typedEnd() int {
	end := len(s.syls)
	for end > s.cursor && s.brackets[end-1].autoClose() {
		end--
	}
	return end
}

func (s *Session) atEnd() bool { return s.cursor == s.typedEnd() }

func (s *Session) wrapMarked(k string, key byte) bool {
	start, end := s.markRange()
	if start == end {
		return false
	}
	open := s.openGlyph(k)
	if open == "" {
		return false
	}
	s.mark = nil
	s.cursor = end
	s.insertCloseGlyph(bracketGlyphs[open])
	s.cursor = start
	s.insertLiteral(open)
	s.setBracket(start, bracketTag{key: key, open: true})
	s.setBracket(end+1, bracketTag{key: key})
	s.markKeySymbol(start, k)
	s.markKeySymbol(end+1, closeKeys[k])
	s.cursor = end + 2
	return true
}

func (s *Session) wrapPair(k string) *proto.WrapPair {
	if _, open, ok := s.bracketKeyOf(k); !ok || !open || s.english || s.composing() {
		return nil
	}
	open := s.openGlyph(k)
	return &proto.WrapPair{Open: open, Close: bracketGlyphs[open]}
}

func (s *Session) openGlyph(k string) string {
	if p, ok := proto.CtrlPunct(k); ok {
		return p
	}
	if s.fullWidth {
		return s.symbolKeyText(k)
	}
	return k
}
