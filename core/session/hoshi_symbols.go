package session

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
)

// fork 的符號規則（規格「符號」）：原則照微軟新注音，以下兩點優先於它。
//   - ` 打 `（全形時 ‵），不是微軟參考的前導鍵，也不開官方的符號選單（fork 拿掉了）。
//   - 明確打的符號（不是注音鍵的符號鍵）沒在組字時也留在組字區、不交給應用程式，但不參與組字：
//     中英混打時不併進後面的按鍵（`ji3 $ wu0␣` 是 我$天）。錢符號後面的數字照數字留（`$20␣` 是 $20␣），其他符號後面照注音。打到一半的英數照舊收下識別字、網址裡的符號（c++、user@x）。

// explicitSymbolKey：這一鍵是明確打的符號：鍵帽上不是字母、數字、空白，也不是注音鍵。
func explicitSymbolKey(r rune) bool {
	if r < '!' || r > '~' || unicode.IsLetter(r) || unicode.IsDigit(r) {
		return false
	}
	_, phonetic := layout.Standard.Symbol(r)
	return !phonetic
}

func (s *Session) explicitSymbol(k string) bool {
	return !s.english && len(k) == 1 && !(k == "=" && s.equalsPalette) && explicitSymbolKey(rune(k[0]))
}

// hoshiSymbolKey 排在官方的符號處理（styleKey、mixedKey）之前：` 與全形時的符號。
// 全形時照微軟：符號鍵都打全形（' ^ ` 是 ’ ︿ ‵，fullWidthText），留在組字區。
func (s *Session) hoshiSymbolKey(k string) bool {
	if s.cand != nil || !s.explicitSymbol(k) || s.fullWidthMixedKey(rune(k[0])) {
		return false
	}
	switch {
	case s.fullWidth:
		s.insertKeySymbol(k)
	case k == "`":
		s.insertStyleLiteral(k)
	default:
		return false
	}
	return true
}

var fullWidthSymbolKeys = map[string]string{"<": "《", ">": "》", "_": "——"}

func (s *Session) insertKeySymbol(k string) {
	text := s.symbolKeyText(k)
	s.insertStyleLiteral(text)
	s.markKeySymbol(s.cursor-utf8.RuneCountInString(text), k)
}

func (s *Session) symbolKeyText(k string) string {
	if g := fullWidthSymbolKeys[k]; g != "" {
		return g
	}
	return s.fullWidthText(k)
}

// 前兩組是微軟新注音 Ctrl+[ ] 打的【】按 ↓ 的清單（2026-10-29 實測，照畫面上的順序；微軟 Ctrl+] 按數字選到的跟畫面不一致，不照抄）
var symbolLists = [][]string{
	runes("【「『〔︹︻﹁﹃﹝［｢"), runes("】」』〕︺︼﹂﹄﹞］｣"),
	runes("《〈＜"), runes("》〉＞"),
	runes("$＄€£¥₩"),
}

// keySymbolLists 的鍵是 Ctrl＋標點的鍵名，或全形時打的那個字元
var keySymbolLists = func() map[string][]string {
	out := map[string][]string{
		proto.KeyCtrlComma: runes("，、﹐﹑"), proto.KeyCtrlPeriod: runes("。·‧﹒．"), proto.KeyCtrlSemicolon: runes("；﹔"), proto.KeyCtrlQuote: runes("、‘’′"),
		proto.KeyCtrlBracketLeft: runes("「【『〔︹︻﹁﹃﹝［｢"), proto.KeyCtrlBraceLeft: runes("【「『〔︹︻﹁﹃﹝［｢"),
		proto.KeyCtrlBracketRight: runes("」】』〕︺︼﹂﹄﹞］｣"), proto.KeyCtrlBraceRight: runes("】」』〕︺︼﹂﹄﹞］｣"),
		proto.KeyCtrlParenLeft: runes("（〔【〈《［｛"), proto.KeyCtrlParenRight: runes("）〕】〉》］｝"),
		"~": runes("～﹋﹌"), "@": runes("＠⊕⊙㊣﹫"), "#": runes("＃﹟"), "$": runes("＄$€£¥₩"), "%": runes("％﹪"), "^": runes("︿〈《︽﹤＜"),
		"&": runes("＆﹠"), "*": runes("＊×※╳﹡"), "(": runes("（︵﹙"), ")": runes("）︶﹚"), "_": {"——", "—", "―", "─", "－", "＿", "←", "→", "_"},
		"+": runes("＋±﹢"), "{": runes("｛︷﹛"), "}": runes("｝︸﹜"), "|": runes("｜↑↓∣∥︱︳︴"), "\"": {"＂"},
		"=": runes("＝≒≠≡≦≧﹦"), "[": runes("［「【『〔︹︻﹁﹃﹝｢"), "]": runes("］」】』〕︺︼﹂﹄﹞｣"), "\\": runes("＼↖↘﹨"), "'": runes("’‘′‵、"),
	}
	for _, same := range [][]string{
		{proto.KeyCtrlExclaim, "!", "！﹗"}, {proto.KeyCtrlColon, ":", "：︰﹕"}, {proto.KeyCtrlQuestion, "?", "？﹖"},
		{proto.KeyCtrlLess, "<", "《〈＜"}, {proto.KeyCtrlGreater, ">", "》〉＞"},
	} {
		out[same[0]], out[same[1]] = runes(same[2]), runes(same[2])
	}
	return out
}()

var closeKeys = map[string]string{
	proto.KeyCtrlBracketLeft: proto.KeyCtrlBracketRight, proto.KeyCtrlBraceLeft: proto.KeyCtrlBraceRight,
	proto.KeyCtrlParenLeft: proto.KeyCtrlParenRight, proto.KeyCtrlLess: proto.KeyCtrlGreater,
	"[": "]", "{": "}", "(": ")", "<": ">",
}

func (s *Session) markKeySymbol(at int, k string) {
	if _, ctrl := proto.CtrlPunct(k); !ctrl && !s.fullWidth {
		return
	}
	list := keySymbolLists[k]
	if list == nil {
		return
	}
	s.setSymbolList(at, list)
	if k == "^" {
		s.setBracket(at, bracketTag{key: '<', open: true, loose: true})
	}
}

func (s *Session) setSymbolList(at int, list []string) {
	s.altLists = maps.Clone(s.altLists) // 同 setBracket，不原地改
	if s.altLists == nil {
		s.altLists = map[int][]string{}
	}
	s.altLists[at] = list
}

// literalAlternatives 是組字區裡的符號 current 按 ↓ 的清單，第一項是它自己
func literalAlternatives(current string) []string {
	for _, list := range symbolLists {
		if slices.Contains(list, current) {
			return currentFirst(current, list)
		}
	}
	return symbolAlternatives(current)
}

// moneySymbols：後面的上排數字照數字的錢符號（規格「數字」）；其他符號後面照注音（我(班）。
var moneySymbols = []string{"$", "＄", "¥", "￥", "€", "£", "￡"}

// digitAfterMoney：數字鍵 k 緊接在錢符號（或接在它後面的字面數字，全形時是全形）後面，照數字留（$20、全形 ＄２０）。
func (s *Session) digitAfterMoney(k string) bool {
	if len(k) != 1 || k[0] < '0' || k[0] > '9' {
		return false
	}
	at := s.cursor - 1
	for at >= 0 && s.literals[at] && isDigitText(string(s.syls[at])) {
		at--
	}
	return at >= 0 && s.literals[at] && slices.Contains(moneySymbols, string(s.syls[at]))
}

// fullWidthMixedKey：全形時混打照常（fork）：大寫字母與打到一半的英數裡的符號跟半形一樣交給 mixedKey 併成一串
// （iPhone、c++），顯示與送出時再轉全形（snapshot、insertMixedLiteral）。
func (s *Session) fullWidthMixedKey(r rune) bool {
	if !s.fullWidth || s.english || !s.mixedInput() {
		return false
	}
	return r >= 'A' && r <= 'Z' || s.mixed.raw != "" && r >= '!' && r <= '~'
}

var symbolNames = func() map[string][]string {
	out := map[string][]string{}
	for _, e := range []struct{ symbols, names string }{
		{"✓ ✔ ☑ ✅", "勾 打勾 勾勾 勾選"},
		{"✗ ✘ × ☒ ❌", "叉 打叉 叉叉"},
		{"○ ◎ ● ◯ ⭕", "圈 圈圈 圓圈 圓形"},
		{"→ ← ↑ ↓ ⇒ ⇐ ↔ ⇔ ↗ ↘ ↖ ↙ ➡", "箭頭 箭號"},
		{"→ ⇒ ➡", "右箭頭"}, {"← ⇐", "左箭頭"}, {"↑", "上箭頭"}, {"↓", "下箭頭"}, {"↔ ⇔", "雙箭頭"}, {"↗ ↘ ↖ ↙", "斜箭頭"},
		{"★ ☆ ✦ ✧", "星星 星號 星形"},
		{"▲ △ ▼ ▽ ▶ ◀", "三角 三角形"},
		{"■ □ ▪ ▫", "方塊 方形 正方形"},
		{"◆ ◇", "菱形"},
		{"♥ ♡ ❤", "愛心 心形"},
		{"• ‧ · ・", "圓點 黑點 項目符號 間隔號"},
		{"※", "米字號"}, {"⚠", "注意 警告"},
		{"° ℃ ℉", "溫度"}, {"℃", "攝氏"}, {"℉", "華氏"},
		{"±", "加減 正負"}, {"×", "乘號"}, {"÷", "除號"}, {"≠", "不等於"}, {"≈ ≒", "約等於 大約等於"},
		{"≥", "大於等於"}, {"≤", "小於等於"}, {"∞", "無限大 無限"}, {"√", "根號"}, {"²", "平方"}, {"³", "立方"}, {"‰", "千分比"},
		{"©", "版權"}, {"®", "註冊"}, {"™", "商標"},
	} {
		for _, name := range strings.Fields(e.names) {
			out[name] = strings.Fields(e.symbols)
		}
	}
	return out
}()
