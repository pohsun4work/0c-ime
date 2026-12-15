package session

import (
	"slices"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 英數／標點插入時先讓未完成注音占住原本的顯示位置，並保留組音順序。
// 只有這種暫存注音可以還原；使用者從候選明確選入的原樣注音仍是字面文字。
//
// tone 非零時是「沒有字可讀、由聲調鍵完成」而原樣留下的整個音節（#109、#107）：畫面是注音
// 連同聲調（一聲不標），聲調符號緊接在 end() 之後。聲調還在時不還原成未完成注音，免得接著打的
// 聲母蓋掉它；只有聲調符號被刪掉後才變回一般的暫存注音，讓使用者改打別的聲調。
type pendingLiteral struct {
	start    int
	composer zhuyin.Composer
	// mixed：混打留下的待定按鍵，混打接著打字、退格時還原成 s.mixed，跟沒定案一樣。composer 是空的時畫面是原按鍵
	// （insertPendingKeys），否則畫面是注音（settleShown）。
	mixed pendingKeys
	// fullWidth：留下時的字寬。切換過字寬就不收回成待定按鍵：照原按鍵的照切換前的字寬定案，注音照注音接著組。
	fullWidth bool
	tone      int // 0：一般暫存注音；1–5：原樣留下的完整音節
	// prefix：音節本身沒有字、只是某個更長的詞的開頭，因此原樣留下（#107 的 ㄟ）。
	// 下一個音節能和它成詞時收回去一起解碼；使用者從 ↓ 明確選的原樣音節不會帶這個標記。
	prefix bool
	// untoned：聲調選填時沒打聲調就完成的音節（#150）；畫面同一聲（不標聲調），收回解碼時仍不限聲調。
	untoned bool
	// abbrev：簡拼音節原樣留下時記住它，收回解碼時仍是簡拼。
	abbrev zhuyin.Syllable
	// tail：同一串按鍵組成的字還緊接在後面（keepRunPrefix），不收回；那個字被刪掉後才跟一般待定按鍵一樣。
	tail bool
}

func (p pendingLiteral) end() int {
	if p.composer.Empty() {
		return p.start + len([]rune(p.mixed.raw))
	}
	return p.start + len([]rune(p.composer.String()))
}

// mark 是畫面上聲調符號占的字數：二、三、四聲與輕聲各一個，一聲不標。
func (p pendingLiteral) mark() int {
	if p.tone >= 2 {
		return 1
	}
	return 0
}

func (p pendingLiteral) syllable() zhuyin.Syllable {
	if p.abbrev != "" {
		return p.abbrev
	}
	if p.untoned {
		return zhuyin.Untone(zhuyin.Syllable(p.composer.String()))
	}
	return zhuyin.Syllable(p.composer.String()).WithTone(p.tone)
}

func (s *Session) shiftPendingLiterals(at, delta int) {
	if len(s.pendingLiterals) == 0 {
		return
	}
	// 複製而非原地修改，讓無法解碼的音節插入仍能完整回復狀態。
	next := make([]pendingLiteral, 0, len(s.pendingLiterals))
	for _, p := range s.pendingLiterals {
		switch {
		case at < p.start || delta > 0 && at == p.start:
			p.start += delta
		case at < p.end():
			continue // 注音本身已被編輯，不能再還原舊的符號或組音順序。
		case (p.mark() > 0 || p.tail) && at == p.end():
			if delta > 0 {
				continue // 注音與聲調、前段與後面的字之間插進別的字，不再是同一個音節、同一串。
			}
			p.tone, p.tail = 0, false // 刪掉聲調：其餘注音回到未完成，可改打別的聲調；刪掉後面的字：跟一般待定按鍵一樣收得回來。
		}
		next = append(next, p)
	}
	s.pendingLiterals = next
}

// restorePendingLiteral 收回游標前暫存的未打完注音（注音鍵、聲調鍵用），照原按鍵留下的不收。
func (s *Session) restorePendingLiteral() { s.restorePending(false) }

// restorePending：keys 時也收回混打留下的待定按鍵（混打的按鍵、退格用）；英文模式、切換過字寬時不收。
// 回報是否收回了照原按鍵留下的（畫面上是原按鍵）。
func (s *Session) restorePending(keys bool) bool {
	if !s.comp.Empty() || s.mixed.raw != "" {
		return false
	}
	for i, p := range s.pendingLiterals {
		mixed := keys && !s.english && p.fullWidth == s.fullWidth
		if p.tail || p.tone != 0 || p.end() != s.cursor || p.composer.Empty() && !mixed {
			continue
		}
		s.pendingLiterals = append(s.pendingLiterals[:i:i], s.pendingLiterals[i+1:]...)
		for s.cursor > p.start {
			s.eraseBeforeCursor()
		}
		if !mixed || p.mixed.raw == "" {
			s.comp = p.composer
			return false
		}
		s.mixed = p.mixed
		s.refresh() // 同一鍵可能接著定案（ji→ 再打 <），keepMixedDisplay 要拿刪掉之後的分詞
		return p.composer.Empty()
	}
	return false
}

// insertPendingKeys：顯示成還沒打完的注音的待定按鍵定案時（符號、數字鍵盤；Enter、移動游標見 settleShown）照原按鍵留下，
// 按過的鍵不丟（e( 是 e(、e 數字鍵盤 2 e 是 e2e）。緊接著打字或退格回到它後面時收回接著組（ji 數字鍵盤 1 退格再打 3 是 我）。
func (s *Session) insertPendingKeys(keys string) {
	p := pendingLiteral{start: s.cursor, mixed: pendingKeys{raw: keys}, fullWidth: s.fullWidth}
	s.insertMixedLiteral(keys, false, false)
	s.pendingLiterals = append(s.pendingLiterals, p)
}

// keepRunPrefix：[start, end) 照字面的 text 是同一串按鍵留在後面音節前面、沒選過的前段（2萬 的 2），記成待定按鍵。
// 後面的字被刪掉後，接著打字或退格回到它後面時收回，跟新打的接成同一串重判，同第一次打字（2億 刪掉億再打 u4，可以是 2億 或 第）。
// 插入的不是 text 照字面（配對括號多一格）時不記。
func (s *Session) keepRunPrefix(start, end int, text string) {
	if text != "" && s.literalTextIs(start, end, text) {
		s.pendingLiterals = append(s.pendingLiterals, pendingLiteral{start: start, mixed: pendingKeys{raw: text}, fullWidth: s.fullWidth, tail: true})
	}
}

// insertSyllableLiteral 把沒有字可讀、由聲調鍵完成的音節原樣留在游標處（#109、#107）：
// 注音連同聲調成為字面文字，可見、可退格、Enter 照樣送出；字面文字是解碼邊界，不學習。
// comp 是按聲調之前的組音狀態，接著打的注音從新的音節開始，不會蓋掉它。
func (s *Session) insertSyllableLiteral(comp zhuyin.Composer, syl zhuyin.Syllable) {
	p := pendingLiteral{start: s.cursor, composer: comp, tone: syl.ToneOf()}
	switch {
	case syl.Abbreviated():
		p.tone, p.abbrev = max(syl.ToneOf(), 1), syl // 簡拼：照打的樣子留下，沒打聲調的同一聲不標
	case syl.Untoned():
		p.tone, p.untoned = 1, true // 沒打聲調（#150）：照一聲的樣子原樣留下，不標聲調
	}
	s.insertLiteral(syl.Text())
	s.pendingLiterals = append(s.pendingLiterals, p)
}

// retypeSyllableLiteral 處理緊接在「沒有字、由聲調鍵完成而原樣留下」的音節之後的注音鍵（#85）：
// 打 ㄍㄨㄜˊ 才發現沒有字，接著打 ㄛ 是要把 ㄜ 改成 ㄛ，不是要在後面開新的音節。這一鍵若取代
// 該音節已有的同類介音或韻母、而且改完的讀音在某個聲調有字，就把音節收回注音暫存（不帶聲調），
// 等使用者重新按聲調，同按聲調之前直接改注音。聲母不取代、原本沒有的介音／韻母不補：刻意留下的
// 原樣注音（ㄏㄟˊ、ㄅ）後面最常接的是新的字（ㄏㄟˊ你、ㄏㄟˊ我、ㄉ一），不能被吃掉。
func (s *Session) retypeSyllableLiteral(key rune) bool {
	if !s.comp.Empty() || s.cursor == 0 {
		return false
	}
	p, ok := s.syllableLiteralAt(s.cursor - 1)
	if !ok || p.prefix || p.end()+p.mark() != s.cursor {
		return false
	}
	comp, sym, ok := layout.Standard.Press(p.composer, key)
	cl := zhuyin.ClassOf(sym)
	if !ok || cl != zhuyin.Medial && cl != zhuyin.Final {
		return false
	}
	if old := p.composer.Slot(cl); old == 0 || old == sym {
		return false
	}
	base := zhuyin.Syllable(comp.String())
	readable := false
	for tone := 1; tone <= 5 && !readable; tone++ {
		readable = len(s.model.Source().Exact([]zhuyin.Syllable{base.WithTone(tone)})) > 0
	}
	if !readable {
		return false
	}
	for i := range s.pendingLiterals {
		if s.pendingLiterals[i].start == p.start {
			s.pendingLiterals = append(s.pendingLiterals[:i:i], s.pendingLiterals[i+1:]...)
			break
		}
	}
	for s.cursor > p.start {
		s.eraseBeforeCursor()
	}
	s.comp = comp
	return true
}

// syllableState 是插入音節前的組字狀態，插入後解不出來時整個還原。
type syllableState struct {
	syls            []zhuyin.Syllable
	cursor          int
	locks           map[int]decode.Lock
	literals        map[int]bool
	pendingLiterals []pendingLiteral
	mixedKeys       map[int]string
	literalKeys     map[int]string
	brackets        map[int]bracketTag
	altLists        map[int][]string
	mixedOrigins    map[int]mixedOrigin
	displayed       map[int]string
	rejected        []personal.RejectedSeg
	spatial         map[int][]input.Hyp
}

// 插入、刪除都會換成新的切片與對照表，淺複製就足以還原。
func (s *Session) saveSyllables() syllableState {
	return syllableState{s.syls, s.cursor, s.locks, s.literals, s.pendingLiterals, s.mixedKeys, s.literalKeys, s.brackets, s.altLists, s.mixedOrigins, s.displayed,
		append([]personal.RejectedSeg(nil), s.rejected...), s.spatial}
}

func (s *Session) restoreSyllables(st syllableState) {
	s.syls, s.cursor, s.locks, s.literals, s.pendingLiterals = st.syls, st.cursor, st.locks, st.literals, st.pendingLiterals
	s.mixedKeys, s.literalKeys, s.brackets, s.mixedOrigins, s.displayed, s.rejected = st.mixedKeys, st.literalKeys, st.brackets, st.mixedOrigins, st.displayed, st.rejected
	s.spatial, s.altLists = st.spatial, st.altLists
}

// completeDecodable 回報游標前剛收進的音節所在的一段（字面文字之間）能否解成完整的詞，
// 不算「更長的詞的開頭」那種尾端前綴；開了模糊音時近音也算。
func (s *Session) completeDecodable() bool {
	partial := false // 顯示路徑沒有用前綴蓋到這個音節，就已經是完整的詞，不必再解一次。
	for _, g := range s.path {
		partial = partial || g.Partial && g.Start < s.cursor && s.cursor <= g.End
	}
	if !partial {
		return true
	}
	start, end := s.cursor-1, s.cursor
	for start > 0 && !s.literals[start-1] {
		start--
	}
	for end < len(s.syls) && !s.literals[end] {
		end++
	}
	lat := s.lattice()
	if s.Fuzzy.Enabled() {
		lat = s.Fuzzy.Widen(lat, s.syls, 0, len(s.syls))
		maxCost := s.dec.MaxCost
		s.dec.MaxCost = fuzzy.MaxWordCost
		defer func() { s.dec.MaxCost = maxCost }()
	}
	return len(s.dec.Decode(lat[start:end], s.locksIn(start, end), false)) > 0
}

// prefixLiteralBefore 回傳緊接在游標前、只因「自己沒有字」而原樣留下的音節。
func (s *Session) prefixLiteralBefore() (pendingLiteral, bool) {
	if s.cursor == 0 {
		return pendingLiteral{}, false
	}
	p, ok := s.syllableLiteralAt(s.cursor - 1)
	if !ok || !p.prefix || p.end()+p.mark() != s.cursor {
		return pendingLiteral{}, false
	}
	return p, true
}

// joinPrefixLiteral：游標前是只因「自己沒有字」而原樣留下的音節時，試著把它和剛完成的音節
// 一起收回解碼（ㄋㄧ＋ㄗ˙＝妮子、ㄋㄧ＋ㄨㄟˊ＝妮維…）；接不成詞就維持原樣，回傳 false。
func (s *Session) joinPrefixLiteral(done zhuyin.Syllable) bool {
	p, ok := s.prefixLiteralBefore()
	if !ok {
		return false
	}
	saved := s.saveSyllables()
	for s.cursor > p.start {
		s.eraseBeforeCursor()
	}
	s.insert(p.syllable())
	s.insert(done)
	if s.refresh(); len(s.path) > 0 {
		return true
	}
	s.restoreSyllables(saved)
	s.refresh()
	return false
}

// syllableLiteralAt 回傳涵蓋 pos 的原樣音節（聲調仍在）。
func (s *Session) syllableLiteralAt(pos int) (pendingLiteral, bool) {
	for _, p := range s.pendingLiterals {
		if p.tone != 0 && p.start <= pos && pos < p.end()+p.mark() {
			return p, true
		}
	}
	return pendingLiteral{}, false
}

// openSyllableLiteral 讓 ↓ 把原樣音節當成一個整體，排法同其他改組字區的清單（P8）：畫面上帶聲調的原樣注音、這個讀音的字、
// 原按鍵、其他聲調；選了注音照樣是原樣文字。
//   - 字（選過的注音文讓 5␣ 出 ㄓ、t␣ 出 ㄔ，或從這裡換成有字的 ㄓˋ，#296）：選了換回一般的字（selectSyllableChar）；
//     不列的話這格只剩原按鍵可選，回不到平常出的「之」。
//   - 原按鍵（c␣ 的 ㄏ，#190）：選了變回英數（比照 #162 出字後的原按鍵）。
//   - 其他聲調照符號按 ↓「同組可重選」的規則；自己不是音節的單一注音（ㄉ、ㄏ）不列，打的注音只換得回原按鍵。
func (s *Session) openSyllableLiteral(p pendingLiteral) {
	syl := p.syllable()
	items := append([]string{syl.Text()}, s.syllableChars(syl, p.start)...)
	chars := len(items)
	keys := s.mixedKeys[p.start]
	if keys != "" {
		items = append(items, keys)
	}
	if utf8.RuneCountInString(string(syl.Base())) > 1 || syl.Legal() {
		for tone := 1; tone <= 5; tone++ {
			if tone != p.tone {
				items = append(items, string(syl.WithTone(tone)))
			}
		}
	}
	s.openSymbols(items, p.start, p.end()+p.mark()-p.start, false)
	s.cand.syllable, s.cand.chars = &p, chars
	if keys != "" {
		s.cand.keyLiterals = map[int]string{chars: keys}
	}
}

// syllableChars 依 at 前一個字的語境排序，列出完整音節 syl 自己的字；只能當詞頭（#107）或沒打聲調的（#150）沒有。
func (s *Session) syllableChars(syl zhuyin.Syllable, at int) []string {
	if !s.hasSyllableChars(syl) {
		return nil
	}
	left, _ := s.zhuyinLeft(at)
	dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
	var out []string
	for _, c := range dec.Candidates(input.Exact{}.Expand([]zhuyin.Syllable{syl}), 0, 1, left, nil) {
		out = append(out, c.Entry.Surface)
	}
	return out
}

// hasSyllableChars：syllableChars 有沒有字，不排序。
func (s *Session) hasSyllableChars(syl zhuyin.Syllable) bool {
	return !syl.Untoned() && len(s.model.Source().Exact([]zhuyin.Syllable{syl})) > 0
}

// selectSyllableChar 把原樣音節換回一般音節並鎖定選的字 word，原按鍵（5␣）照舊記在這格，↓ 清單照舊列得到。
// 這格是選過的注音文時，選了字就是不要注音：提交時跟選回原按鍵一樣讓紀錄消失（zhuyinKeyDeclined）。
func (s *Session) selectSyllableChar(p pendingLiteral, start, length int, word string) {
	keys := s.mixedKeys[start]
	declined := false
	if sym, ok := s.keySymbol(keys[:min(1, len(keys))]); ok && len(keys) == 2 && keys[1] == ' ' && p.syllable() == zhuyin.Syllable(string(sym)) {
		declined = true
	}
	// 畫面上其他字照舊（神經選過的字不換回統計首選）：拿掉這格的字面後，後面的位置往前移。
	var shown []decode.Seg
	for _, g := range s.path {
		switch {
		case g.End <= start:
			shown = append(shown, g)
		case g.Start >= start+length:
			g.Start, g.End = g.Start-length+1, g.End-length+1
			shown = append(shown, g)
		}
	}
	auto := slices.Clone(s.autoLog)
	s.cursor = start + length
	for range length {
		s.eraseBeforeCursor()
	}
	if keys != "" {
		s.insertMixedReading(p.syllable(), keys)
	} else {
		s.insert(p.syllable())
	}
	if declined {
		s.markZhuyinKey(start, zhuyinKeyDeclined)
	}
	s.locks[start] = decode.Lock{Word: word, Len: 1}
	s.cand = nil
	s.refreshSelection(shown, auto, decode.Seg{Word: word, Start: start, End: start + 1})
}

// pendingStash 是切到英文時清掉的未打完注音（#90），包含中英混打尚未定案、畫面顯示成注音的按鍵。
type pendingStash struct {
	comp  zhuyin.Composer
	mixed pendingKeys
}

// clearPendingZhuyin 清掉未打完的注音，已組好的字保留；沒有可清的內容時回傳 nil。
// 中英混打的暫存按鍵只有畫面顯示成注音時才清，顯示成英數的照舊留成字面文字。
func (s *Session) clearPendingZhuyin() *pendingStash {
	var stash pendingStash
	if s.mixed.raw != "" && s.mixedShowsZhuyin() {
		stash.mixed = s.mixed
		s.clearMixed()
	}
	if !s.comp.Empty() {
		stash.comp = s.comp
		s.comp.Reset()
	}
	if stash.mixed.raw == "" && stash.comp.Empty() {
		return nil
	}
	return &stash
}
