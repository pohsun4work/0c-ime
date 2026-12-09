package session

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const maxMixedPending = 64

// mixedJoinSymbols 是不在注音鍵上、併進打到一半的英文的符號（search?q=1&x=2、C:\Users、don't、say"hi"、a<b，#233）。
// 併進去是暫定的：後面的按鍵接聲調組成中文時從符號後面切開（DNS<ji3 是 DNS<我，mixedBoundary）；
// 定案時結尾的符號單獨留下，↓ 第二項是全形（hello< ↓ 換成 hello，，insertMixedPrefix）。
const mixedJoinSymbols = `:\'"<>?&`

// pendingKeys keeps the physical spelling until a tone/boundary resolves it.
// Neither a repeated phonetic slot nor a proposed correction overwrites keys.
type pendingKeys struct {
	raw, accepted  string
	choice         int  // 0: infer, 1: literal, 2: phonetic (explicit selection), 3: repaired reading (Tab or ↓)
	assistedPrefix int  // raw 的前段保留了已接受補字；後續追加字元仍是自行輸入
	literal        int  // raw[:literal] 照字面，不併進注音或中文
	chosen         bool // Tab 換來、↓ 選的樣子：使用者要的就是它，不換回去；是英文時照樣補全、修正（mixedSwap）
	edited         bool // 退格改過選好的樣子（Tab、↓）：不跳小視窗，留到收尾；接著打注音鍵時整串照一般打字判斷（mixedKey）
}

// mixedComposer rejects lossy same-slot replacement while both languages compete.
// Explicit phonetic symbols still use the ordinary Composer replacement rules.
func (s *Session) mixedComposer(raw string) (zhuyin.Composer, bool) {
	var c zhuyin.Composer
	seen := map[zhuyin.Class]bool{}
	for _, k := range raw {
		sym, ok := layout.Standard.Symbol(k)
		cl := zhuyin.ClassOf(sym)
		if !ok || cl == zhuyin.None || cl == zhuyin.Tone || seen[cl] {
			return zhuyin.Composer{}, false
		}
		seen[cl] = true
		c.Add(sym)
	}
	return c, raw != ""
}

func (s *Session) mixedText() string { return s.mixedTextFor(true) }

// mixedTextFor：follow 為 false 時沒選過的待定按鍵不照空白的決定顯示（spaceShown、spaceNeuralLiteral）：
// 決定空白的規則（mixedKeepable）看這個樣子，不繞回來問空白的決定。
func (s *Session) mixedTextFor(follow bool) string {
	text := s.mixedShownFor(follow)
	if p := s.mixed; p.literal > 0 && text != p.raw && !strings.HasPrefix(text, p.raw[:p.literal]) {
		return p.raw
	}
	return text
}

func (s *Session) mixedShownFor(follow bool) string {
	p := s.mixed
	if p.accepted != "" {
		return p.accepted
	}
	if s.englishWord {
		return p.raw
	}
	if s.digitsPending() {
		if c, shown := s.digitsShown(); shown {
			return c.String()
		}
		return p.raw
	}
	// 接空白會經過冗餘音、打錯鍵修正組成中文的（gjn、5wu0），或按 Tab 換成修正讀音的（png）：直接顯示修正後的注音
	// （ㄙㄨ、5ㄊㄧㄢ、ㄕㄣ），組字區是什麼按空白就出什麼。
	if follow || p.choice != 0 {
		if at, done, ok := s.mixedRepairShown(); ok {
			return p.raw[:at] + string(done.Base())
		}
	}
	// 縮寫清單、使用者加的英文詞（ls、rm、kubectl，#146）：照字面，優先於一聲讀音與注音解釋。
	// ↓ 選了注音解釋（choice 2）照舊顯示注音。
	if p.choice == 0 && (s.literalWord(p.raw) || follow && s.spaceNeuralLiteral()) {
		return p.raw
	}
	// 數字鍵夾著標點鍵（2. 5/ 205;）照字面：空白會組成中文的由 spaceShown 顯示讀音（2. 的 ㄉㄡ），10:30 不變成「ㄅㄢ：3安」。
	// 接聲調仍組成中文（.3 → 偶），↓ 也仍可選注音解釋。
	if p.choice == 0 && !strings.ContainsFunc(p.raw, unicode.IsLetter) {
		return p.raw
	}
	// 數字與字母混在一起、任何聲調都組不成音節（5pm、3d）：照字面，不顯示成「ㄓㄩㄣ」再整串送出注音。
	if p.choice == 0 && strings.ContainsFunc(p.raw, unicode.IsDigit) && !s.mixedReachable(p.raw) {
		return p.raw
	}
	// 英數寫法（u2、o1、3x、3nm、4k，#249）：照字面，不顯示成「ㄉㄧ」「3ㄙㄩ」再整串送出注音。
	if p.choice == 0 && (s.digitThenLetters(p.raw) || s.reversedAlnum(p.raw)) {
		return p.raw
	}
	if p.choice == 0 && len(p.raw) >= 2 && s.afterEnglish() && s.keysWordNoFirstTone(p.raw) {
		return p.raw
	}
	c, phonetic := s.mixedComposer(p.raw)
	if !phonetic || p.choice == 1 || mixedLetterWord(p.raw) && s.mixedEnglishWord(p.raw) {
		return p.raw
	}
	// Completable 對 ㄘㄛ（hi）這種沒有任何聲調有字的組合也成立：英文詞的開頭要真的組得成字才顯示注音
	englishPrior := len(p.raw) >= 2 && len(s.englishPrefix(p.raw, 1)) > 0
	if p.choice == 2 || zhuyin.Completable(zhuyin.Syllable(c.String())) && (!englishPrior || s.mixedKeepsZhuyin(p.raw)) {
		return c.String()
	}
	return p.raw
}

func (s *Session) clearMixed() {
	s.mixed = pendingKeys{}
	s.englishWord = false
}

func (s *Session) insertMixedReading(syl zhuyin.Syllable, keys string) {
	pos := s.cursor
	s.insert(syl)
	if s.mixedKeys == nil {
		s.mixedKeys = map[int]string{}
	}
	s.mixedKeys[pos] = keys
}

// insertMixedTyped 收進中英混打以聲調鍵完成的音節。自己沒有字、只能當更長的詞開頭的音節
// （ㄟ 只有「工口」），和一般注音模式一樣原樣留下注音，下一個音節能和它成詞時再收回（#107）。
func (s *Session) insertMixedTyped(syl zhuyin.Syllable, keys string) {
	if s.joinPrefixLiteral(syl) {
		if s.mixedKeys == nil {
			s.mixedKeys = map[int]string{}
		}
		s.mixedKeys[s.cursor-1] = keys
		return
	}
	s.refresh()
	decodable := len(s.syls) == 0 || len(s.path) > 0 || s.nearReading
	saved := s.saveSyllables()
	s.insertMixedReading(syl, keys)
	if s.refresh(); decodable && len(s.path) > 0 && !s.completeDecodable() {
		s.restoreSyllables(saved)
		s.insertSyllableLiteral(baseComposer(syl), syl)
		s.pendingLiterals[len(s.pendingLiterals)-1].prefix = true
	}
}

// insertMixedSyllables 收進混打組成的音節：一個音節時 keys 整段是它的原按鍵（規則的音節不一定照順序），
// 多個時以聲調鍵分段（神經的切法，toneChunks）。
func (s *Session) insertMixedSyllables(syls []zhuyin.Syllable, keys string) {
	if len(syls) == 1 {
		s.insertMixedTyped(syls[0], keys)
		return
	}
	for i, k := range toneChunks(keys) {
		s.insertMixedTyped(syls[i], k)
	}
}

// baseComposer 回傳 syl 不帶聲調的組音狀態。
func baseComposer(syl zhuyin.Syllable) zhuyin.Composer {
	var c zhuyin.Composer
	for _, r := range string(syl.Base()) {
		c.Add(r)
	}
	return c
}

func (s *Session) shiftMixedKeys(at, delta int) {
	s.mixedKeys = shiftKeys(s.mixedKeys, at, delta)
}

func (s *Session) originalMixedKeys(pos, length int) string {
	var keys strings.Builder
	for at := pos; at < pos+length; at++ {
		if s.mixedKeys[at] == "" {
			return ""
		}
		keys.WriteString(s.mixedKeys[at])
	}
	return keys.String()
}

// mixedPending 回報暫存按鍵目前是否顯示成未打完的注音（text 為 mixedText），並回傳其組音狀態。
func (s *Session) mixedPending(text string) (zhuyin.Composer, bool) {
	c, ok := s.mixedComposer(s.mixed.raw)
	return c, !s.englishWord && ok && s.mixed.accepted == "" && text == c.String()
}

// mixedEraseAt 回傳退格要刪的待定按鍵位置。顯示成注音時跟一般注音一樣照畫面順序刪最後一個符號（#309：
// i j 畫面 ㄨㄛ，退格剩 ㄨ），照字面顯示時刪最後按的。asTyped：這次退格才收回、畫面上還是原按鍵（照原按鍵留下的 nj 退格剩 n）。
func (s *Session) mixedEraseAt(asTyped bool) int {
	raw := s.mixed.raw
	at := len(raw) - 1
	if asTyped {
		return at
	}
	if _, phonetic := s.mixedPending(s.mixedText()); !phonetic {
		return at
	}
	last := zhuyin.None
	for i, k := range raw {
		sym, _ := layout.Standard.Symbol(k)
		if cl := zhuyin.ClassOf(sym); cl > last {
			at, last = i, cl
		}
	}
	return at
}

// flushMixed 讓待定按鍵定案（符號、數字鍵盤等）：型號的 0 連前面的字改回原按鍵（settleTokenAn）；
// 顯示成還沒打完的注音時照原按鍵留下（insertPendingKeys），↓ 選過注音的照注音。
func (s *Session) flushMixed() {
	s.settleTokenAn()
	s.settleMixed(false)
}

// settleShown 讓待定按鍵照畫面定案（Enter、移動游標）：顯示成注音的照注音留下（gjn 的 ㄙㄨ、20 的 ㄉㄢ、型號的 GT版ㄢ），
// 多鍵又怎樣都組不成字的照原按鍵（nm）。
func (s *Session) settleShown() {
	_, _, repaired := s.mixedRepairShown()
	s.settleMixed(repaired || s.mixedKeepsZhuyin(s.mixed.raw))
}

// settleMixed：keepZhuyin 時顯示成還沒打完的注音照注音留下（settleShown、點注音鍵接著組），其他定案照原按鍵。
// Tab 換成的（png 的 ㄕㄣ）照選的。
func (s *Session) settleMixed(keepZhuyin bool) {
	if s.mixed.raw == "" {
		return
	}
	raw, text := s.mixed.raw, s.mixedText()
	cut, done, repaired := s.mixedRepairShown()
	if repaired && s.mixed.choice == 0 && !keepZhuyin {
		repaired, text = false, raw
	}
	c, phonetic := s.mixedPending(text)
	zhuyinText := phonetic && (keepZhuyin || s.mixed.choice == 2)
	if !phonetic && !repaired {
		s.reviseLetterI(text)
	}
	previous, at := slices.Clone(s.path), s.cursor
	before := len(s.syls)
	assisted, explicit := s.mixed.accepted != "", s.mixed.choice == 1
	pending, assistedPrefix := s.mixed, s.mixed.assistedPrefix
	s.clearMixed()
	switch {
	case repaired:
		s.insertMixedPrefix(raw[:cut], false, false)
		s.comp = baseComposer(done)
		pending.raw, pending.assistedPrefix = raw[cut:], max(0, assistedPrefix-cut)
		s.insertPendingZhuyin(pending)
	case zhuyinText:
		s.comp = c
		s.insertPendingZhuyin(pending)
	case phonetic:
		s.insertPendingKeys(raw)
	default:
		s.insertMixedPrefix(text, assisted, explicit)
		if text == raw && pending.choice == 0 && !assisted && s.literalTextIs(at, s.cursor, raw) {
			s.pendingLiterals = append(s.pendingLiterals, pendingLiteral{start: at, mixed: pending, fullWidth: s.fullWidth})
		}
		for pos := at; pos < at+min(assistedPrefix, len([]rune(text))); pos++ {
			origin := s.mixedOrigins[pos]
			origin.assisted = true
			s.mixedOrigins[pos] = origin
		}
	}
	s.refresh() // Enter must include newly materialized literals even with neural display caching.
	s.keepMixedDisplay(previous, at, len(s.syls)-before)
}

// mixedTrailingSymbol：待定按鍵是英文後面接著剛併進去的 mixedJoinSymbols（hello<）。
func (s *Session) mixedTrailingSymbol() bool {
	return s.mixed.accepted == "" && joinedSymbolAtEnd(s.mixed.raw)
}

func joinedSymbolAtEnd(text string) bool {
	return len(text) > 1 && strings.ContainsRune(mixedJoinSymbols, rune(text[len(text)-1]))
}

// insertMixedPrefix 照字面插入待定按鍵定案的文字；結尾是併進英文的符號時那個符號單獨插入（insertPunctKey），
// ↓ 第二項是全形：hello< 定案後在 < 上按 ↓ 換得到「，」。
func (s *Session) insertMixedPrefix(text string, assisted, explicit bool) {
	s.releaseDigitHeld(text)
	if !joinedSymbolAtEnd(text) {
		s.insertMixedLiteral(text, assisted, explicit)
		return
	}
	s.insertMixedLiteral(text[:len(text)-1], assisted, explicit)
	s.insertPunctKey(text[len(text)-1:])
}

// reviseLetterI（#69）：「i␣」先當成「喔」；緊接著打出的是完整英文單字（i am、i think、
// i love you）時，回頭改成英文 i 加空白。句尾或後面接中文的「i␣」照舊是喔；i7 是明確的聲調，不改。
// 使用者選過候選（鎖定）的字也不改。
func (s *Session) reviseLetterI(word string) {
	at := s.cursor - 1
	if len([]rune(word)) < 2 || !s.mixedEnglishWord(word) || at < 0 || s.literals[at] || s.mixedKeys[at] != "i " {
		return
	}
	for start, lock := range s.locks {
		if start <= at && at < start+lock.Len {
			return
		}
	}
	s.eraseBeforeCursor()
	s.insertMixedLiteral("i ", false, false)
	s.refresh()
}

// Materializing already visible pending text is not a new Chinese input event.
// Preserve its surrounding displayed words, including neural decisions, without
// manufacturing manual-selection locks or performing another inference on Enter.
func (s *Session) keepMixedDisplay(previous []decode.Seg, at, delta int) {
	if len(previous) == 0 || delta <= 0 {
		return
	}
	var path []decode.Seg
	inserted := false
	add := func() {
		for pos := at; pos < at+delta; pos++ {
			path = append(path, decode.Seg{Word: string(s.syls[pos]), Start: pos, End: pos + 1})
		}
		inserted = true
	}
	for _, g := range previous {
		switch {
		case g.End <= at:
			path = append(path, g)
		case g.Start >= at:
			if !inserted {
				add()
			}
			g.Start += delta
			g.End += delta
			path = append(path, g)
		default:
			word, cut := []rune(g.Word), at-g.Start
			left, right := g, g
			left.Word, left.End = string(word[:cut]), at
			right.Word, right.Start, right.End = string(word[cut:]), at+delta, g.End+delta
			path = append(path, left)
			add()
			path = append(path, right)
		}
	}
	if !inserted {
		add()
	}
	s.path = path
	s.shownPath, s.shownSyls = slices.Clone(path), slices.Clone(s.syls)
	for _, g := range path {
		for i, r := range []rune(g.Word) {
			if !s.literals[g.Start+i] {
				s.displayed[g.Start+i] = string(r)
			}
		}
	}
}

// mixedSwap：待定按鍵按 Tab 換成的另一個樣子，也就是小視窗顯示的那一個；回傳換過去的狀態與它在組字區的文字。
// 沒有小視窗時 Tab 不動，所以兩者都只看這裡。
//   - 顯示成注音的：只有一聲沒有字的英文詞、重複按合併的注音換成原按鍵（keysSwapShown，choice 1），之後的空白就是空白。
//   - 照英文顯示的、選了原按鍵的：英文補全（hel → helped、Tab 或 ↓ 選 up → upon）優先，其次是拼字修正。
//     大小寫混著的（YouTube、iPhone）多是專有名詞，不修正；只去掉結尾幾鍵的修正（helloj → hello：後面在打中文）不給。
//   - Tab 換來、↓ 選的不換回去（↓ 選了 5 不換回 ㄓ），英文照樣補全、修正；
//     收下的英文詞、退格改過選好的不再換（hi → high、some 退格 som）。
func (s *Session) mixedSwap() (next pendingKeys, text string, ok bool) {
	p := s.mixed
	if p.raw == "" || p.accepted != "" || p.edited || s.cand != nil || s.english || s.englishWord {
		return p, "", false
	}
	if p.choice >= 2 {
		switch {
		case p.chosen:
			return p, "", false
		case s.spaceNeuralLiteral():
			return p.with(0), p.raw, true
		}
		return p.with(1), p.raw, true
	}
	if !p.chosen && s.mixedText() != p.raw {
		if s.keysSwapShown() {
			return p.with(1), p.raw, true
		}
		return p, "", false
	}
	word := p
	english := len(p.raw) >= 2 && !s.vocabEnglish(p.raw) // 補全與拼字修正至少兩個字母，使用者加的英文詞不換
	if english && (p.chosen || !s.zhuyinNotEnglish(p.raw)) {
		for _, c := range s.englishPrefix(p.raw, 5) {
			if len(c.Text) >= len(p.raw)+2 { // 補全至少多兩個字母
				word.accepted = c.Text
				return word, c.Text, true
			}
		}
	}
	if english && !mixedCase(p.raw) {
		if cs := s.englishCorrections(p.raw, 1); len(cs) > 0 && !strings.HasPrefix(p.raw, cs[0].Text) {
			word.accepted = cs[0].Text
			return word, cs[0].Text, true
		}
	}
	return p, "", false
}

// mixedCase：字首以外有大寫、又不是全大寫（YouTube、iPhone）。
func mixedCase(raw string) bool {
	return strings.ContainsFunc(raw[1:], unicode.IsUpper) && strings.ContainsFunc(raw, unicode.IsLower)
}

// zhuyinNotEnglish：組得成字的注音、本身不是英文詞（ao 的 ㄇㄟ、zi 的 ㄈㄛ）：多半在打中文，不給英文補全。
func (s *Session) zhuyinNotEnglish(raw string) bool {
	_, ok := s.inOrderSyllable(raw)
	return ok && !s.mixedEnglishWord(raw)
}

// inOrderSyllable：按鍵照注音組得成一個可以接聲調的音節（su 的 ㄋㄧ）。
func (s *Session) inOrderSyllable(raw string) (zhuyin.Syllable, bool) {
	c, ok := s.mixedComposer(raw)
	syl := zhuyin.Syllable(c.String())
	return syl, ok && zhuyin.Completable(syl)
}

func (s *Session) keysWordNoFirstTone(raw string) bool {
	if !s.mixedEnglishWord(raw) {
		return false
	}
	_, firstTone := s.mixedReading(raw, zhuyin.Tone1)
	return !firstTone
}

func (s *Session) keysSwapShown() bool {
	raw := s.mixed.raw
	if at, _, ok := s.mixedRepairShown(); ok {
		r := s.scanSyllableRepair(raw[at:], at > 0)
		return r.merged && !r.fixed
	}
	return s.keysWordNoFirstTone(raw)
}

// with：Tab 換成 choice 的樣子。
func (p pendingKeys) with(choice int) pendingKeys {
	p.choice, p.chosen = choice, true
	return p
}

// mixedSuggestion：Tab 換成的英文詞（補全或拼字修正），不是英文時是空字串。
func (s *Session) mixedSuggestion() string {
	next, _, ok := s.mixedSwap()
	if !ok {
		return ""
	}
	return next.accepted
}

// trimAccepted：Tab、↓ 收下的英文詞是使用者選的，退格刪它的最後一個字母（some → som），不退回原按鍵；
// 剩下的照字面留到收尾（choice 1），不再跳小視窗。↓ 選的帶聲調注音（co6 的 ㄏㄟˊ）刪了不是按鍵，照舊退回原按鍵。
func (s *Session) trimAccepted() {
	w := s.mixed.accepted
	if strings.ContainsFunc(w, func(r rune) bool { return r > unicode.MaxASCII }) {
		s.mixed.accepted = ""
		return
	}
	rest := w[:len(w)-1]
	s.mixed = pendingKeys{raw: rest, choice: 1, edited: true, assistedPrefix: len(rest), literal: len(rest)}
}

func (s *Session) acceptMixed() bool {
	next, _, ok := s.mixedSwap()
	if ok {
		s.mixed = next
	}
	return ok
}

// openMixedCandidates 開待定按鍵的 ↓ 清單，跟其他改組字區的清單同一種排法（P8）：第一個是畫面上的樣子，接著中文字、英文字，
// 照順序打的原按鍵、注音排最後（ji3a 是 a / and / as / are / at / ㄇ；ji3ap 畫面是 ㄇㄣ 時原按鍵 ap 在最後）。
// 不照順序的原按鍵（u2, 畫面是 ㄉㄧㄝ）是另一種可能，排第二。
// 畫面上的樣子不是清單裡的哪一項（照空白的決定顯示的 aㄆㄚ）時補在第一個，選了不動。
func (s *Session) openMixedCandidates() {
	raw := s.mixed.raw
	if raw == "" {
		return
	}
	type entry struct{ text, char string }
	var all []entry
	inOrder := s.typedInOrder(raw)
	if !inOrder {
		all = append(all, entry{text: raw})
	}
	// #146：照字面留下、結尾是聲調鍵的按鍵（句首或空白、英文後的 u1,6、u2,6）有完整讀音時列那個讀音的中文字，
	// 選了就是那個字；預設顯示仍是原按鍵。
	at, syl, chars := s.mixedToneChars()
	for _, char := range chars {
		all = append(all, entry{raw[:at] + char, char})
	}
	for _, word := range s.englishPrefix(raw, 5) {
		all = append(all, entry{text: word.Text})
	}
	for _, word := range s.englishCorrections(raw, 3) {
		all = append(all, entry{text: word.Text})
	}
	if inOrder {
		all = append(all, entry{text: raw})
	}
	if comp, ok := s.mixedComposer(raw); ok {
		all = append(all, entry{text: comp.String()})
	}
	if text, ok := s.repairedText(raw); ok {
		all = append(all, entry{text: text})
	}
	// 結尾是聲調鍵、但組不成中文而照字面顯示的按鍵（co6）：混打照舊顯示原按鍵，↓ 另給帶聲調的
	// 原樣注音（ㄏㄟˊ），與一般模式原樣留下的音節相同（#109）。
	if len(raw) > 1 {
		if sym, ok := layout.Standard.Symbol(rune(raw[len(raw)-1])); ok && zhuyin.ClassOf(sym) == zhuyin.Tone {
			if comp, ok := s.mixedComposer(raw[:len(raw)-1]); ok {
				if done, ok := comp.Add(sym); ok {
					all = append(all, entry{text: string(done)})
				}
			}
		}
	}
	c := &candState{start: s.cursor, mixed: true, mixedAt: at, mixedSyl: syl, mixedChars: map[int]string{}}
	shown := entry{text: s.mixedText()}
	if i := slices.IndexFunc(all, func(e entry) bool { return e.text == shown.text }); i >= 0 {
		shown = all[i]
	} else {
		c.flips = map[int]flipPick{0: {keep: true}}
	}
	seen := map[string]bool{}
	for _, e := range append([]entry{shown}, all...) {
		if e.text == "" || seen[e.text] {
			continue
		}
		seen[e.text] = true
		if e.char != "" {
			c.mixedChars[len(c.items)] = e.char
		}
		c.items = append(c.items, rawCandidate(e.text))
	}
	s.cand = c
}

// mixedRight：有待定按鍵時 → 是選原按鍵，同 ↓ 選原按鍵：選了就定，不換回去，游標不動（up 的 ㄧㄣ 按 → 是 up，再按空白是 up␣）。
// 型號的 0（GT版ㄢ）連前面的字一起改回原按鍵（GT1030），Tab 收下的（hello）也回到原按鍵（hel）。
// 已經是原按鍵（選過的、退格改過的）時照常移動游標；在最後面沒有地方可移，一樣吃掉。
func (s *Session) mixedRight() bool {
	p := s.mixed
	if p.raw == "" {
		return false
	}
	if p.choice == 1 && p.accepted == "" {
		return s.cursor == len(s.syls)
	}
	s.settleTokenAn()
	s.pickKeys()
	return true
}

func (s *Session) pickKeys() {
	s.mixed.accepted, s.mixed.choice, s.mixed.chosen, s.mixed.edited = "", 1, true, false
}

func (s *Session) selectMixed(id int) bool {
	if s.cand == nil || id < 0 || id >= len(s.cand.items) {
		return false
	}
	if char, ok := s.cand.mixedChars[id]; ok {
		at, syl, raw := s.cand.mixedAt, s.cand.mixedSyl, s.mixed.raw
		s.cand = nil
		s.clearMixed()
		if at > 0 {
			s.insertMixedLiteral(raw[:at], false, false)
		}
		pos := s.cursor
		s.insertMixedReading(syl, raw[at:])
		s.locks[pos] = decode.Lock{Word: char, Len: 1}
		s.refresh()
		return true
	}
	text := s.cand.items[id].Entry.Surface
	s.pickKeys()
	if text != s.mixed.raw {
		if comp, ok := s.mixedComposer(s.mixed.raw); ok && text == comp.String() {
			s.mixed.choice = 2
		} else if repaired, ok := s.repairedText(s.mixed.raw); ok && text == repaired {
			s.mixed.choice = 3
		} else {
			s.mixed.accepted = text
		}
	}
	s.cand = nil
	return true
}

// mixedToneCharLimit：照字面的按鍵在 ↓ 列出的中文字數。選了之後在那個字上再按 ↓ 就是完整的單字清單。
const mixedToneCharLimit = 5

// mixedToneChars（#146）：待定按鍵以聲調鍵結尾、照字面留下時（#200 的 u1,6、#175 的反序數字、罕用字），
// 找出聲調前的按鍵組成的完整讀音與它的中文字，供 ↓ 選字。按鍵可以反序（u1, 是 ㄧㄅㄝ，組成 ㄅㄧㄝ）。
// 前段可以照字面留下（hellou2,6 → hello＋疊）：整串優先，其次是 mixedLiteralPrefix 認得的切法（已知英文字、數字或標點）；
// 字典不認得的英文前段只在後段照順序打、組成常用字時切（#241：gcp187 → gcp吧，nina87 → nin嗎；kevin87 不列 kevi挲）。
// 字依句首的單字機率排序（含個人選過的字）；讀音只能當詞頭、沒有單字時不列。
func (s *Session) mixedToneChars() (int, zhuyin.Syllable, []string) {
	raw := s.mixed.raw
	if len(raw) < 2 || s.mixed.accepted != "" {
		return 0, "", nil
	}
	sym, ok := layout.Standard.Symbol(rune(raw[len(raw)-1]))
	if !ok || zhuyin.ClassOf(sym) != zhuyin.Tone {
		return 0, "", nil
	}
	body, key := raw[:len(raw)-1], raw[len(raw)-1:]
	for at := 0; at < len(body); at++ {
		prefix, rest := body[:at], body[at:]
		if at > 0 && !s.mixedLiteralPrefix(prefix, rest, key) && (!asciiLetters(prefix) || len(rest) < 2 || !s.keysInSyllableOrder(rest)) {
			continue
		}
		done, ok := s.mixedReading(rest, sym)
		if !ok {
			continue
		}
		if at > 0 && !s.mixedLiteralPrefix(prefix, rest, key) && s.mixedSyllableScore(done) < mixedUnknownWordFloor {
			continue
		}
		reading := []zhuyin.Syllable{done}
		dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
		pinned := func(w string) bool { return s.model.PickedSingle(done, w) || s.model.VocabReading(w, reading) }
		var chars []string
		for _, c := range dec.Candidates(input.Exact{}.Expand(reading), 0, 1, dec.InitialLeft(), pinned) {
			if len(chars) == mixedToneCharLimit {
				break
			}
			chars = append(chars, c.Entry.Surface)
		}
		if len(chars) > 0 {
			return at, done, chars
		}
	}
	return 0, "", nil
}

// A complete phonetic reading must be reachable in the current Chinese context.
// This also admits a syllable available only as part of a multi-syllable word.
func (s *Session) mixedReading(raw string, tone rune) (zhuyin.Syllable, bool) {
	c, ok := s.mixedComposer(raw)
	if !ok {
		return "", false
	}
	done, ok := c.Add(tone)
	if !ok {
		return "", false
	}
	done = s.neutralFallback(done)
	return done, s.readingReachable(done)
}

// readingReachable reports whether a syllable typed at the cursor can start or
// continue a dictionary word, alone or after the preceding Chinese syllables.
func (s *Session) readingReachable(done zhuyin.Syllable) bool {
	return len(s.model.Source().Exact([]zhuyin.Syllable{done})) > 0 || s.model.Source().HasPrefix([]zhuyin.Syllable{done}) ||
		s.readingContinues(done)
}

// readingContinues：音節接在游標前面的中文音節後面，成為詞庫裡的詞或詞的開頭（手＋ㄓㄡˇ 是手肘）。
func (s *Session) readingContinues(done zhuyin.Syllable) bool {
	if p, ok := s.prefixLiteralBefore(); ok { // 和原樣留下的詞頭注音成詞（#107）
		seq := []zhuyin.Syllable{p.syllable(), done}
		if len(s.model.Source().Exact(seq)) > 0 || s.model.Source().HasPrefix(seq) {
			return true
		}
	}
	begin := s.cursor
	for begin > 0 && !s.literals[begin-1] {
		begin--
	}
	begin = max(begin, s.cursor-decode.MaxWordLen+1)
	for at := begin; at < s.cursor; at++ {
		seq := append(append([]zhuyin.Syllable{}, s.syls[at:s.cursor]...), done)
		if len(s.model.Source().Exact(seq)) > 0 || s.model.Source().HasPrefix(seq) {
			return true
		}
	}
	return false
}

// neutralFallback（#69）：句尾語氣詞常打成輕聲，詞庫卻只收一聲，例如 ㄛ˙ 沒有字、
// ㄛ 是「喔」。輕聲讀音在目前語境完全找不到時改用一聲；有字或一聲也沒有時維持原樣。
func (s *Session) neutralFallback(done zhuyin.Syllable) zhuyin.Syllable {
	if done.ToneOf() != 5 || s.readingReachable(done) {
		return done
	}
	if first := done.WithTone(1); s.readingReachable(first) {
		return first
	}
	return done
}

// mixedToneAction 是聲調鍵或空白收尾待定按鍵的做法：decideMixedTone 照規則決定，applyMixedTone 套用。
type mixedToneAction struct {
	kind mixedToneKind
	at   int // mixedToneSyllable：raw[:at] 照字面，raw[at:] 加這一鍵照順序組成 syls（規則只有一個音節；神經的切法以聲調鍵分成多個）
	syls []zhuyin.Syllable
	// plain：mixedToneSyllable 的前段直接照字面插入，結尾的併入符號不另外分開（見 insertMixedPrefix）
	plain  bool
	fixed  bool            // 不問神經、不回頭比
	choice int             // mixedToneKeep：以這個 choice 顯示的注音留下
	mark   zhuyinKeyOrigin // mixedToneKeep：留下後記的來源；0 不記
}

type mixedToneKind uint8

const (
	mixedToneLiteral      mixedToneKind = iota // 不收尾：聲調鍵照字面併進待定按鍵、空白照打（mixedKey 接著處理）
	mixedToneSyllable                          // 前段照字面、後段組成音節
	mixedToneSpace                             // 待定按鍵照畫面定案，再打空白（flushMixed）
	mixedToneSpaceAsTyped                      // 待定按鍵照原按鍵定案，再打空白（flushMixedAsTyped）
	mixedToneKeep                              // 原樣留下注音（keepMixedSyllable）
)

// finishMixedTone：聲調鍵或空白收尾待定按鍵，回 false 時由 mixedKey 接著照字面處理。
// 使用者自己的選擇與詞（Tab 選的修正、加的英文詞、選過的注音文）先照辦；其他照 decideMixedTone。
func (s *Session) finishMixedTone(key string) bool {
	sym, ok := layout.Standard.Symbol([]rune(key)[0])
	if !ok || zhuyin.ClassOf(sym) != zhuyin.Tone || s.mixed.choice == 1 || s.mixed.accepted != "" {
		return false
	}
	raw := s.mixed.raw
	// Tab 換成修正讀音的（png → ㄕㄣ）：空白、聲調鍵照修正組字（身、審）；這個聲調組不成時照沒選過的判斷。
	if s.mixed.choice == 3 {
		if at, done, ok := s.repairFor(raw, key, sym); ok {
			return s.applyMixedTone(mixedSyllable(at, done), key, sym)
		}
		s.mixed.choice = 0
	}
	// 縮寫清單、使用者加的英文詞接空白照字面送出（url␣ 不是「交」、ls␣ 不是「孬」）；使用者加的英文詞裡的聲調鍵（ipv6 的 6）
	// 打到一半時也不當聲調。其他聲調鍵（ms3、ls3）照舊組成中文，↓ 選了注音解釋後空白也照舊完成一聲。
	if s.mixed.choice != 2 && (key == " " && s.literalWord(raw) || key != " " && s.vocabEnglishPrefix(raw+key)) {
		return false
	}
	// 選過的注音文（我＋2␣ → 我ㄉ，#208）：跟 ↓ 選了注音解釋再按空白同一條路。
	if key == " " && s.mixed.literal == 0 && s.zhuyinKeyHabit(raw) && s.mixedKeepable(2, sym) {
		return s.applyMixedTone(mixedToneAction{kind: mixedToneKeep, choice: 2, mark: zhuyinKeyApplied}, key, sym)
	}
	var act mixedToneAction
	var visit *mixedRevisit
	var gap float64
	if key == " " && s.mixed.choice == 0 {
		_, act, visit = s.mixedSpaceAction() // 組字區照著顯示的那個決定
		gap = s.spaceMemo.gap
		if visit == nil && s.digitsPending() {
			visit = s.digitSpaceRevisit(act)
		}
	} else {
		act, visit, gap, _ = s.neuralMixedTone(s.decideMixedTone(raw, key, sym), raw, key, sym)
	}
	if lit := s.mixed.literal; lit > 0 && (act.kind == mixedToneKeep || act.kind == mixedToneSyllable && act.at < lit) {
		act, visit = mixedToneAction{}, nil
	}
	if visit != nil && act.kind == mixedToneLiteral {
		act = mixedToneAction{kind: mixedToneSpace} // 照原樣接空白（同 mixedKey）在這裡打，才記得到回頭比的位置
	}
	// 神經比過兩種以上的切法（gap 是有限的正數；規則自己決定的是 +Inf，沒問到的是 0）才算判過，↓ 才翻邊。
	judged := act.kind == mixedToneSyllable && gap > 0 && !math.IsInf(gap, 1)
	before := len(s.syls)
	if !s.applyMixedTone(act, key, sym) {
		return false
	}
	added := len(s.syls) - before
	if judged {
		s.markJudged(s.cursor-added, raw[:act.at])
	}
	if visit != nil && added > 0 && s.cursor == len(s.syls) {
		v := *visit // spaceMemo 留著的那份不跟著改
		v.start, v.syls, v.checked = s.cursor-added, slices.Clone(s.syls[s.cursor-added:]), len(s.syls)
		s.keepRevisit(&v)
	}
	return true
}

func mixedSyllable(at int, done zhuyin.Syllable) mixedToneAction {
	return mixedToneAction{kind: mixedToneSyllable, at: at, syls: []zhuyin.Syllable{done}}
}

// decideMixedTone 照規則決定聲調鍵或空白怎麼收尾待定按鍵 raw，不改狀態。
func (s *Session) decideMixedTone(raw, key string, sym rune) mixedToneAction {
	var literal mixedToneAction
	// 已知的英數詞、使用者選回原按鍵學到的英數詞（#249）。
	if s.mixed.choice == 0 && key != " " && s.literalToken(raw+key) {
		return literal
	}
	// 英文字接數字的英數詞接空白（win10␣、java8␣、i9␣、gen5␣）照字面，不切成 win班、java阿（#249）；
	// 不是英數詞的（Line5␣、BUG5␣、mini0␣）照舊是 Line之、BUG之、mini安。只看 alnum.tsv：個人英文學到的字母詞（rup）接空白照舊是中文（#247）。
	if s.mixed.choice == 0 && key == " " && english.Alnum(raw) == english.AlnumLiteral {
		return literal
	}
	// Keep the one-letter English word a. Other collisions, including i
	// (ㄛ 喔, #69), let a reachable Chinese reading win the tone; uppercase I is
	// not a phonetic key and stays English. Literal selection above opts out.
	if key == " " && mixedLetterWord(raw) && s.mixed.choice != 2 && s.mixedEnglishWord(raw) {
		return literal
	}
	if s.mixed.choice == 0 && digitKeys(raw) {
		if key == " " {
			return s.digitsSpace() // 空白照畫面
		}
		if digitsRun(raw) {
			return literal // 整串上排數字鍵 4 個以上照數字（2104）
		}
	}
	if s.mixed.choice == 0 {
		if at, done, ok := s.digitSlip(raw, key, sym); ok {
			act := mixedSyllable(at, done)
			act.fixed = true
			return act
		}
	}
	if key == " " && s.mixed.choice != 2 {
		if at, done, ok := s.mixedPunctSplit(raw, sym); ok {
			act := mixedSyllable(at, done)
			act.plain = true
			return act
		}
		if s.mixedSpaceNumber(raw, sym) || s.alnumThenSpace(raw, sym) {
			return mixedToneAction{kind: mixedToneSpace}
		}
		if s.mixed.choice == 0 && s.rareAlnumSpace(raw) {
			return mixedToneAction{kind: mixedToneSpaceAsTyped}
		}
	}
	if key != " " && s.mixed.choice == 0 && (s.digitToneNumber(raw, sym) || s.numberAfterLiteral(raw, key) ||
		s.rareDigitReading(raw, sym) || s.neutralInitial(raw, sym)) {
		return literal
	}
	// #119：緊接中文的完整反序音節（摺＋u2,6 → 摺疊）不拆成英文 u＋數字 2,6。
	// 句首、空白或英文後仍保留 #200 的數字寫法（hellou2,6、v1.2）；也不放寬後面的英→中切分。
	// #256：聲母晚介音一鍵的整個音節（u1,6 是 ㄧㄅㄝˊ 別、u2,6 是 跌／疊、u2.7 是 丟）在句首、空白或英文後也照位置組字，
	// 跟 u2/4 定一樣；單一個 u 接數字寫法不當成英文（2026-11-04 負責人決定比照常見注音輸入法的混打）。
	englishNumber := key != " " && s.mixed.choice == 0 && s.englishThenNumber(raw, key) && !s.swappedSyllable(raw, sym)
	if englishNumber && !s.mixedAfterChinese() {
		return literal
	}
	// 字母與數字鍵混打、順序顛倒的按鍵（#249）：真的在打注音時不會這樣打。數字開頭的是數字接注音（70億 的 70＋u4、30度 的 30＋2j4，不是 7彥、3段）；
	// 其他的照字面（i14 不是播，比照 #175 的 813）。字母開頭而且緊接中文的（我＋u2,6）照舊組成反序的音節（#119）；
	// 數字鍵聲母晚一鍵的兩鍵組成常用字的（k27 的、j14 不）不論前面是什麼都組字（lateDigitInitial）。
	// 緊接中文、數字鍵韻母早一鍵的兩鍵（檢＋8t6）切得成「8持」也組得成「查」，比機率（lateLetterInitial，#364）。
	if key != " " && s.mixed.choice == 0 && s.reversedAlnum(raw) {
		if at, done, ok := s.numberThenSyllable(raw, sym); ok && !s.lateLetterInitial(raw, sym, done) {
			act := mixedSyllable(at, done)
			act.plain = true
			return act
		}
		if _, ok := s.mixedReading(raw, sym); ok && !s.mixedAfterChinese() && !s.lateDigitInitial(raw, sym) {
			return literal
		}
	}
	if done, ok := s.mixedReading(raw, sym); ok {
		return mixedSyllable(0, done)
	}
	if englishNumber {
		return literal
	}
	// A tone can resolve an unseparated English→Chinese boundary: helloji3.
	// A complete English word keeps its space instead (#59: hell+o → ㄟ), and
	// its digit too (#119: hello4 is not hell欸, zoom3 is not zoo與).
	if s.mixed.choice == 0 && s.mixedEnglishWord(raw) {
		return literal
	}
	if key == " " && s.mixed.choice == 0 {
		if len(raw) == 1 && s.keyIsInitial(rune(raw[0])) {
			return literal
		}
		if _, ok := s.inOrderSyllable(raw); ok && s.mixedKeepable(0, sym) {
			return mixedToneAction{kind: mixedToneKeep}
		}
	}
	if at, done, ok := s.mixedBoundary(raw, key, sym); ok {
		return mixedSyllable(at, done)
	}
	// 畫面顯示成注音、空白組不成字而 mixedKeepsZhuyin 的，或 ↓ 選了注音解釋後的聲調組不成字（2 ↓ㄉ，#208）：
	// 比照一般注音模式（#109）原樣留下注音，空白當一聲吃掉（c␣c␣ 是「ㄏㄏ」）。
	// 其他照原按鍵、空白照打（npm␣ 是 npm␣，mixedKey 的 flushMixed）；結尾是聲調鍵、照字面顯示的按鍵（co6）照舊。
	if (s.mixed.choice == 2 || key == " " && s.mixedKeepsZhuyin(raw)) && s.mixedKeepable(s.mixed.choice, sym) {
		act := mixedToneAction{kind: mixedToneKeep, choice: s.mixed.choice}
		if s.mixed.choice == 2 && key == " " && len(raw) == 1 {
			act.mark = zhuyinKeyPicked // 2 ↓ㄉ␣ 跟回頭選 ㄉ 一樣是選過（#208）
		}
		return act
	}
	return literal
}

// applyMixedTone 套用 act；mixedToneLiteral 回 false，待定按鍵不動。
func (s *Session) applyMixedTone(act mixedToneAction, key string, sym rune) bool {
	raw := s.mixed.raw
	switch act.kind {
	case mixedToneSyllable:
		open := s.mixed.choice == 0 && !s.mixed.chosen && s.mixed.assistedPrefix == 0
		s.clearMixed()
		s.insertMixedRun(raw[:act.at], act.plain, act.syls, raw[act.at:]+key, open)
	case mixedToneSpace:
		s.flushMixed()
		s.insertMixedLiteral(" ", false, false)
	case mixedToneSpaceAsTyped:
		s.flushMixedAsTyped()
		s.insertMixedLiteral(" ", false, false)
	case mixedToneKeep:
		at, saved := s.cursor, s.mixed.choice
		s.mixed.choice = act.choice
		if !s.keepMixedSyllable(sym, raw+key) {
			s.mixed.choice = saved
			return false
		}
		if act.mark != 0 {
			s.markZhuyinKey(at, act.mark)
		}
	default:
		return false
	}
	return true
}

// insertMixedRun 插入同一串按鍵切成的前段（照字面；plain 時結尾的符號不單獨插入）與音節，open（沒選過）時前段記成待定按鍵（keepRunPrefix）。
func (s *Session) insertMixedRun(prefix string, plain bool, syls []zhuyin.Syllable, keys string, open bool) {
	s.releaseDigitHeld(prefix)
	start := s.cursor
	if plain {
		s.insertMixedLiteral(prefix, false, false)
	} else {
		s.insertMixedPrefix(prefix, false, false)
	}
	end := s.cursor
	s.insertMixedSyllables(syls, keys)
	if open {
		s.keepRunPrefix(start, end, prefix)
	}
}

// mixedKeepable：待定按鍵以 choice 顯示時，加上 tone 能不能原樣留成注音（keepMixedSyllable）。
func (s *Session) mixedKeepable(choice int, tone rune) bool {
	saved := s.mixed.choice
	s.mixed.choice = choice
	c, ok := s.mixedPending(s.mixedTextFor(false))
	s.mixed.choice = saved
	if ok {
		_, ok = c.Add(tone)
	}
	return ok
}

// keepMixedSyllable 把畫面顯示成注音的待定按鍵加上 tone 原樣留成注音（insertSyllableLiteral），記下原按鍵 keys：
// 在留下的注音上按 ↓，第二項是原按鍵（c␣，比照 #162 的 20␣），選了變回英數。周圍已顯示的字照 flushMixed 保留。
// 待定按鍵沒有顯示成注音時不動，回傳 false。
func (s *Session) keepMixedSyllable(tone rune, keys string) bool {
	c, ok := s.mixedPending(s.mixedText())
	if !ok {
		return false
	}
	before := c.Clone()
	done, ok := c.Add(tone)
	if !ok {
		return false
	}
	previous, at, n := slices.Clone(s.path), s.cursor, len(s.syls)
	s.clearMixed()
	s.insertSyllableLiteral(before, done)
	if s.mixedKeys == nil {
		s.mixedKeys = map[int]string{}
	}
	s.mixedKeys[at] = keys
	s.refresh()
	s.keepMixedDisplay(previous, at, len(s.syls)-n)
	return true
}

// 英→中邊界有兩種以上切法時，從最長的已知英文前段開始，把英文字尾的按鍵讓給中文音節，要讓後的音節
// 解碼機率至少是原來的這個倍數才讓（#119）。英文字尾的 s（ㄋ）門檻低：中英夾雜時英文很少加複數或第三人稱的 s，
// ㄋ 卻是常見的聲母，兩邊差不多常用時取 hello你、test你，不是 hellos以、tests以；短的音節常用得多時照舊
// （tests有、apps要，不是 test紐、app尿）。其他字母（user、server 的 r 是 ㄐ）要中文明顯常用得多才讓，
// 免得 user應 變成 use競；數字與標點鍵差距通常很大（api2呃 → api的）。
const (
	mixedPluralRatio = 0.25
	mixedMoveRatio   = 10
)

// mixedUnknownWordFloor：字典不認得的前段（ok、gmail、iphone）只在後段組成常用字時切開，
// 帳號、型號裡碰巧組得成音節的罕用字（kevin87 的 ㄙㄚ˙）照字面。量級約「嗎」「打」的一半。
// 前段不在字典裡就沒有英文的證據，音節照使用者打的長度取：兩邊差不到一半時取較長的音節（ok會，不是 okc為），
// 短的常用得多時取短的（netflix有，不是 netfli柳）。
const (
	mixedUnknownWordFloor = 1e-4
	mixedUnknownRatio     = 0.5
)

// mixedBoundary（#119）：聲調鍵前的待定按鍵整串組不成音節時，找英→中的切點。前段照 mixedLiteralPrefix
// 是已知英文、數字或標點的切法全部列出來，依 mixedPluralRatio／mixedMoveRatio 比較後段音節的解碼機率，
// 不再固定取最長的英文前段：hellosu3 → hello你（hellos 也是英文字）、api2k7 → api的。都切不開時，字典不認得的
// 英文前段（ok、gmail、iPhone）在明確的聲調鍵、後段至少兩個照順序打的注音鍵且組成常用字時也切開；
// 接空白、前段夾數字或標點（網址、識別字）、聲調前一鍵是數字（帳號、編號）都照字面，有大寫字母的與兩個字母的前段另見 mixedAfterToken（#241）。
// 整串本身是英文字（step3、zoom3）在呼叫前就排除。
func (s *Session) mixedBoundary(raw, key string, tone rune) (int, zhuyin.Syllable, bool) {
	if key == " " && (s.englishThenPunct(raw) || capsThenDigits(raw)) {
		return 0, "", false
	}
	// 併進英文的符號（mixedJoinSymbols）不在注音鍵上，後面有字母的按鍵照順序打、接聲調組成中文時從符號後面切開：
	// DNS<ji3 是 DNS<我、OK?ji3 是 OK?我。接空白照字面（a<b␣ 不是 a<日）；只有數字的後段是數字寫法（10:04、page:103），
	// 同 mixedLiteralPrefix。
	if at := strings.LastIndexAny(raw, mixedJoinSymbols) + 1; at > 0 && at < len(raw) && key != " " &&
		strings.ContainsFunc(raw[at:], unicode.IsLetter) && s.keysInSyllableOrder(raw[at:]) {
		if done, ok := s.mixedReading(raw[at:], tone); ok && s.mixedSyllableScore(done) >= mixedRareFloor {
			return at, done, true
		}
	}
	best, bestScore, bestSyl := 0, 0.0, zhuyin.Syllable("")
	for at := len(raw) - 1; at >= 1; at-- {
		// 後段的按鍵要照聲母、介音、韻母的順序（#176：hello13 的 o1 是 ㄟㄅ，不是 hell北）。真的在打注音時照順序打，
		// 把英文字尾借去組字時常顛倒；跟 #175 英文後面的反序數字留數字一樣。
		if !s.mixedLiteralPrefix(raw[:at], raw[at:], key) || !s.keysInSyllableOrder(raw[at:]) || s.rareDigitReading(raw[at:], tone) {
			continue
		}
		done, ok := s.mixedReading(raw[at:], tone)
		if !ok {
			continue
		}
		score := s.mixedSyllableScore(done)
		need := mixedMoveRatio * bestScore
		if best > 0 && raw[at:best] == "s" && s.mixedEnglishWord(raw[:at]) {
			need = mixedPluralRatio * bestScore
		}
		if best > 0 && englishThenDigits(raw[:best], at) {
			// #359：英文字（與緊接的數字）後面的數字鍵（1 ㄅ、2 ㄉ、5 ㄓ）組得成字就先算給中文（AI對、GDP比、apple比、gta5著），
			// 不跟拿掉數字鍵後剩下的按鍵（AI2為、GDP1以、gta55物）比常用程度，跟 #249 的 mixedAfterAlnum 一樣數字鍵先算給中文。
			// 以聲調鍵結尾的英數詞（ps4、usb4）從詞的後面切開，見 literalTokenPrefix。組成罕用字的（mixedRareFloor）照舊。
			need = mixedRareFloor
		}
		if best == 0 || score > 0 && score >= need {
			best, bestScore, bestSyl = at, score, done
		}
	}
	if best > 0 {
		return best, bestSyl, true
	}
	if at, done, ok := s.mixedRepair(raw, key, tone); ok {
		return at, done, true
	}
	// 打錯一鍵的注音（#203）：後段以數字鍵結尾（qji3wu0 的 ㄉㄧㄢ 天）也要切開，但切出來的後段要有字母，
	// 只用數字鍵的後段照舊交給下面「帳號、編號」的判斷。接空白的單一鍵只認聲母（ㄗ 資、ㄙ 思）：型號、版本後面的
	// 單一字母（gpt4o、ps4u、win7u）不是 ㄟ、ㄧ 一聲。
	if at, done, ok := s.mixedAfterTypo(raw, tone); ok && (!unicode.IsDigit(rune(raw[len(raw)-1])) || strings.ContainsFunc(raw[at:], unicode.IsLetter)) &&
		(key != " " || len(raw)-at >= 2 || s.keyIsInitial(rune(raw[at]))) {
		return at, done, true
	}
	if at, done, ok := s.mixedAfterKnownAlnum(raw, key, tone); ok {
		return at, done, true
	}
	if at, done, ok := s.mixedAfterAlnum(raw, key, tone); ok {
		return at, done, true
	}
	if at, done, ok := s.mixedAfterToken(raw, key, tone); ok {
		return at, done, true
	}
	if at, done, ok := s.mixedRepairSplit(raw, key, tone); ok {
		return at, done, true
	}
	// 聲調前一鍵是數字（lisa03、nina87）像帳號或編號，不切。
	if unicode.IsDigit(rune(raw[len(raw)-1])) {
		return s.mixedAfterLetter(raw, key, tone)
	}
	// 字典不認得的前段接空白，照字面。
	if key == " " {
		return 0, "", false
	}
	for at := len(raw) - 2; at >= 2; at-- {
		if strings.ContainsFunc(raw[:at], func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsLetter(r) }) ||
			!s.keysInSyllableOrder(raw[at:]) {
			continue
		}
		done, ok := s.mixedReading(raw[at:], tone)
		if !ok || tone == '˙' && done.ToneOf() != 5 { // 輕聲找不到字改讀一聲的不算（kubectl7 不是 kubec超）
			continue
		}
		if score := s.mixedSyllableScore(done); score >= mixedUnknownWordFloor && (best == 0 || score >= mixedUnknownRatio*bestScore) {
			best, bestScore, bestSyl = at, score, done
		}
	}
	if best == 0 {
		return s.mixedAfterLetter(raw, key, tone)
	}
	return best, bestSyl, true
}

// englishThenDigits（#359）：prefix 是英文字母接一串數字，at 落在那串數字裡（apple1 的 1 前面、gta55 的第二個 5 前面），
// 也就是從 at 起的數字鍵是要讓給中文的那一段（mixedLiteralPrefix 已確認前段是英文字或英文字接數字）。
func englishThenDigits(prefix string, at int) bool {
	letters := len(prefix) - len(strings.TrimLeftFunc(prefix, func(r rune) bool { return r <= unicode.MaxASCII && unicode.IsLetter(r) }))
	return letters > 0 && at >= letters && at < len(prefix) && strings.Trim(prefix[letters:], "0123456789") == ""
}

// mixedAfterTypo：打錯一鍵的注音（qji3：ㄆㄨㄛˇ 組不成音節）在聲調鍵後仍是待定的按鍵，之後的注音會一路接在後面，
// 直到下一個空白才整串照字面送出，好幾個字都變成英文字母（qji3ap6rup 而不是 qji3們今）。前段最後一個聲調鍵
// （前一鍵不是數字：帳號、編號照舊；照字面留下的反序兩鍵接聲調 p54 不算，見 reversedTone）之後的按鍵照順序打、組成的不是罕用字（mixedRareFloor）時，從那裡切開：打錯的那段照字面，
// 後面照常是中文。前段要有字母：只有數字與標點的是數字寫法。罕用字門檻不用 mixedUnknownWordFloor 的常用字門檻：
// 句首機率會隨個人用字大幅變動（整串照字面送出的句子讓個人模型學到「句首接天」，們的句首機率掉到 5e-5）。
func (s *Session) mixedAfterTypo(raw string, tone rune) (int, zhuyin.Syllable, bool) {
	at := strings.LastIndexFunc(raw, func(r rune) bool {
		sym, ok := layout.Standard.Symbol(r)
		return ok && r != ' ' && zhuyin.ClassOf(sym) == zhuyin.Tone
	}) + 1
	if at < 2 || at >= len(raw) || unicode.IsDigit(rune(raw[at-2])) && !s.reversedTone(raw[:at]) || !s.keysInSyllableOrder(raw[at:]) {
		return 0, "", false
	}
	if strings.ContainsFunc(raw[:at], func(r rune) bool { _, ok := layout.Standard.Symbol(r); return !ok }) {
		return 0, "", false // 大寫、底線等不是注音鍵的字元：識別字或英文，不是打錯的注音
	}
	if !strings.ContainsFunc(raw[:at], unicode.IsLetter) {
		return 0, "", false // 只有數字與標點的前段是數字寫法（1-4-3、2025.3.31、2.7-3.1），不是打錯的注音
	}
	done, ok := s.mixedReading(raw[at:], tone)
	if !ok || tone == '˙' && done.ToneOf() != 5 || s.mixedSyllableScore(done) < mixedRareFloor {
		return 0, "", false
	}
	return at, done, true
}

// mixedAfterAlnum（#249）：英文字母接數字的型號、代號（GTA6、m2、ios27、Q3、HDR400、h264）後面緊接著打的注音，從數字裡或數字後面切開：
// 數字後面接字母鍵，真的在打注音時只會是「前一段打完、這一段開始」（GTA6 偷、m2 成、Q3 開），型號本身很少這樣打。
// 後段是數字串的最後幾鍵（可以沒有）接後面全部的按鍵，要有字母、照聲母、介音、韻母的順序（HDR400 的 2k7、Q2 的 2k7、h264 我 的 ji3）；
// 取組得成字的最長後段，數字鍵先算給中文（PS5 賺 的 5j04 不是 PS55 萬、FSR2 補 的 1j3 不是 FSR21 五）。只有數字的後段
// （DDR5 都 的 2.、RX104 的 04）分不出是型號還是注音，不在這裡切。
// 字母後面的數字本身就組得成後段時（AI 的 2k7、YP 比 的 1u3）不是型號，交給原本的切法。
// 接聲調鍵時後段組成的不是罕用字（mixedRareFloor）；接空白時後段至少兩鍵、組成常用字（mixedUnknownWordFloor）：
// 型號結尾的單一字母（gpt4o␣、ps4u␣、S24u␣、Vm4630g␣）照字面。
func (s *Session) mixedAfterAlnum(raw, key string, tone rune) (int, zhuyin.Syllable, bool) {
	letters := len(raw) - len(strings.TrimLeftFunc(raw, func(r rune) bool { return r <= unicode.MaxASCII && unicode.IsLetter(r) }))
	end := letters + len(raw[letters:]) - len(strings.TrimLeft(raw[letters:], "0123456789"))
	if letters == 0 || end == letters || end >= len(raw) || !strings.ContainsFunc(raw[end:], func(r rune) bool { return r >= 'a' && r <= 'z' }) {
		return 0, "", false
	}
	if s.keysInSyllableOrder(raw[letters:]) {
		if _, ok := s.mixedReading(raw[letters:], tone); ok {
			return 0, "", false
		}
	}
	floor := mixedRareFloor
	if key == " " {
		floor = mixedUnknownWordFloor
	}
	var best mixedCut
	for at := letters + 1; at <= end; at++ {
		if key == " " && len(raw)-at < 2 {
			break
		}
		if s.tryMixedCut(&best, raw, at, tone, floor); best.at > 0 {
			break
		}
	}
	return best.at, best.syl, best.at > 0
}

// mixedCut 是英→中切法的候選：從最長的音節開始，短的音節常用得多時才換（mixedUnknownRatio），跟 mixedBoundary 字典不認得的前段一樣。
type mixedCut struct {
	at    int
	score float64
	syl   zhuyin.Syllable
}

// tryMixedCut：raw[at:] 照順序打、組成不低於 floor 的音節時記下這個切法。輕聲找不到字改讀一聲的不算（kubectl7 不是 kubec超）。
func (s *Session) tryMixedCut(best *mixedCut, raw string, at int, tone rune, floor float64) {
	if !s.keysInSyllableOrder(raw[at:]) {
		return
	}
	done, ok := s.mixedReading(raw[at:], tone)
	if !ok || tone == '˙' && done.ToneOf() != 5 {
		return
	}
	if score := s.mixedSyllableScore(done); score >= floor && (best.at == 0 || score >= mixedUnknownRatio*best.score) {
		*best = mixedCut{at, score, done}
	}
}

// mixedAfterToken（#241）：字典不認得的英數接注音。大寫字母不是注音鍵，所以最後一個大寫字母的後面就是英文可能的邊界，
// 比「聲調前一鍵是數字像帳號」的猜測可靠：GCP187 是 GCP吧、OKa87 是 OK嗎、GCPg4 是 GCP是、GCPwu0␣ 是 GCP天。
// 後段的按鍵要照聲母、介音、韻母的順序，組成的不是罕用字（mixedRareFloor）。
//   - 接聲調鍵：後段至少兩鍵。前段全是字母時後段可以由數字鍵開始（CoWoS 接 2u/4 是 訂），前段的大寫後面夾數字時（Q2、H20、RTX4090）
//     後段要由字母開始。全大寫的後段也可以只有一個字母鍵（OKg4 是），只有一個數字或標點鍵的是型號（MA87、AE86、GPT-4）。
//   - 接空白：只有全大寫、後段緊接在大寫後面、至少兩鍵，只有數字的（MA20␣、RX100␣、ABC1,␣）照字面。大小寫混合的不切（PayPal␣ 不是 PayP貓）。
//   - 全小寫或只有字首大寫的英文沒有這個證據，帳號、人名（nina87、Lisa84、kevin87）照字面。例外是前段只有兩個字母（ok嗎、Ok吧）：
//     後段以數字鍵結尾也切；字母鍵結尾的本來就由 mixedBoundary 切。
func (s *Session) mixedAfterToken(raw, key string, tone rune) (int, zhuyin.Syllable, bool) {
	isUpper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	isLetter := func(r rune) bool { return r <= unicode.MaxASCII && unicode.IsLetter(r) }
	isAlnum := func(r rune) bool { return isLetter(r) || isDigit(r) }
	all := func(t string, f func(rune) bool) bool {
		return !strings.ContainsFunc(t, func(r rune) bool { return !f(r) })
	}
	var best mixedCut
	space := key == " "
	upper := strings.LastIndexFunc(raw, isUpper) + 1
	switch {
	case len(raw) < 2:
	case upper == 0 || upper == 1 && !isDigit(rune(raw[1])):
		if !space && len(raw) >= 4 && asciiLetters(raw[:2]) && !isUpper(rune(raw[1])) && isDigit(rune(raw[len(raw)-1])) {
			s.tryMixedCut(&best, raw, 2, tone, mixedUnknownWordFloor)
		}
	case !all(raw[:upper], isAlnum):
	case space:
		rest := raw[upper:]
		if upper >= 2 && all(raw[:upper], isUpper) && len(rest) >= 2 && (strings.ContainsFunc(rest, isLetter) || s.digitsReadAsChinese(rest, tone)) {
			s.tryMixedCut(&best, raw, upper, tone, mixedRareFloor)
		}
	default:
		for at := len(raw) - 2; at >= max(upper, 2); at-- {
			if asciiLetters(raw[:at]) {
				s.tryMixedCut(&best, raw, at, tone, mixedRareFloor)
			}
		}
		if best.at > 0 {
			break
		}
		end := upper
		for end < len(raw) && isDigit(rune(raw[end])) {
			end++
		}
		for at := len(raw) - 2; at >= end; at-- {
			if isLetter(rune(raw[at])) && all(raw[end:at], isLetter) {
				s.tryMixedCut(&best, raw, at, tone, mixedRareFloor)
			}
		}
		if best.at == 0 && len(raw)-upper == 1 && upper >= 2 && all(raw[:upper], isUpper) && isLetter(rune(raw[upper])) {
			s.tryMixedCut(&best, raw, upper, tone, mixedRareFloor)
		}
	}
	return best.at, best.syl, best.at > 0
}

// mixedAfterLetter（#241）：單一個大寫字母接注音（V了、G盤、A爛、Q了），在其他切法都沒有時才看：後段是其餘全部的按鍵，
// 至少兩鍵、由字母開始（F104、T184、A87 是型號），只接聲調鍵。Nv也 是 Nv＋也，不是 N＋寫。
func (s *Session) mixedAfterLetter(raw, key string, tone rune) (int, zhuyin.Syllable, bool) {
	var best mixedCut
	if key != " " && len(raw) >= 3 && raw[0] >= 'A' && raw[0] <= 'Z' && raw[1] >= 'a' && raw[1] <= 'z' {
		s.tryMixedCut(&best, raw, 1, tone, mixedRareFloor)
	}
	return best.at, best.syl, best.at > 0
}

// literalToken（#249）：t 是 core/english/alnum.tsv 照字面的英數詞（ps4、x86、win10、DDR5），或個人英文已經認得（選回原按鍵幾次學到的 mp3）：
// 不論前面是什麼都照字面，接著打的注音也從詞的後面切開，↓ 仍有中文。個人英文要大小寫也相同：
// 大寫不是注音鍵，學到 A87 不代表打注音的 a87（嗎）也要照字面。
func (s *Session) literalToken(t string) bool {
	return english.Alnum(t) == english.AlnumLiteral || s.personalEnglishAllowed() && s.model.EnglishKnownAs(t)
}

// mixedAfterKnownAlnum（#249）：前段是 alnum.tsv 的英數詞（DDR5、Q3、win10），後面緊接著只有數字鍵、整串不是英數詞（DDR52 不是型號）時，
// 從詞的後面切開：DDR5＋2.␣ 是 DDR5都、Q3＋54 是 Q3至。後段照聲母、介音、韻母的順序打、組成常用字（mixedUnknownWordFloor），
// 接空白時後段至少兩鍵（F1＋2␣ 的 F12 是按鍵名稱）。後段有字母的由 mixedAfterAlnum 切。只看最長的英數詞前段，
// 不看個人學到的英文：帳號、生日（lisa03）後面的數字常是同一串（lisa0304）。#241 的 RX104、BR186 前段沒有數字，照舊。
// 切出的字後面再接數字（DDR5＋56＋00 的 5600）時，比照 #241 改回原按鍵（tokenDigitWord）。
func (s *Session) mixedAfterKnownAlnum(raw, key string, tone rune) (int, zhuyin.Syllable, bool) {
	whole := raw
	if key != " " {
		whole += key
	}
	if english.Alnum(raw) != english.AlnumUnknown || english.Alnum(whole) != english.AlnumUnknown {
		return 0, "", false
	}
	for at := len(raw) - 1; at >= 2; at-- {
		if english.Alnum(raw[:at]) == english.AlnumUnknown {
			continue
		}
		rest := raw[at:]
		if strings.ContainsFunc(rest, unicode.IsLetter) || key == " " && len(rest) < 2 || !s.keysInSyllableOrder(rest) {
			return 0, "", false
		}
		// 詞的最後一個數字鍵連後段也組得成常用字時（B5＋04 的 504 是站、Q1＋8 的 18 是吧），分不出是哪一種，不切。
		if s.keysInSyllableOrder(raw[at-1:]) {
			if done, ok := s.mixedReading(raw[at-1:], tone); ok && s.mixedSyllableScore(done) >= mixedUnknownWordFloor {
				return 0, "", false
			}
		}
		done, ok := s.mixedReading(rest, tone)
		if !ok || s.mixedSyllableScore(done) < mixedUnknownWordFloor {
			return 0, "", false
		}
		return at, done, true
	}
	return 0, "", false
}

// knownAlnumBefore：游標前面 at 之前緊接著照字面送出的英數是 alnum.tsv 的英數詞（DDR5、Q3），mixedAfterKnownAlnum 從它後面切開過。
func (s *Session) knownAlnumBefore(at int) bool {
	var token []byte
	for pos := at - 1; pos >= 0 && s.literals[pos] && len(s.syls[pos]) == 1; pos-- {
		c := s.syls[pos][0]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			break
		}
		token = append([]byte{c}, token...)
	}
	return english.Alnum(string(token)) != english.AlnumUnknown
}

// rareAlnumSpace（#249）：字母與數字混打的待定按鍵接空白組成的一聲只有罕用字時照字面（2k␣ 是 2k，不是 ㄉㄜ 的嘚；32k␣ 是 32k），
// 比照 #200 的 rareDigitReading。打到一半的畫面（ㄉㄜ）不變，接聲調鍵（2k7 的）也照舊；跟前面的中文成詞時照舊出字。
func (s *Session) rareAlnumSpace(raw string) bool {
	if !strings.ContainsFunc(raw, unicode.IsLetter) || !strings.ContainsFunc(raw, unicode.IsDigit) {
		return false
	}
	done, ok := s.mixedReading(raw, zhuyin.Tone1)
	if !ok || len(s.model.Source().Exact([]zhuyin.Syllable{done})) == 0 { // 只能當詞頭、沒有單字的音節不算
		return false
	}
	return s.mixedSyllableScore(done) < mixedRareFloor && !s.readingContinues(done) && s.mixedSystemSyllableScore(done) < mixedRareFloor
}

// flushMixedAsTyped：待定按鍵照原按鍵送出，不論畫面顯示成什麼（2k 打到一半顯示 ㄉㄜ）。
func (s *Session) flushMixedAsTyped() {
	raw, previous, at, before := s.mixed.raw, slices.Clone(s.path), s.cursor, len(s.syls)
	s.clearMixed()
	s.insertMixedLiteral(raw, false, false)
	s.refresh()
	s.keepMixedDisplay(previous, at, len(s.syls)-before)
}

// digitThenLetters（#249）：緊接在字面數字（3 4 6 7 是聲調鍵，先照字面送出）後面的待定字母，只有一鍵（4k、6j）或
// 任何聲調都組不成音節（3nm、3x、3c），跟不是聲調鍵的 5g、5pm 一樣照字面。接著打完音節（3個、3天）照常出字。
func (s *Session) digitThenLetters(raw string) bool {
	return s.literalDigitBefore() && strings.ContainsFunc(raw, unicode.IsLetter) && (len(raw) == 1 || !s.mixedReachable(raw))
}

// reversedAlnum（#249）：字母與數字鍵混打、組得成音節但按鍵順序顛倒（u2 的 ㄧㄉ、o1 的 ㄟㄅ、8x 的 ㄚㄌ、i1 的 ㄛㄅ、70 億的 0u）。
// 真的在打注音時照順序打（2u、1o、x8、1i），比照 #175 只有數字的 813、017。快打時介音晚韻母一鍵（swappedVowels）不算。
func (s *Session) reversedAlnum(raw string) bool {
	if !strings.ContainsFunc(raw, unicode.IsLetter) || !strings.ContainsFunc(raw, unicode.IsDigit) || s.keysInSyllableOrder(raw) || s.swappedVowels(raw) {
		return false
	}
	_, ok := s.mixedComposer(raw)
	return ok
}

// swappedVowels（#256）：快打時一個音節的按鍵只有相鄰兩鍵順序顛倒，照位置組字：
//   - 介音晚韻母一鍵：聲母、韻母、介音（2/u 是 ㄉㄥㄧ、r0u 是 ㄐㄢㄧ、2ij 是 ㄉㄛㄨ、50j 是 ㄓㄢㄨ），沒有聲母時韻母、介音（9j 是 ㄞㄨ、0j 是 ㄢㄨ）；
//   - 聲母晚介音一鍵：介音、聲母、韻母（u2/ 是 ㄧㄉㄥ、ur0 是 ㄧㄐㄢ）。
//
// 介音鍵（u j m）和多數韻母鍵都在右手，鍵程短的鍵盤快打時常常顛倒；一般注音模式本來就照位置組字（ㄉㄧㄥ，同新酷音、小麥注音），
// 混打也照位置組，不當成英數寫法照字面留下或切成「2/一」，跟常見注音輸入法的混打模式一樣。
// 只有兩鍵、聲母在後的（u2、o1、8x、i1）不算：英數寫法常見這種兩鍵（#249），照舊照字面。沒有聲母的兩鍵緊接在字面數字後面時
// （40 餘年的 4＋0m、30 預期的 3＋0m、70 億的 7＋0u）是數字的一部分，照 #249 是數字接注音，不改成 4元、3院、7燕；
// 聲母、韻母都是數字鍵的三鍵也一樣（720 億的 7＋20u 不是 7電）。
// 介音是 ㄧ、前面的聲母與韻母都是數字鍵的（20u 電、10u 變、0u 演、8u 亞）也照位置組字，跟常見注音輸入法的混打一樣；
// 要「20億」「10以上」時打完數字按 ↓ 選原按鍵再打（PTT 2023 一萬個「數字＋中文」片段照順序打，有 19 個因此由對變錯）。
func (s *Session) swappedVowels(raw string) bool {
	var cls []zhuyin.Class
	for _, k := range raw {
		sym, ok := layout.Standard.Symbol(k)
		if !ok {
			return false
		}
		cls = append(cls, zhuyin.ClassOf(sym))
	}
	const i, m, f = zhuyin.Initial, zhuyin.Medial, zhuyin.Final
	switch {
	case slices.Equal(cls, []zhuyin.Class{m, i, f}):
		return true
	case slices.Equal(cls, []zhuyin.Class{i, f, m}), slices.Equal(cls, []zhuyin.Class{f, m}):
		return !s.literalDigitBefore() || !unicode.IsDigit(rune(raw[0]))
	}
	return false
}

// swappedSyllable：raw 是快打時相鄰兩鍵顛倒的一個音節（swappedVowels），加上 tone 組得成字。
func (s *Session) swappedSyllable(raw string, tone rune) bool {
	if !s.swappedVowels(raw) {
		return false
	}
	_, ok := s.mixedReading(raw, tone)
	return ok
}

// lateDigitInitial（#119）：兩鍵的音節，數字鍵上的聲母（ㄅ 1、ㄉ 2、ㄓ 5）晚韻母或介音一鍵（k2 是 ㄜㄉ），接明確的聲調鍵組成常用字
// （單一音節解碼機率至少 mixedUnknownWordFloor）：k27 的、k54 這、j14 不、l24 到、o14 被、p13 本，句首、空白、標點或英文後也照位置組字，
// 跟緊接中文時一樣。快打時右手的韻母鍵常比左手上排的數字鍵先到；一般注音模式與常見注音輸入法的混打都照位置組字，只用字母打的
// 反序（kg4 社）與只用數字標點鍵打的（;24 當）在混打本來就是。組成罕用字的照舊照字面（i14 不是播、i13 不是跛，iPhone 的簡寫）；
// i16 的 ㄅㄛˊ 連「博士」等詞首算達到門檻，跟 mp3 允一樣先出博，↓ 有原按鍵。
// 接空白（u2␣）、沒有聲調（u2 Enter）、數字開頭（8x4、0x4，乘號與十六進位）的照舊是 #249 的英數寫法。
func (s *Session) lateDigitInitial(raw string, tone rune) bool {
	if len(raw) != 2 || !unicode.IsLetter(rune(raw[0])) || !unicode.IsDigit(rune(raw[1])) || !s.keyIsInitial(rune(raw[1])) {
		return false
	}
	done, ok := s.mixedReading(raw, tone)
	// 系統機率是下限（同 #55 的 rareDigitReading）：學了其他字讓個人機率變低，不該讓 k27 又變回照字面。
	return ok && (s.mixedSyllableScore(done) >= mixedUnknownWordFloor || s.mixedSystemSyllableScore(done) >= mixedUnknownWordFloor)
}

// mixedLateLetterRatio（#364）：lateLetterInitial 的取捨。「數字＋字」的機率不到照位置組字的這個倍數就組字。
// 0.2.13 資料包：我＋8t6 是 1.8（查）、檢＋8t6 是 0.002、我＋9y4 是 0.12（在）；第＋9h4 是 92（9次）、的＋9h4 是 17、我＋8g4 是 1,300（8是）、
// 上午＋8g6 是 125（8時）。語料裡真的在打數字的 1,253 處，門檻 1、3、10 各有 60、69、79 處變成字（門檻 3 的 63 處是「9字頭」，跟「在」分不開），
// 韻母先打的 2,768 個字各救回 86%、93%、96%；3 以後多救的大多是拿「9次」換的。
const mixedLateLetterRatio = 3

// lateLetterInitial（#364）：緊接中文的兩鍵，數字鍵上的韻母（8 ㄚ、9 ㄞ、0 ㄢ）比字母鍵上的聲母早一鍵（8t 是 ㄚㄔ），接明確的聲調鍵。
// 快打時右手上排的韻母鍵常比左手的聲母鍵先到，跟 lateDigitInitial 是同一件事的另一個方向。緊接中文的反序兩鍵本來就照位置組字
// （#119：我＋8x4 是我辣、我＋0b6 是我然），但聲母自己就成音節的（ㄔ ㄕ ㄖ ㄗ ㄘ ㄙ：t g b y h n）會先被 numberThenSyllable 切成
// 「數字＋字」：檢＋8t6 是「檢8持」不是檢查，我＋9y4 是「我9字」不是我在。這兩種讀法都說得通（第＋9h4 的「第9次」、上午＋8g6 的
// 「上午8時」是真的數字），所以比機率：照位置組的字接在前面那段中文後面的機率，對 alone（聲母自己的音節）接在數字後面的機率。
// 後者不到前者的 mixedLateLetterRatio 倍就照位置組字，↓ 第二個是原按鍵（#274）。
// 照舊的：句首、空白、英文、標點後面（數字開頭的多半真的是數字，8持、9次）；緊接字面數字的（30次 的 0h4）；輕聲找不到字改讀一聲的；
// 接空白的一聲（緊接中文本來就照位置組字：我＋8t␣ 是我差）；聲母自己不成音節的（本來就不走這裡）。
func (s *Session) lateLetterInitial(raw string, tone rune, alone zhuyin.Syllable) bool {
	if len(raw) != 2 || !unicode.IsDigit(rune(raw[0])) || !unicode.IsLetter(rune(raw[1])) || !s.keyIsInitial(rune(raw[1])) || !s.mixedAfterChinese() {
		return false
	}
	done, ok := s.mixedReading(raw, tone)
	if !ok || tone == '˙' && done.ToneOf() != 5 {
		return false
	}
	return s.mixedNumberScore(alone) < mixedLateLetterRatio*s.mixedFollowScore(done)
}

// mixedFollowScore：音節 syl 接在游標前面那段中文（至多 decode.MaxWordLen 個音節）後面的解碼機率，是連同 syl 的最佳路徑機率
// 除以原來那段的（檢＋ㄔㄚˊ 是「檢查」對「檢」）。游標前面沒有中文音節時就是句首的單音節機率（mixedSyllableScore）。
func (s *Session) mixedFollowScore(syl zhuyin.Syllable) float64 {
	begin := s.cursor
	for begin > 0 && !s.literals[begin-1] && s.cursor-begin < decode.MaxWordLen {
		begin--
	}
	best := func(syls []zhuyin.Syllable) float64 {
		if len(syls) == 0 {
			return 0
		}
		dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
		_, score := dec.Best(input.Exact{}.Expand(syls), nil, true)
		return score
	}
	run := s.syls[begin:s.cursor:s.cursor]
	return math.Exp(best(append(run, syl)) - best(run))
}

// mixedNumberScore：單一音節緊接在阿拉伯數字後面的解碼機率，數字的語境同 numberScorer（以常見中文數詞當前詞的平均）：
// 量詞與單位（次、時、日）比句首高，其他字（持、字）比句首低。
func (s *Session) mixedNumberScore(syl zhuyin.Syllable) float64 {
	dec := &decode.Decoder{Lex: s.model.Source(), Score: &numberScorer{Model: s.model}}
	_, score := dec.Best(input.Exact{}.Expand([]zhuyin.Syllable{syl}), nil, true)
	return math.Exp(score)
}

// reversedTone（#119）：t 只有字母與數字鍵順序顛倒的兩鍵接一個聲調鍵（p54、j23、i14），是照 #249 留下的英數寫法，不是帳號、編號：
// 後面接著打的注音照 mixedAfterTypo 切開來組字（p54cl3 是 p54好，不是整串 p54cl3），不再一路接在後面。
func (s *Session) reversedTone(t string) bool {
	return len(t) == 3 && s.reversedAlnum(t[:2])
}

// alnumThenSpace（#249）：英數寫法接空白照字面，不組成一聲。緊接在字面數字後面的一個字母，組成的不是常用字時（4k␣、3m␣ 不是 4阿、3淤；
// 4一、3吃、6烏照舊）；順序顛倒的（u2␣、o1␣ 不是低、杯），緊接中文的照常是中文（#119：我＋u2␣ 是我低）。字面數字後面兩鍵以上的（3天）照常。
func (s *Session) alnumThenSpace(raw string, tone rune) bool {
	if s.literalDigitBefore() && len(raw) == 1 && unicode.IsLetter(rune(raw[0])) {
		done, ok := s.mixedReading(raw, tone)
		return ok && s.mixedSyllableScore(done) < mixedUnknownWordFloor
	}
	return s.reversedAlnum(raw) && !s.mixedAfterChinese()
}

// neutralInitial（#249）：單一個聲母鍵接輕聲（n7 ㄙ˙、g7 ㄕ˙）只會是詞的後段（意思、鑰匙），不跟前面的中文成詞時是型號，照字面，
// 比照 #175 的 57；語料裡這些讀音單獨成字 0 次。門檻把 y7 的 ㄗ˙ 留給中文：「子」接在詞庫沒有的字後面也常見。語氣詞的 i7 喔不是聲母，不受影響。
const mixedNeutralFloor = 5e-6

func (s *Session) neutralInitial(raw string, tone rune) bool {
	if len(raw) != 1 || !s.keyIsInitial(rune(raw[0])) || tone != '˙' {
		return false
	}
	c, ok := s.mixedComposer(raw)
	if !ok {
		return false
	}
	done, ok := c.Add(tone)
	return ok && !s.readingContinues(done) && s.mixedSyllableScore(done) < mixedNeutralFloor
}

// numberThenSyllable（#249）：數字或數字寫法開頭的按鍵切成數字＋音節（70億、3.5億 的 .5＋u4）。後段由數字鍵最後幾鍵開始都可以
// （30度 的 2j，比 3 0 2＋j 的「物」常用），比照字典不認得的前段（mixedCut）：差不到一半時取較長的音節。
func (s *Session) numberThenSyllable(raw string, tone rune) (int, zhuyin.Syllable, bool) {
	number := len(raw) - len(strings.TrimLeft(raw, "0123456789.,:/-"))
	var best mixedCut
	for at := number; at >= 1; at-- {
		s.tryMixedCut(&best, raw, at, tone, mixedRareFloor)
	}
	return best.at, best.syl, best.at > 0
}

// capsThenDigits（#249）：單一個大寫字母接兩個以上數字（A20、A50、A10）是型號，接空白照字面；字典認得 A、I 才會切開，
// 其他字母本來就照字面（#241 的 MA20、F104）。一個數字鍵的（A8 阿、A5 之）中文跟型號差不多多，照舊；字典認得的大寫字（APP般、TOUR巴士）照舊。
func capsThenDigits(raw string) bool {
	return len(raw) >= 3 && raw[0] >= 'A' && raw[0] <= 'Z' && strings.Trim(raw[1:], "0123456789") == ""
}

// keyIsInitial：這個鍵在目前的鍵盤排列是聲母。
func (s *Session) keyIsInitial(r rune) bool {
	sym, ok := layout.Standard.Symbol(r)
	return ok && zhuyin.ClassOf(sym) == zhuyin.Initial
}

// englishThenPunct（#188）：英文字後面緊接著只有標點鍵（hello. 、vs. 、hello, 、hello; ），比照 #187「緊接在半形英數後面的
// . , 是標點」，接空白時整串照字面，不把標點鍵切給中文（hello歐、vs歐），也不改把英文字尾借去組字（max. 不是 ma摟）。
// 有數字（app2. 都、hello5. 周）或字母（helloej/ 公）的後段照舊由 mixedBoundary 判斷；明確的聲調鍵（hello.3）不在此限。
func (s *Session) englishThenPunct(raw string) bool {
	word := strings.TrimRightFunc(raw, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return word != raw && word != "" && s.mixedEnglishWord(word)
}

// englishThenNumber（#200）：英文字後面緊接著「數字＋. : ,＋數字」的數字寫法（hello2.4、hello5.6、gpt2.5），整串照字面，
// 跟 englishThenPunct 一樣不把英文後面的按鍵切給中文（hello豆、hello軸）；常見的是版本、型號與財報數字（eps2.5、CPI1.2）。
// 英文字不必在字典裡。/ 不比照：英文後面緊接著打的「等」「整」「正」（Google等、AI整、IP正）都是 數字鍵＋/＋聲調鍵，
// PTT 語料 226 次，比照的話有 73 次變成數字，英文緊接的分數卻一次也沒有。英文後面先打空白（hello 2.4 → hello 豆，
// 跟單獨打的 2.4 一樣）、只有數字加標點再接空白（hello5. → hello周，#188）照舊。
func (s *Session) englishThenNumber(raw, key string) bool {
	word := strings.TrimRightFunc(raw, func(r rune) bool { return !unicode.IsLetter(r) })
	tail := raw[len(word):] + key
	return word != "" && tail != key && strings.ContainsAny(tail, ".,:") && !strings.ContainsAny(tail, "/") && numberLike(tail) &&
		!strings.ContainsFunc(word, func(r rune) bool { return r > unicode.MaxASCII })
}

// mixedRareFloor（#200）：只用數字鍵與標點鍵拼出的讀音，單音節機率（mixedSyllableScore）低於這個值就照字面。
// 0.2.4 資料包裡，低於的是 1/3 繃、1/6 甭、5.3 肘、2.6 艔、86 嗄、06 玵、197 唄、287 瘩、.4 嘔、,4 誒、.6 吽、;3 軮
// （PTT 語料合計 4 次）；最接近的常用一邊是 583 眨（2.2e-6）、03 俺（2.6e-6）、5.4 咒／宙（5.7e-6），2.4 豆、5.6 軸、
// 1/4 蹦都在 1e-5 左右或更高（門檻的 6 倍以上）。
const mixedRareFloor = 1.5e-6

// rareDigitReading（#200）：沒有字母的待定按鍵加上明確的聲調鍵（3 4 6 7）組成的讀音，首選字是罕用字時照字面
// （1/3 不是「繃」、86 不是「嗄」），比照常見注音輸入法混打「組不出常用字就照字面」，跟 #175 的 57、#176 的 2.7 一樣
// ↓ 仍有帶聲調的注音。跟前面的中文成詞（手＋5.3 是手肘）時照舊出字；個人用過的字機率會變高，也照舊出字。
func (s *Session) rareDigitReading(raw string, tone rune) bool {
	if tone == zhuyin.Tone1 || raw == "" || strings.ContainsFunc(raw, unicode.IsLetter) {
		return false
	}
	done, ok := s.mixedReading(raw, tone)
	if !ok || s.mixedSyllableScore(done) >= mixedRareFloor || s.readingContinues(done) {
		return false
	}
	// 系統機率是下限：學了其他字讓個人機率變低，不該把原本打得出來的字（593 的窄）變成數字。
	return s.mixedSystemSyllableScore(done) < mixedRareFloor
}

// mixedSystemSyllableScore：同 mixedSyllableScore，但只用系統字典的機率，不含個人學習。只給罕用判斷當下限，排序仍含個人用字。
func (s *Session) mixedSystemSyllableScore(syl zhuyin.Syllable) float64 {
	dec := &decode.Decoder{Lex: s.model.Source(), Score: mixedSystemScorer{s.model}}
	_, score := dec.Best(input.Exact{}.Expand([]zhuyin.Syllable{syl}), nil, true)
	return math.Exp(score)
}

type mixedSystemScorer struct{ model *personal.Model }

func (m mixedSystemScorer) Prob(left, word string) float64 { return m.model.SystemProb(left, word) }

func (m mixedSystemScorer) Prior(word string) float64 { return m.model.Prior(word) }

// mixedSyllableScore：單一音節在句首的解碼機率（含個人用字）。只在多字詞裡常見的音節以詞首計（應 → 應該）。
func (s *Session) mixedSyllableScore(syl zhuyin.Syllable) float64 {
	dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
	_, score := dec.Best(input.Exact{}.Expand([]zhuyin.Syllable{syl}), nil, true)
	return math.Exp(score)
}

// keysInSyllableOrder：按鍵依聲母、介音、韻母的順序打（su 是 ㄋㄧ）。真的在打注音時是照順序打的；
// 英文字尾的字母被借去組音節時通常順序顛倒（facebook＋g 的 kg 是 ㄜㄕ），不在字典裡的前段不這樣切。
func (s *Session) keysInSyllableOrder(keys string) bool {
	last := zhuyin.None
	for _, k := range keys {
		sym, _ := layout.Standard.Symbol(k)
		c := zhuyin.ClassOf(sym)
		if c <= last {
			return false
		}
		last = c
	}
	return true
}

// positionalKeysIn（#274）：[pos, pos+length) 有字是中英混打照位置組出來的：去掉結尾的聲調鍵或空白後，
// 按鍵不照聲母、介音、韻母的順序（#119 的 k27、i16，#256 的 2/u4、u2/4、9j4）。照順序打的（ji3、ru04）不算。
func (s *Session) positionalKeysIn(pos, length int) bool {
	for at := pos; at < pos+length; at++ {
		if keys := s.mixedKeys[at]; keys != "" && !s.typedInOrder(keys) {
			return true
		}
	}
	return false
}

// typedInOrder：去掉結尾的聲調鍵或空白後，按鍵照聲母、介音、韻母的順序打（ji3、ru04、ap）。
func (s *Session) typedInOrder(keys string) bool {
	if settles(keys) {
		keys = keys[:len(keys)-1]
	}
	return keys == "" || s.keysInSyllableOrder(keys)
}

// settles：按鍵以聲調鍵（含一聲的空白）結尾。
func settles(keys string) bool {
	if keys == "" {
		return false
	}
	sym, ok := layout.Standard.Symbol(rune(keys[len(keys)-1]))
	return ok && zhuyin.ClassOf(sym) == zhuyin.Tone
}

// digitAfterAlnumKeys（#249）：at 是數字鍵開頭打出的字，緊接在照字面的數字後面（h264 的 2k7、Q2 的 2k7，mixedAfterAlnum 從數字裡切開）：
// 前面的數字可能還是型號的一部分，比照 #241 的 RX104 辦，↓ 的原按鍵排第二個。
func (s *Session) digitAfterAlnumKeys(at int) bool {
	keys := s.mixedKeys[at]
	if keys == "" || keys[0] < '0' || keys[0] > '9' || at == 0 || !s.literals[at-1] {
		return false
	}
	prev := s.syls[at-1]
	return len(prev) == 1 && prev[0] >= '0' && prev[0] <= '9'
}

// mixedLiteralPrefix 判斷聲調前的按鍵能否在 at 切開：前段留原樣、後段組成中文。前段可以是英文單字，
// 也可以是數字或標點（2024ru04 → 2024建，,ji3 → ,我；標準排列的 , . / ; - 與 1 2 5 8 9 0 都是注音鍵），
// 或英文單字接數字／標點（iphone15ru04）。前段以數字或標點結尾時，後段必須有字母，
// 否則 154、19 8 這類數字會被拆成「1這」「19啊」；也必須是明確的聲調鍵（3 4 6 7），一聲的空白不拆，
// 否則 5pm、5g、1080p 會變成「5暈」「5詩」「1080恩」（#78 後續）。
func (s *Session) mixedLiteralPrefix(prefix, rest, key string) bool {
	word := strings.TrimRightFunc(prefix, func(r rune) bool { return !unicode.IsLetter(r) })
	if mixedCapsThenLower(word) {
		return false
	}
	if word == prefix {
		return s.mixedEnglishWord(prefix)
	}
	if key == " " || !strings.ContainsFunc(rest, unicode.IsLetter) {
		return false
	}
	return word == "" && !strings.ContainsFunc(prefix, unicode.IsLetter) || s.mixedEnglishWord(word) || s.literalTokenPrefix(prefix)
}

// literalTokenPrefix：前段是照字面的英數詞，後段從它後面切開（ps42k7 是 ps4的）。alnum.tsv 的詞要以聲調鍵結尾（ps4、x86、usb4）：
// 以 1 2 5 8 9 0 結尾的（PS2、SATA2、Q2、m2、gta5）那一鍵可能是後段中文的開頭（PS電容、SATA的、Q的、gta主角），
// 交給 mixedAfterAlnum 數字鍵先算給中文（#249）。個人英文學到的照舊。
func (s *Session) literalTokenPrefix(prefix string) bool {
	if s.personalEnglishAllowed() && s.model.EnglishKnownAs(prefix) {
		return true
	}
	return english.Alnum(prefix) == english.AlnumLiteral && strings.ContainsAny(prefix[len(prefix)-1:], "3467")
}

// mixedCapsThenLower（#241）：兩個以上大寫接一個小寫（AIr）不是英文字：字典不分大小寫，AI 後面打的 ru/4 不能切成 air＋應。
// 大寫縮寫加複數的 s（JOLTs、IDs）、兩個以上小寫（LLama）不算。
func mixedCapsThenLower(word string) bool {
	n := len(word) - 1
	if n < 2 || word[n] < 'a' || word[n] > 'z' || word[n] == 's' {
		return false
	}
	return !strings.ContainsFunc(word[:n], func(r rune) bool { return r < 'A' || r > 'Z' })
}

// mixedPunctSplit（#116）：標點後面緊接著讀成中文的數字按鍵（我,2. → 我,都；,2; → ,當）接空白時，標點照字面、
// 後段組成中文；回傳切點與後段的音節。標點也是注音鍵（, 是 ㄝ），整串組不成音節，不切開就會整串照字面留下。
func (s *Session) mixedPunctSplit(raw string, tone rune) (int, zhuyin.Syllable, bool) {
	for at := 1; at < len(raw); at++ {
		prefix, rest := raw[:at], raw[at:]
		if strings.ContainsFunc(prefix, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			break
		}
		if strings.ContainsFunc(rest, unicode.IsLetter) || !strings.ContainsFunc(rest, unicode.IsDigit) ||
			numberLike(rest) && !strings.HasSuffix(rest, ".") {
			continue
		}
		if done, ok := s.mixedReading(rest, tone); ok {
			return at, done, true
		}
	}
	return 0, "", false
}

// mixedSpaceNumber：數字夾著標點鍵的待定按鍵（只有數字鍵的照畫面，見 digitsSpace）接空白時是數字。前一個字是中文才當一聲；在開頭，
// 或接在空白、英文、數字後面是數字（「iPhone 15」「2026 」），與畫面照字面顯示一致（#78 後續）。
// 要中文可按 ↓ 選注音解釋。只用數字鍵就拼得成一聲字的按鍵（20 單、18 八、5 之）不論位置都出中文（digitWord，#162），
// 句首或空白、全形標點後單獨的 . ㄡ、, ㄝ 也是（punctKeyWord，#187：. 歐），要數字或標點按 ↓ 選原按鍵。
// 不是數字寫法、一聲又組得成字的數字按鍵也照一般一聲組成中文（digitsReadAsChinese）：句首單打「當」「都」「周」。
// 單一個數字鍵出的字（5 之）是中文，後面的數字照接在中文後面處理，不再把那個字改回原按鍵（#162：要數字一律按 ↓ 選原按鍵）。
func (s *Session) mixedSpaceNumber(raw string, tone rune) bool {
	return !strings.ContainsFunc(raw, unicode.IsLetter) && !s.mixedAfterChinese() &&
		!s.digitsReadAsChinese(raw, tone) && !s.digitWord(raw, tone)
}

// digitWord（#162）：只用數字鍵、照聲母韻母的順序打完，一聲自己就是字的按鍵（標準排列的 20 ㄉㄢ 單、18 ㄅㄚ 八、
// 10 ㄅㄢ 班、5 ㄓ 之、8 ㄚ 啊）接空白，不論在句首或接在中文、空白、英文、數字後面，都照一般一聲出字，字由解碼依
// 前後文決定；要數字按 ↓ 選原按鍵。看的是字典裡有沒有這個單音節的字，
// 不是固定的鍵表：1 ㄅ、2 ㄉ 自己組不成字，照舊是數字；拼不成音節的（2026、100、12、15）也是數字。
// 按鍵順序顛倒（05、81，日期與編號常見）不算；前面緊接著字面數字或數字標點時（318 的 18：3 是聲調鍵先照字面送出，
// 3.18 的 .18）是更長的數字的一部分，照舊。標點鍵只有 punctKeyWord 的 . ㄡ、, ㄝ 比照辦理。
func (s *Session) digitWord(raw string, tone rune) bool {
	if tone != zhuyin.Tone1 || raw == "" || strings.Trim(raw, "0123456789") != "" && !s.punctKeyWord(raw) ||
		!s.keysInSyllableOrder(raw) || s.literalNumberBefore() != "" {
		return false
	}
	done, ok := s.mixedReading(raw, tone)
	return ok && done.ToneOf() == 1 && len(s.model.Source().Exact([]zhuyin.Syllable{done})) > 0
}

// punctKeyWord（#187）：標準排列單獨一個 . ㄡ 或 , ㄝ，在句首或接在空白、中文、全形標點後面時，跟 digitWord 的數字鍵
// 一樣接空白出一聲的字（. 歐，. 5. tk 是歐洲車），要標點按 ↓ 選原按鍵。緊接在字面的英文字、
// 數字或半形標點後面（Tab 補完的 hello 後打的句點、3. 1, 的編號）照舊是標點。其他標點鍵不比照：; ㄤ（骯）、/ ㄥ（鞥）是罕用字，
// 「A / B」「a ; b」與程式碼常見；- ㄦ 是條列（「- 我」）。字典裡沒有這個一聲字時（, 在內附字典沒有 ㄝ）照舊是標點。
func (s *Session) punctKeyWord(raw string) bool {
	if raw != "." && raw != "," {
		return false
	}
	if s.cursor == 0 || !s.literals[s.cursor-1] || s.syls[s.cursor-1] == "" {
		return true
	}
	last, _ := utf8.DecodeLastRuneInString(string(s.syls[s.cursor-1]))
	return last > unicode.MaxASCII || unicode.IsSpace(last)
}

// digitToneNumber（#175，方案 b）：只用數字鍵、最後一鍵是聲調鍵（3 4 6 7）的待定按鍵，在下面三種情況照字面
// 留成數字，不組成中文：
//   - 帶調讀音在詞庫沒有字，要靠 #69 的輕聲退回一聲才組得成（57 ㄓ˙→之、107 ㄅㄢ˙→班、07 ㄢ˙→安）；
//   - 在句首或接在空白、英文、標點後面，按鍵順序顛倒（813 的 ㄚㄅ、017 的 ㄢㄅ），真的在打注音時不會這樣打；
//   - 前面緊接著字面數字或數字標點（354 的 3 已照字面送出），是更長的數字的一部分。
//
// 第一種也適用於夾著標點鍵的數字（#176：2.7 的 ㄉㄡ˙ 沒有字，不退回一聲出「都」）。
//
// 其餘（53 只、54 至、84 阿、104 辦）照舊，跟常見注音輸入法的混打一樣按下聲調就出字。緊接在中文後面的
// 反序按鍵也出字（#190：大概這麼 824 → 大、中英混 823 → 打）：一般注音模式與接空白的一聲本來就不看順序，
// 中文後面緊接著打、又會這樣組成反序音節的數字很少（PTT 語料 24,383 次中 23 次）；要數字按 ↓ 選第二項的原按鍵。
func (s *Session) digitToneNumber(raw string, tone rune) bool {
	if raw == "" || strings.ContainsFunc(raw, unicode.IsLetter) || !strings.ContainsFunc(raw, unicode.IsDigit) {
		return false
	}
	digits := strings.Trim(raw, "0123456789") == ""
	if digits && (s.literalNumberBefore() != "" || !s.keysInSyllableOrder(raw) && !s.mixedAfterChinese()) {
		return true
	}
	c, ok := s.mixedComposer(raw)
	if !ok {
		return false
	}
	done, ok := c.Add(tone)
	if !ok {
		return false
	}
	return done.ToneOf() == 5 && !s.readingReachable(done)
}

// numberAfterLiteral（#176）：緊接在字面數字後面、沒有字母的待定按鍵，加上這個聲調鍵照字面是數字寫法時
// （3.4 的 .4、3-4 的 -4、6/23 的 /2＋3、3,472 的 ,4），照字面留下，不把標點鍵和聲調組成中文（3嘔、3二、6等、3誒72）。
// 聲調鍵 3 4 6 7 沒在組字時先照字面送出，3.4 的待定按鍵只剩 .4，要連同前面的 3 一起看；全是數字的（354）由 digitToneNumber 處理。
// 前面不是字面數字（句首、中文、空白後）的 2.4 豆、2/3 等、5/4 正照舊組成中文。
func (s *Session) numberAfterLiteral(raw, key string) bool {
	lit := s.literalNumberBefore()
	return lit != "" && !strings.ContainsFunc(raw, unicode.IsLetter) && numberLike(lit+raw+key)
}

// reviseDigitWord（#176）：數字鍵＋聲調鍵出的字（#175 的 03 俺、04 案、53 只、84 阿、103 版），可能隔著照字面送出的數字
// （846,000 的 6），後面緊接著一個數字標點再打數字時（03:00、04:10、53,082、846,000、04-06），是時間或數字寫法：
// 把那個字改回原按鍵，後面的按鍵照數字寫法接上。比照 #69 的 i 回頭改成英文。
// 沒有選過字（鎖定）才改；標點鍵和這個聲調鍵組得成有字的音節時是中文（294-3 戴爾、284-6 大而），也不改。
// 不是數字的（「只：」「案」後面接中文）照舊。那個字緊接在中文後面時（#201）也一樣改回（我53,082、莫忘04/09、我04:10，
// 規格「數字」的數字寫法）；中間隔著照字面送出的數字是那個字本身加上數字（高達3.2、降至6,762），照舊。
func (s *Session) reviseDigitWord(k string) {
	if len(k) != 1 || k[0] < '0' || k[0] > '9' || s.mixed.choice != 0 || s.mixed.accepted != "" {
		return
	}
	end, raw := s.cursor, s.mixed.raw
	typedColon := ":"
	if s.fullWidth {
		typedColon = "：" // 全形時 : 打全形
	}
	colon := raw == "" && end > 0 && s.literals[end-1] && string(s.syls[end-1]) == typedColon
	switch {
	case colon:
		end--
	case len(raw) != 1 || !strings.Contains(".,/-", raw):
		return
	default:
		if sym, ok := layout.Standard.Symbol(rune(k[0])); ok && zhuyin.ClassOf(sym) == zhuyin.Tone {
			if c, ok := s.mixedComposer(raw); ok {
				if done, ok := c.Add(sym); ok && s.readingReachable(done) && !s.rareDigitReading(raw, sym) {
					return
				}
			}
		}
	}
	at := end - 1
	for at >= 0 && s.literals[at] && len(s.syls[at]) == 1 && s.syls[at][0] >= '0' && s.syls[at][0] <= '9' {
		at--
	}
	keys := s.mixedKeys[at]
	afterChinese := at > 0 && !s.literals[at-1]
	if at < 0 || s.literals[at] || afterChinese && at < end-1 || len(keys) < 2 ||
		strings.Trim(keys, "0123456789") != "" || !strings.ContainsAny(keys[len(keys)-1:], "3467") {
		return
	}
	for start, lock := range s.locks {
		if start <= at && at < start+lock.Len {
			return
		}
	}
	text := keys
	for _, syl := range s.syls[at+1 : end] {
		text += string(syl)
	}
	for s.cursor > at {
		s.eraseBeforeCursor()
	}
	if colon {
		s.mixed.raw = ":"
	}
	s.insertMixedLiteral(text, false, false)
	s.refresh()
}

// tokenDigitWord（#241）：游標前一個字是英文後面只用數字鍵＋聲調鍵切出來的字（GT 後面的 103 版、GG 後面的 104 辦），
// 或 alnum.tsv 英數詞後面切出來的字（DDR5 後面的 56 直，#249），回傳它的原按鍵。
// 使用者選過的字（鎖定）不算。
func (s *Session) tokenDigitWord() (string, bool) {
	if s.cursor < 2 {
		return "", false
	}
	at := s.cursor - 1
	keys := s.mixedKeys[at]
	if s.literals[at] || len(keys) < 2 || strings.Trim(keys, "0123456789") != "" || !strings.ContainsAny(keys[len(keys)-1:], "3467") {
		return "", false
	}
	if prev := s.syls[at-1]; !s.literals[at-1] || len(prev) != 1 || !unicode.IsLetter(rune(prev[0])) && !s.knownAlnumBefore(at) {
		return "", false
	}
	for start, lock := range s.locks {
		if start <= at && at < start+lock.Len {
			return "", false
		}
	}
	return keys, true
}

// restoreTokenDigits 把 tokenDigitWord 的字改回原按鍵，接在待定按鍵前面。
func (s *Session) restoreTokenDigits(keys string) {
	s.eraseBeforeCursor()
	s.mixed.raw = keys + s.mixed.raw
	if s.mixed.literal > 0 {
		s.mixed.literal += len(keys)
	}
	s.refresh()
}

// reviseTokenDigits（#241）：tokenDigitWord 的下一鍵緊接著是聲調鍵或 @ _ 時，是更長的型號、編號（AB1037、ABC103_x）：
// 把那個字改回原按鍵，比照 #176 的 reviseDigitWord。1 2 5 是聲母（AI大＋2u,6 是「AI大跌」），8 9 自己常是下一個字（A啊啊、OP大啊），都不改。
// 0 也是 ㄢ，要看再下一鍵，見 settleTokenAn。
func (s *Session) reviseTokenDigits(k string) {
	if len(k) != 1 || !strings.Contains("3467@_", k) || s.mixed.raw != "" {
		return
	}
	if keys, ok := s.tokenDigitWord(); ok {
		s.restoreTokenDigits(keys)
	}
}

// settleTokenAn：tokenDigitWord 後面的 0 可能是型號（GT1030、GG1040），也可能是 ㄢ（Mac版安裝、CPI答案、AI大安站）。先照字面留在待定按鍵，
// 聲調鍵或空白組成中文就由 finishMixedTone 正常出字；再接數字、字母、標點，或聲調組不成字時才走到這裡，
// 是型號：把前面的字改回原按鍵，跟 0 接成一串。按 → 選原按鍵也是（mixedRight）。Enter、移動游標照畫面（GT版ㄢ），↓ 選過 0 的（choice）照選的。
// 取捨：接空白分不出 PC版安裝 和 GT1030 顯卡，不吃掉組好的字（PTT 全部與新聞兩個月重播：緊接英數的 X＋字＋ㄢ 211 次，一看到 0 就退回時全錯，
// 現在 146 次對，其餘是本來就不切的前段；型號接空白 24 次有 9 次變成字，打完按 → 選原按鍵再打空白）。
func (s *Session) settleTokenAn() {
	if s.mixed.raw != "0" || s.mixed.choice != 0 || s.mixed.accepted != "" || s.englishWord {
		return
	}
	if keys, ok := s.tokenDigitWord(); ok {
		s.restoreTokenDigits(keys)
	}
}

// literalDigitBefore：游標前一個字是照字面送出的半形數字。
func (s *Session) literalDigitBefore() bool {
	return s.literalDigitAt(s.cursor - 1)
}

// literalDigitAt：組字位置 at 是照字面的半形數字。
func (s *Session) literalDigitAt(at int) bool {
	return at >= 0 && s.literals[at] && len(s.syls[at]) == 1 && s.syls[at][0] >= '0' && s.syls[at][0] <= '9'
}

// digitWordKeys：at 是只用數字鍵加空白打出的中文字（#134 的 5 之、#162 的 20 單），或只用數字鍵加聲調鍵打出的字
// （#175：54 至、53 只），或單獨一個 . , 加空白打出的字（#187：. 歐），或 mp3、mp4（#249），↓ 的原按鍵排第二個。
func (s *Session) digitWordKeys(at int) bool {
	if at < 0 || at >= len(s.syls) || s.literals[at] {
		return false
	}
	keys := s.mixedKeys[at]
	if english.Alnum(keys) == english.AlnumKeysSecond {
		return true
	}
	digits, ok := strings.CutSuffix(keys, " ")
	if !ok && len(keys) > 1 && strings.ContainsAny(keys[len(keys)-1:], "3467") {
		digits, ok = keys, true
	}
	return ok && digits != "" && (strings.Trim(digits, "0123456789") == "" || digits == "." || digits == ",")
}

// digitsReadAsChinese（#89、#114、#116）：含數字的待定按鍵接空白時，一聲組得成字，而且照字面不是數字寫法
// （2; 1; 5/ 夾著不會出現在數字裡的標點），或結尾是 .（2. 都、5. 周）時讀成中文。條列編號的「1. 」「10. 」
// 組不成音節，照舊是數字；真的要「2. 」可按 ↓ 選原按鍵。小數、時間、分數（3.5、10:30、5/8）是數字寫法，不受影響。
func (s *Session) digitsReadAsChinese(raw string, tone rune) bool {
	if !strings.ContainsFunc(raw, unicode.IsDigit) {
		return false
	}
	if _, ok := s.mixedReading(raw, tone); !ok {
		return false
	}
	full := s.literalNumberBefore() + raw
	return !numberLike(full) || strings.HasSuffix(full, ".")
}

// numberLike：按鍵照字面看是數字寫法：數字之間可夾 . , : / -（3.5、1,000、10:30、5/8、2-3），
// 結尾可帶 . 或 ,（條列的「1. 」、列舉的「1, 2」）。; 不會出現在數字裡，結尾的 / - 也不是數字。
func numberLike(raw string) bool {
	digit := false
	for i, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case strings.ContainsRune(".,:/-", r) && digit:
			last := i == len(raw)-1
			if last && r != '.' && r != ',' || !last && (raw[i+1] < '0' || raw[i+1] > '9') {
				return false
			}
			digit = false
		default:
			return false
		}
	}
	return raw != ""
}

// literalNumberBefore：游標前面緊接著的字面數字與數字標點。聲調鍵 3 4 6 7 先照字面送出，
// 3.5 的待定按鍵只剩 .5，要連同前面的 3 一起判斷是不是數字寫法。
func (s *Session) literalNumberBefore() string {
	at := s.cursor
	for at > 0 && s.literals[at-1] && len(s.syls[at-1]) == 1 && strings.Contains("0123456789.,:/-", string(s.syls[at-1])) {
		at--
	}
	var b strings.Builder
	for _, syl := range s.syls[at:s.cursor] {
		b.WriteString(string(syl))
	}
	return b.String()
}

// mixedReachable：待定按鍵加上某個聲調可以組成詞庫裡的音節。
func (s *Session) mixedReachable(raw string) bool {
	for _, tone := range []rune{zhuyin.Tone1, 'ˊ', 'ˇ', 'ˋ', '˙'} {
		if _, ok := s.mixedReading(raw, tone); ok {
			return true
		}
	}
	return false
}

// mixedKeepsZhuyin：顯示成注音的待定按鍵在空白、Enter 時照官方留下注音：單鍵（c 是 ㄏ，#190），
// 或加某個聲調組得成字的（ㄋㄩ）。多鍵又怎樣都組不成字的照原按鍵。
func (s *Session) mixedKeepsZhuyin(raw string) bool { return len(raw) == 1 || s.mixedReachable(raw) }

// mixedAfterChinese：待定按鍵要插入的位置前面是中文音節（不是字面的英文、數字、空白或標點）。
func (s *Session) mixedAfterChinese() bool {
	if _, ok := s.prefixLiteralBefore(); ok {
		return true // 只當詞頭而原樣留下的注音（#107）仍是中文，下一個音節可能和它成詞。
	}
	return s.cursor > 0 && !s.literals[s.cursor-1]
}

// asciiLetters：整串都是 ASCII 字母。
func asciiLetters(t string) bool {
	return t != "" && !strings.ContainsFunc(t, func(r rune) bool { return r > unicode.MaxASCII || !unicode.IsLetter(r) })
}

// mixedLetterWord is a one-key English word that keeps its space over a
// first-tone reading. Lowercase i is ㄛ (喔) far more often than the pronoun,
// which is normally typed as uppercase I (#69).
func mixedLetterWord(raw string) bool { return strings.EqualFold(raw, "a") }

// A full speller also recognizes letter names (t/u/g). They must not turn
// ordinary one-key first-tone Chinese into English; a and I are actual words.
func (s *Session) mixedEnglishWord(raw string) bool {
	return (len(raw) > 1 || strings.EqualFold(raw, "a") || strings.EqualFold(raw, "i")) && (s.englishDict().Has(raw) || s.personalEnglishAllowed() && s.model.EnglishKnown(raw))
}

// mixedKey only handles printable pending input. Navigation/commit/candidates
// remain in the normal session state machine and flush through explicit hooks.
func (s *Session) mixedKey(k string) bool {
	if !s.mixedInput() || s.english {
		return false
	}
	rs := []rune(k)
	// 暫存的未打完注音或按鍵（pendingLiteral）後面接著打字時收回來接著組；方向鍵、Enter 等不收，游標照常移動。
	if s.mixed.raw == "" && len(rs) == 1 && unicode.IsPrint(rs[0]) {
		s.restorePending(true)
	}
	if !s.comp.Empty() {
		return false
	}
	if len(rs) == 1 && rs[0] > unicode.MaxASCII && unicode.IsPrint(rs[0]) {
		s.flushMixed()
		return false
	}
	if len(rs) != 1 || rs[0] > unicode.MaxASCII || !unicode.IsPrint(rs[0]) || k == "`" {
		return false
	}
	if k == " " && s.mixed.raw == "" {
		return false
	}
	if s.mixed.accepted != "" || s.mixed.choice == 1 && !s.mixed.edited {
		s.flushMixed() // Tab、↓ 換成的英文詞與原按鍵已經定了，接著打的另起一串（up Tab su3 是 up你）
	}
	if _, zhuyinKey := layout.Standard.Symbol(rs[0]); s.mixed.edited && k != " " && (zhuyinKey || unicode.IsLetter(rs[0])) {
		s.mixed.choice, s.mixed.edited = 0, false // 退格改過再打：progra 再打 m 是 program、hel 再打 pji3 是 help我
	}
	s.mixed.chosen = false // Tab、↓ 選的只對當時的按鍵，多打一鍵就能再換
	if len(s.mixed.raw) >= maxMixedPending {
		s.flushMixed()
	}
	// #208：↓ 選了注音解釋（2 → ㄉ、1 → ㄅ）之後接著打的鍵和它組不成同一個音節時（ㄉ 後面的 ㄊ），選好的注音先原樣留下，
	// 這一鍵開始新的待定按鍵；以前併成同一串、整串照字面顯示（我2wu0）。組得成的（ㄉ＋ㄜ）照舊接著組字，空白與聲調鍵由 finishMixedTone 完成。
	// 不照聲母、介音、韻母順序的（ㄡ 後面的 ㄨ）也是新的音節。
	if s.mixed.choice == 2 && k != " " {
		if sym, ok := layout.Standard.Symbol(rs[0]); !ok || zhuyin.ClassOf(sym) != zhuyin.Tone {
			if _, ok := s.mixedComposer(s.mixed.raw + k); !ok || !s.keysInSyllableOrder(s.mixed.raw+k) {
				s.keepMixedSyllable(zhuyin.Tone1, s.mixed.raw)
			}
		}
	}
	s.restoreDigitRun(k)
	s.reviseDigitWord(k)
	s.reviseDigitRun(k)
	s.reviseTokenDigits(k)
	if s.mixed.raw != "" && s.finishMixedTone(k) {
		return true
	}
	s.settleTokenAn()
	if k == " " {
		s.flushMixed()
		s.insertMixedLiteral(" ", false, false)
		return true
	}
	if sym, ok := layout.Standard.Symbol(rs[0]); ok && zhuyin.ClassOf(sym) == zhuyin.Tone && s.mixed.raw == "" {
		s.insertMixedLiteral(k, false, false)
		return true
	}
	// 打到一半的英文裡 _ ^ 是識別字、算式的一部分（user_name、x^2），不當破折號／刪節號（#118）。
	if _, ok := layout.Standard.Punct(rs[0]); ok && !(s.mixed.raw != "" && strings.ContainsAny(k, "_^")) {
		if s.mixed.raw == "" {
			// 緊接在字面數字後面的 :（3:00、7:33，#176）跟 10:30 一樣是半形、併進待定按鍵；3 4 6 7 是聲調鍵，
			// 沒在組字時先照字面送出，: 來的時候待定按鍵是空的。
			if k == ":" && s.literalDigitBefore() {
				s.mixed.raw = k
				return true
			}
			return false
		}
		// 網址、路徑、縮寫、引號裡的符號併進打到一半的英文（mixedJoinSymbols），不先送出英文、把後面的字母當注音。
		if strings.ContainsAny(k, mixedJoinSymbols) && (s.mixedText() == s.mixed.raw || s.mixed.choice == 0 && s.mixedEnglishWord(s.mixed.raw)) {
			s.mixed.raw += k
			return true
		}
		// 其他符號讓英文先定案（DNS(我)、hello!）。
		s.flushMixed()
		s.insertPunctKey(k)
		return true
	}
	if s.mixed.raw == "" && s.explicitSymbol(k) {
		s.insertLiteral(k) // 明確打的符號不參與組字，後面的按鍵另起一串（我$天）。見 hoshi_symbols.go
		return true
	}
	if s.mixed.raw == "" && s.digitAfterMoney(k) {
		if s.fullWidth {
			k = s.fullWidthText(k)
		}
		s.insertLiteral(k) // 錢符號後的數字照數字留（$20）
		return true
	}
	if s.mixed.choice == 3 {
		s.mixed.choice = 0 // 修正讀音只對 Tab 時的按鍵，接著打的照沒選過的判斷
	}
	s.mixed.raw += k
	return true
}

func (s *Session) literalWord(raw string) bool {
	return english.Abbreviation(raw) || s.vocabEnglish(raw)
}

func (s *Session) keptKeys(raw string) bool {
	return s.literalWord(raw) || s.mixedEnglishWord(raw) || strings.Trim(raw, "0123456789") == ""
}

// vocabEnglish：raw 恰好是使用者加的英文詞（#146）。Preview02 為零值時不看自訂詞彙。
func (s *Session) vocabEnglish(raw string) bool {
	return s.Preview02 && s.model.VocabEnglish(raw)
}

func (s *Session) vocabEnglishPrefix(raw string) bool {
	return s.Preview02 && s.model.VocabEnglishPrefix(raw)
}

// vocabEnglishWords：英文模式補字列出的「我的詞」（#247）。刻意不放進 englishPrefix：
// mixedText 用它判斷 englishPrior，放進去會改變混打的中英取捨。
func (s *Session) vocabEnglishWords(raw string, limit int) []string {
	if !s.Preview02 || !s.personalEnglishAllowed() {
		return nil
	}
	return s.model.VocabEnglishWords(raw, limit)
}

func (s *Session) personalEnglishAllowed() bool { return !s.private && !s.paused && !s.localBlocked }

func (s *Session) englishPrefix(prefix string, limit int) []english.Candidate {
	if !s.personalEnglishAllowed() {
		return s.englishDict().Prefix(prefix, limit)
	}
	return s.model.EnglishPrefix(s.englishDict(), prefix, limit)
}

func (s *Session) englishCorrections(text string, limit int) []english.Candidate {
	if !s.personalEnglishAllowed() {
		return s.englishDict().Corrections(text, limit)
	}
	return s.model.EnglishCorrections(s.englishDict(), text, limit)
}

// zhuyinKey 非零時，這格是單一注音鍵＋空白留下的注音符號，提交時據以更新選過的注音文（zhuyin_keys.go，#208）。
// judged 非空時，這格是神經判過的混打音節（判定時的讀音），prefix 是同一串按鍵照字面留在它前面的前段，↓ 據以列其他切法（flip.go）。
type mixedOrigin struct {
	assisted, explicit bool
	zhuyinKey          zhuyinKeyOrigin
	judged             zhuyin.Syllable
	prefix             string
}

func (s *Session) insertMixedLiteral(text string, assisted, explicit bool) {
	at := s.cursor
	s.insertLiteral(s.mixedLiteralText(text)) // 全形時英數與空白照微軟打全形（hello␣ → ｈｅｌｌｏ　）
	if s.mixedOrigins == nil {
		s.mixedOrigins = map[int]mixedOrigin{}
	}
	for pos := at; pos < s.cursor; pos++ {
		s.mixedOrigins[pos] = mixedOrigin{assisted: assisted, explicit: explicit}
	}
}

func (s *Session) shiftMixedOrigins(at, delta int) {
	if len(s.mixedOrigins) == 0 {
		s.mixedOrigins = nil // 同 shiftLiterals：空表不原地寫
		return
	}
	next := map[int]mixedOrigin{}
	for pos, origin := range s.mixedOrigins {
		switch {
		case pos < at:
			next[pos] = origin
		case delta > 0 || pos > at:
			next[pos+delta] = origin
		}
	}
	s.mixedOrigins = next
}

// contextualEnglish 是這次送出要學的英文詞（#328）。整段組字只有一串英文、前後只有空白或引號括號這類標點
// （mixedEnglishCommits 修掉的那些）時一個都不學：密碼和帳號就是這樣打的，欄位裡單獨一串，打完按 Enter、Tab
// 或點別處送出。macOS 的 LINE 等程式的密碼欄沒有標成密碼欄、也沒開安全輸入，按鍵照常進輸入法，外殼分不出來；
// 學到了就會在補字候選原樣列出整串密碼。英文模式一個字就是一段組字，按空白送出表示後面還有字，照常學。
// 詞出現在句子裡（跟中文或其他詞同一段送出，或英文模式按空白接著打）才算一次確認，門檻與每日上限不變。
// 用 ↓ 選回原按鍵（mp3、i16，#249）是明確的選擇，跟選中文候選一樣照常學。
func (s *Session) contextualEnglish() []personal.EnglishCommit {
	events := s.mixedEnglishCommits()
	if len(events) != 1 || events[0].Explicit || s.english && s.englishSpaceCommit {
		return events
	}
	chunks, inChunk := 0, false
	for at, syl := range s.syls {
		if !s.literals[at] {
			return events // 有中文：詞在句子裡
		}
		text := string(syl)
		switch {
		case unicode.IsSpace([]rune(text)[0]):
			inChunk = false
		case strings.ContainsAny(text, "\"'()[]{}<>,!?;"):
		default:
			if !inChunk {
				chunks++
			}
			inChunk = true
		}
	}
	if chunks > 1 {
		return events
	}
	return nil
}

// Extract final literal tokens, not a history of transient predictions. Missing
// key origins (symbols/paste/manual English), paths and URLs cannot confirm a
// word. Edits move or remove origins together with their visible characters.
func (s *Session) mixedEnglishCommits() []personal.EnglishCommit {
	var out []personal.EnglishCommit
	for at := 0; at < len(s.syls); {
		if !s.literals[at] {
			at++
			continue
		}
		end := at
		for end < len(s.syls) && s.literals[end] {
			end++
		}
		start := at
		for pos := at; pos <= end; pos++ {
			if pos < end && !unicode.IsSpace([]rune(string(s.syls[pos]))[0]) {
				continue
			}
			left, right := start, pos
			// Deliberately exclude period/slash/colon to avoid learning file paths
			// or parts of a URL as standalone names.
			punct := func(i int) bool { return strings.ContainsAny(string(s.syls[i]), "\"'()[]{}<>,!?;") }
			for left < right && punct(left) {
				left++
			}
			for right > left && punct(right-1) {
				right--
			}
			var word strings.Builder
			event := personal.EnglishCommit{Explicit: true}
			tracked := left < right
			for i := left; i < right; i++ {
				word.WriteString(string(s.syls[i]))
				origin, ok := s.mixedOrigins[i]
				tracked = tracked && ok
				event.Assisted = event.Assisted || origin.assisted
				event.Explicit = event.Explicit && origin.explicit
			}
			event.Text = word.String()
			if tracked && personal.EnglishToken(event.Text) {
				event.Suspicious = s.English.NearCommon(event.Text, englishCommonPrior(s.English))
				out = append(out, event)
			}
			start = pos + 1
		}
		at = end
	}
	return out
}

// mixedSnapshot 照 mixedSwap 畫小視窗。
func (s *Session) mixedSnapshot(snap *proto.Snapshot) {
	if _, text, ok := s.mixedSwap(); ok {
		if s.fullWidth {
			text = s.fullWidthText(text) // 換上去的按鍵、英文詞照全形顯示（insertMixedLiteral）
		}
		n := len([]rune(s.mixedText()))
		snap.SetSuggestion(snap.Cursor.Rune-n, n, text)
	}
}
