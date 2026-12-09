package session

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// ↓ 翻邊（P8）：混打判定之後，↓ 清單翻得回另一邊。同一串按鍵是兩次結算（聲調鍵、空白）之間打的按鍵（市值2萬 的 2j04）。
//   - 神經判過的字（mixedOrigin.judged）：同一串按鍵的其他切法排在畫面上的字後面（斷 的 2萬、2萬 的 斷）。
//     Tab 換到整串的清單：修改「2萬」列其他切法的所有字（斷 段 緞…），照「修改字詞的位置」只往一個方向包（cycleCandidateLength）。
//   - 照字面留下的英數（ssl、up）：規則組得出的字與注音（孬…、ㄋㄠ）。

const (
	// flipFollowRunes：切法的字給神經評分時帶的後文字數（萬 後面的 多、塊錢）。
	flipFollowRunes = 4
	// flipMargin：切法比畫面上的樣子差這麼多以內才列。
	flipMargin = 10.0
)

// flipPick 是 ↓ 翻邊的一項：組字區 [start, end) 換成前段 prefix 照字面、後段音節 syl（原按鍵 keys）鎖定成 char；
// char 是空字串時原樣留下注音（ㄋㄠ）。keep 是畫面上的樣子本身（ssl、2萬、說不），選了不動。
type flipPick struct {
	start, end int
	prefix     string
	syl        zhuyin.Syllable
	keys       string
	char       string
	keep       bool
}

// markJudged 把 [from, s.cursor) 裡混打組成的音節記成神經判過的；prefix 是同一串按鍵照字面留在
// 第一個音節前面的前段（2萬 的 2）。
func (s *Session) markJudged(from int, prefix string) {
	for at := max(0, from); at < s.cursor; at++ {
		if s.literals[at] || s.mixedKeys[at] == "" {
			continue
		}
		if s.mixedOrigins == nil {
			s.mixedOrigins = map[int]mixedOrigin{}
		}
		o := s.mixedOrigins[at]
		o.judged, o.prefix = s.syls[at], prefix
		s.mixedOrigins[at] = o
		prefix = ""
	}
}

// judgedKeys：pos 是神經判過、還沒改過讀音的字時，同一串按鍵從 start 開始，all 是前段照字面的文字加上這格的按鍵，
// cut 是前段的長度。前段被改過時只看這格自己的按鍵。
func (s *Session) judgedKeys(pos int) (start int, all string, cut int, ok bool) {
	o, keys := s.mixedOrigins[pos], s.mixedKeys[pos]
	if o.judged == "" || keys == "" || s.literals[pos] || s.syls[pos] != o.judged {
		return 0, "", 0, false
	}
	start = pos - utf8.RuneCountInString(o.prefix)
	if !s.literalTextIs(start, pos, o.prefix) {
		start, o.prefix = pos, ""
	}
	return start, o.prefix + keys, len(o.prefix), true
}

// judgedSplits：同一串按鍵的其他切法（還沒選字）：前段沒有或是詞、數字、標點（mixedWordPrefix），後段有字母、照順序組成一個音節
// （斷 的 2萬、第 的 2億、2萬 的 斷；八 的 1啊 只有數字鍵，要的是 18）。
func (s *Session) judgedSplits(pos int) []flipPick {
	start, all, cut, ok := s.judgedKeys(pos)
	if !ok {
		return nil
	}
	var flips []flipPick
	for at := range len(all) {
		if at == cut || at > 0 && !s.mixedWordPrefix(all[:at]) || !strings.ContainsFunc(all[at:], unicode.IsLetter) {
			continue
		}
		if syls, ok := s.strictSyllables(all[at:]); ok && len(syls) == 1 {
			flips = append(flips, flipPick{start: start, end: pos + 1, prefix: all[:at], syl: syls[0], keys: all[at:]})
		}
	}
	return flips
}

// flipSpan：q 是神經判過、前段照字面還在的字（2萬 的 萬），而且其他切法有字時，回傳同一串按鍵從 from 開始的其他切法；
// from 是 -1 時從整串的起點，在前段裡時從那裡開始，前段切在 from 前面的切法不列
func (s *Session) flipSpan(q, from int) (start int, splits []flipPick, ok bool) {
	if q < 0 || q >= len(s.syls) {
		return 0, nil, false
	}
	start, _, cut, ok := s.judgedKeys(q)
	if !ok || cut == 0 || from >= start+cut {
		return 0, nil, false
	}
	skip := max(0, from-start)
	for _, f := range s.judgedSplits(q) {
		if len(f.prefix) >= skip {
			f.start, f.prefix = start+skip, f.prefix[skip:]
			splits = append(splits, f)
		}
	}
	return start + skip, splits, slices.ContainsFunc(splits, func(f flipPick) bool { return s.hasSyllableChars(f.syl) })
}

func (s *Session) openFlipSpanFrom(pos int) bool {
	q := pos
	for q < len(s.syls) && s.literals[q] {
		q++
	}
	if start, _, _, ok := s.judgedKeys(q); !ok || start > pos {
		return false
	}
	return s.openFlipSpan(q, pos, false)
}

// openFlipSpan 開同一串按鍵的清單（flipSpan）；沒有時回 false、不動候選
func (s *Session) openFlipSpan(q, from int, before bool) bool {
	start, splits, ok := s.flipSpan(q, from)
	if !ok {
		return false
	}
	preferred := map[string]string{}
	for _, f := range s.chooseFlipChars(slices.Clone(splits)) {
		preferred[f.keys] = f.char
	}
	c := &candState{start: start, length: q + 1 - start, before: before, flips: map[int]flipPick{}}
	add := func(f flipPick, text string) {
		c.flips[len(c.items)] = f
		c.items = append(c.items, rawCandidate(text))
	}
	add(flipPick{keep: true}, s.spanText(start, q+1-start))
	for i, f := range splits {
		list := s.syllableChars(f.syl, start)
		if p := preferred[f.keys]; p != "" {
			list = slices.Insert(slices.DeleteFunc(list, func(c string) bool { return c == p }), 0, p)
		}
		for _, char := range list {
			f.char = char
			add(f, s.mixedLiteralText(f.prefix)+char)
		}
		if i == len(splits)-1 { // 原按鍵照順序打的，跟單字清單一樣排在最後的注音前面（… / 2u4 / ㄉㄧˋ），選了照原按鍵留下
			c.keyLiterals = map[int]string{len(c.items): f.prefix + f.keys}
			c.items = append(c.items, rawCandidate(f.prefix+f.keys))
		}
		f.char = ""
		add(f, s.mixedLiteralText(f.prefix)+f.syl.Text())
	}
	s.cand = c
	return true
}

// literalTextIs：[start, end) 都是字面文字，內容是 text（全形時是它的全形）。
func (s *Session) literalTextIs(start, end int, text string) bool {
	if start < 0 {
		return false
	}
	var b strings.Builder
	for at := start; at < end; at++ {
		if !s.literals[at] {
			return false
		}
		b.WriteString(string(s.syls[at]))
	}
	return b.String() == text || b.String() == s.fullWidthText(text)
}

// chooseFlipChars 替每種切法選字：神經帶前文與後文（flipFollowRunes）比同音字；也跟畫面上的樣子比，不帶後文（後文是照畫面上的字
// 解的：賺快錢 的 快錢 對 5萬 不公平）差 flipMargin 以上的切法不列（翻邊 的 1u0␣ 不列 1煙、多 不列 2窩）。問不到神經時都不列。
func (s *Session) chooseFlipChars(flips []flipPick) []flipPick {
	if len(flips) == 0 || s.Rerank.Texts == nil || s.private || s.paused || s.english || s.mixedBusy > 0 {
		return nil
	}
	start, end := flips[0].start, flips[0].end
	follow := s.spanText(end, min(flipFollowRunes, len(s.syls)-end))
	var texts []string
	seen := map[string]int{}
	add := func(t string) int {
		if i, ok := seen[t]; ok {
			return i
		}
		if !s.Rerank.FitsText(t) {
			return -1
		}
		seen[t] = len(texts)
		texts = append(texts, t)
		return len(texts) - 1
	}
	shown := s.spanText(start, end-start)
	shownAt := add(shown)
	type option struct {
		char       string
		with, bare int // texts 的索引：帶後文、不帶後文；-1 是送不出去
	}
	limit := min(mixedNeuralNBest, (rerank.MaxTexts-1)/(2*len(flips)))
	dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
	options := make([][]option, len(flips))
	for i, f := range flips {
		for _, c := range dec.Candidates(input.Exact{}.Expand([]zhuyin.Syllable{f.syl}), 0, 1, dec.InitialLeft(), nil) {
			if len(options[i]) == limit {
				break
			}
			t := s.mixedLiteralText(f.prefix) + c.Entry.Surface
			options[i] = append(options[i], option{c.Entry.Surface, add(t + follow), add(t)})
		}
	}
	if shownAt < 0 || len(texts) < 2 {
		return nil
	}
	scores, err := s.scoreTexts(texts, start, mixedNeuralDeadline)
	if err != nil {
		return nil
	}
	out := flips[:0]
	for i, f := range flips {
		if len(options[i]) == 0 {
			continue
		}
		best := options[i][0]
		for _, o := range options[i][1:] {
			if o.with >= 0 && (best.with < 0 || scores[o.with] > scores[best.with]) {
				best = o
			}
		}
		if best.bare < 0 || scores[best.bare] < scores[shownAt]-flipMargin {
			continue
		}
		f.char = best.char
		out = append(out, f)
	}
	return out
}

// openRunFlips 開 pos 那串使用者打的英數（pos 是緊接在後的空白也算）的清單；只有英數自己時不開，回 false
func (s *Session) openRunFlips(pos int) bool {
	a, b, ok := s.typedRun(pos)
	if !ok {
		return false
	}
	shown := s.spanText(a, b-a)
	run := strings.Map(asciiOf, shown)
	items := []string{shown}
	flips := map[int]flipPick{0: {keep: true}}
	if !s.english && strings.ContainsFunc(run, unicode.IsLetter) { // 英文模式的英文詞由英文補全（refreshEnglishCandidates）列
		for _, w := range s.englishPrefix(run, runEnglishWords+1) {
			if len(items) <= runEnglishWords && !strings.EqualFold(w.Text, run) {
				flips[len(items)] = flipPick{start: a, end: b, prefix: w.Text}
				items = append(items, s.mixedLiteralText(w.Text))
			}
		}
	}
	if b-a == 1 {
		if len(items) == 1 {
			return false
		}
		rest := s.literalKeyAlternatives([]string{shown}, a, 1)
		s.openSymbols(append(items, rest[1:]...), a, 1, false)
		s.cand.flips = flips
		return true
	}
	if syl, key, ok := s.runSyllable(run); ok {
		end, keys := b, run
		if key == " " && s.spaceAt(b) {
			end, keys = b+1, run+" "
		}
		pick := flipPick{start: a, end: end, syl: syl, keys: keys}
		for _, char := range s.syllableChars(syl, a) {
			pick.char = char
			flips[len(items)] = pick
			items = append(items, char)
		}
		pick.char = ""
		flips[len(items)] = pick
		items = append(items, syl.Text())
	}
	if len(items) == 1 {
		return false
	}
	s.openSymbols(items, a, b-a, false)
	s.cand.flips = flips
	return true
}

const runEnglishWords = 5

// runSyllable：英數 run 整串組成的一個音節；key 是結尾的聲調鍵，沒有聲調鍵時是一聲的空白
func (s *Session) runSyllable(run string) (syl zhuyin.Syllable, key string, ok bool) {
	body, key, tone := run, " ", zhuyin.Tone1
	if sym, ok := layout.Standard.Symbol(rune(run[len(run)-1])); ok && zhuyin.ClassOf(sym) == zhuyin.Tone {
		body, key, tone = run[:len(run)-1], run[len(run)-1:], sym // mp3 的 3 是聲調
	}
	if body == "" {
		return "", "", false
	}
	if syls, strict := s.strictSyllables(body + key); strict && len(syls) == 1 {
		return syls[0], key, true
	}
	if at, done, repaired := s.repairFor(body, key, tone); repaired && at == 0 {
		return done, key, true
	}
	var c zhuyin.Composer
	for _, k := range body {
		sym, ok := layout.Standard.Symbol(k)
		cl := zhuyin.ClassOf(sym)
		if !ok || cl == zhuyin.None || cl == zhuyin.Tone || c.Slot(cl) != 0 && c.Slot(cl) != sym {
			return "", "", false
		}
		c.Add(sym)
	}
	done, ok := c.Add(tone)
	return done, key, ok && done.Legal()
}

// typedRun：pos（或 pos 是緊接著的空白時它前面）那一串使用者打的英數 [a, b)（全形時是全形）。
func (s *Session) typedRun(pos int) (a, b int, ok bool) {
	key := func(at int) rune {
		if at < 0 || at >= len(s.syls) || !s.literals[at] {
			return 0
		}
		rs := []rune(string(s.syls[at]))
		if _, typed := s.mixedOrigins[at]; !typed || len(rs) != 1 {
			return 0
		}
		return asciiOf(rs[0])
	}
	alnum := func(at int) bool {
		r := key(at)
		return '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	}
	if !alnum(pos) {
		if !s.spaceAt(pos) || !alnum(pos-1) {
			return 0, 0, false
		}
		pos--
	}
	a, b = pos, pos+1
	for alnum(a - 1) {
		a--
	}
	for alnum(b) {
		b++
	}
	return a, b, true
}

func (s *Session) spaceAt(at int) bool {
	return at < len(s.syls) && s.literals[at] && (s.syls[at] == " " || s.syls[at] == "　")
}

// asciiOf：全形的英數與符號（ｓ、２）轉回半形按鍵。
func asciiOf(r rune) rune {
	if 0xFF01 <= r && r <= 0xFF5E {
		return r - 0xFEE0
	}
	return r
}

// mixedLiteralText：insertMixedLiteral 插入 text 時畫面上的樣子（全形時混打照常，英數轉全形）。
func (s *Session) mixedLiteralText(text string) string {
	if s.fullWidth && !s.english {
		return s.fullWidthText(text)
	}
	return text
}

// selectFlip 照 f 換掉組字區 [f.start, f.end)：前段照字面，後段的音節鎖定成選的字（char 空字串時原樣留下注音；syl 空字串時只有前段），原按鍵記在音節上，
// 選了字的記成神經判過的，再按 ↓ 翻得回去。改的是按鍵怎麼切，不只是選字：換完其餘的字照常重排（選了 5萬 之後 快錢 → 塊錢）。
func (s *Session) selectFlip(f flipPick) bool {
	s.cand = nil
	if f.keep {
		return true
	}
	cursor, allow := s.cursor, s.allowRerank
	s.allowRerank = false // 換到一半時不評分，換完整句重解評分一次（同 replaceMixed）
	s.cursor = f.end
	for s.cursor > f.start {
		s.eraseBeforeCursor()
	}
	s.insertMixedPrefix(f.prefix, false, true)
	pos := s.cursor
	switch {
	case f.syl == "":
	case f.char == "":
		s.insertSyllableLiteral(baseComposer(f.syl), f.syl)
		if s.mixedKeys == nil {
			s.mixedKeys = map[int]string{}
		}
		s.mixedKeys[pos] = f.keys
	default:
		s.insertMixedReading(f.syl, f.keys)
		s.locks[pos] = decode.Lock{Word: f.char, Len: 1}
		s.markJudged(pos, f.prefix)
	}
	s.allowRerank = allow
	if delta := s.cursor - f.end; !s.AdvanceAfterSelect {
		switch {
		case cursor >= f.end:
			s.cursor = cursor + delta
		case cursor <= f.start:
			s.cursor = cursor
		}
	}
	if !s.Rescore() {
		s.refresh()
	}
	return true
}
