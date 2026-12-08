package session

import (
	"slices"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/core/decode"
	"github.com/0c-biggo/0c-ime/core/input"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 上排數字鍵（規格「數字」）：只有數字鍵、沒選過的待定按鍵，畫面照 digitsShown，空白照畫面出字，不問神經。
//   - 照順序組得成音節的顯示注音，句首、空白後、英文後、中文後都一樣（2 ㄉ、10 ㄅㄢ、我 28 是 我 ㄉㄚ）；
//     前一個字沒打聲調就接著打的（202、15、110）、順序顛倒的（05）、接在字面數字後面的（3.18、56 改回數字後的 10）照數字。
//   - 空白：顯示注音的，一聲有字出字（5 之、10 班），沒有字出原按鍵加空白（2␣）；顯示數字的照數字加空白。

// digitKeys：raw 只有上排數字鍵。
func digitKeys(raw string) bool {
	return raw != "" && strings.Trim(raw, "0123456789") == ""
}

// digitsPending：待定按鍵只有數字鍵、沒選過：畫面與空白照數字的規則。
func (s *Session) digitsPending() bool {
	p := s.mixed
	return p.choice == 0 && p.accepted == "" && !s.englishWord && digitKeys(p.raw)
}

// digitsShown：digitsPending 的待定按鍵照順序組得成音節、前面不是字面數字時顯示的注音。
func (s *Session) digitsShown() (zhuyin.Composer, bool) {
	raw := s.mixed.raw
	if s.afterLiteralNumber() || !s.keysInSyllableOrder(raw) {
		return zhuyin.Composer{}, false
	}
	c, ok := s.mixedComposer(raw)
	return c, ok && zhuyin.Completable(zhuyin.Syllable(c.String()))
}

// digitsSpace：digitsPending 的待定按鍵接空白照畫面：顯示注音、一聲有字的組成那個字，其他照原按鍵定案加空白（2␣ 不再收回接著組）。
func (s *Session) digitsSpace() mixedToneAction {
	if _, shown := s.digitsShown(); shown {
		if done, ok := s.mixedReading(s.mixed.raw, zhuyin.Tone1); ok && done.ToneOf() == 1 &&
			len(s.model.Source().Exact([]zhuyin.Syllable{done})) > 0 {
			return mixedSyllable(0, done)
		}
	}
	return mixedToneAction{kind: mixedToneSpaceAsTyped}
}

// digitsRun：聲調鍵收尾只有數字鍵的待定按鍵時，整串上排數字鍵 4 個以上（2104、1204）照數字。
// 第一個字打了聲調的（504 戰 後面接 0）在打到第 4 鍵時由 reviseDigitRun 決定。
func digitsRun(raw string) bool {
	return digitKeys(raw) && len(raw) >= 3
}

// reviseDigitRun（規格「數字」：整串上排數字鍵 4 個以上、第一個字打了聲調的看上下文）：只用數字鍵打了聲調組成的字
// （56 值、504 戰、184 爸）後面接著打數字鍵，整串打到第 4 鍵時照 digitRunReadsAsChinese 決定照字還是照數字。
// 照數字時把那幾個字改回原按鍵，後面的數字接在字面數字後面照數字；接著打的鍵讓最後的數字跟它組字時放回來（restoreDigitRun）。緊接在英數後面的（GT 版 的 103）照型號的規則（tokenDigitWord）。
func (s *Session) reviseDigitRun(k string) {
	if len(k) != 1 || k[0] < '0' || k[0] > '9' || s.mixed.choice != 0 || s.mixed.accepted != "" || s.englishWord ||
		s.mixed.raw != "" && !digitKeys(s.mixed.raw) {
		return
	}
	start := s.cursor
	for start > 0 && s.tonedDigitWord(start-1) {
		start--
	}
	keys := s.originalMixedKeys(start, s.cursor-start)
	if start == s.cursor || len(keys)+len(s.mixed.raw)+1 != 4 || start > 0 && s.literals[start-1] && asciiAlnum(string(s.syls[start-1])) ||
		s.digitRunReadsAsChinese(start, keys, s.mixed.raw+k) {
		return
	}
	undo := &digitRunUndo{start: start, syls: slices.Clone(s.syls[start:s.cursor])}
	for at := start; at < s.cursor; at++ {
		undo.keys = append(undo.keys, s.mixedKeys[at])
	}
	for s.cursor > start {
		s.eraseBeforeCursor()
	}
	s.insertMixedLiteral(keys, false, false)
	s.refresh()
	s.digitUndo = undo
}

// digitRunUndo 記下 reviseDigitRun 改回數字的字（組字位置、音節、各自的原按鍵）。
type digitRunUndo struct {
	start int
	syls  []zhuyin.Syllable
	keys  []string
}

// restoreDigitRun：reviseDigitRun 改回數字之後，接著打的不是數字鍵、而且讓待定的數字跟它照順序組字時（284 大＋2 打到第 4 鍵改成 2842，
// 再打 k 是 2k 的 ㄉㄜ），整串不是都是數字鍵：把那幾個字放回來（大的）。
func (s *Session) restoreDigitRun(k string) {
	if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		return
	}
	u := s.digitUndo
	s.digitUndo = nil
	if u == nil || !s.digitsPending() {
		return
	}
	keys := strings.Join(u.keys, "")
	if s.cursor != u.start+len(keys) || s.spanText(u.start, len(keys)) != keys {
		return
	}
	if _, ok := s.mixedComposer(s.mixed.raw + k); !ok || !s.keysInSyllableOrder(s.mixed.raw+k) {
		return
	}
	for s.cursor > u.start {
		s.eraseBeforeCursor()
	}
	for i, syl := range u.syls {
		s.insertMixedTyped(syl, u.keys[i])
	}
	s.refresh()
}

// asciiAlnum：text 只有 ASCII 英文字母或數字。
func asciiAlnum(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9')
	})
}

// tonedDigitWord：at 是只用數字鍵、以聲調鍵結尾打出的字（54 至、184 爸），沒有手選過。
func (s *Session) tonedDigitWord(at int) bool {
	keys := s.mixedKeys[at]
	if s.literals[at] || len(keys) < 2 || !digitKeys(keys) || !strings.ContainsAny(keys[len(keys)-1:], "3467") {
		return false
	}
	for start, lock := range s.locks {
		if start <= at && at < start+lock.Len {
			return false
		}
	}
	return true
}

// digitRunReadsAsChinese：[start, cursor) 的字接著 pending 照字。有前文時神經比照字與整串照數字（keys＋pending）
// 哪個更像前文後面會接的（我明天值班、我爸爸）：照字的一方是那幾個字接 pending 原樣，或連同 pending 加各個聲調重新選字
// （56 直＋10 是 值班）。沒有前文、問不到神經時照 digitRunFormsWord（值班、爸爸照字，5040 照數字）。
func (s *Session) digitRunReadsAsChinese(start int, keys, pending string) bool {
	if strings.TrimSpace(s.neuralContext()+s.spanText(0, start)) == "" || !s.mixedNeuralReady() {
		return s.digitRunFormsWord(start, pending)
	}
	texts := []string{keys + pending, s.spanText(start, s.cursor-start) + pending}
	for _, w := range s.digitRunWords(s.syls[start:s.cursor], pending) {
		if !slices.Contains(texts, w) {
			texts = append(texts, w)
		}
	}
	texts = slices.DeleteFunc(texts, func(t string) bool { return !s.Rerank.FitsText(t) })
	if len(texts) < 2 || texts[0] != keys+pending {
		return false
	}
	started := time.Now()
	s.mixedAsked = true
	scores, err := s.scoreTexts(texts, start, mixedNeuralDeadline-s.mixedSpent)
	s.mixedSpent += time.Since(started)
	return err == nil && slices.Max(scores[1:]) > scores[0]
}

// digitRunFormsWord：[start, cursor) 的音節接著一個以 pending 照順序組的注音開頭的音節，是詞庫裡的詞（直＋ㄅㄢ 值班、爸＋ㄅ 爸爸、答＋ㄢ 答案）；
// 還要再接音節才成詞的不算（戰＋ㄢ 只有 占岸路）。
func (s *Session) digitRunFormsWord(start int, pending string) bool {
	c, ok := s.mixedComposer(pending)
	if !ok || !s.keysInSyllableOrder(pending) {
		return false
	}
	syls, next := s.syls[start:s.cursor], c.String()
	return slices.ContainsFunc(s.model.Source().Prefixed(syls), func(e lexicon.Entry) bool {
		return !e.Correction && len(e.Reading) == len(syls)+1 && strings.HasPrefix(string(e.Reading[len(syls)]), next)
	})
}

// digitRunWords：音節 syls 接上 pending 照順序加各個聲調組成的音節，各自整串重新選字的結果。
func (s *Session) digitRunWords(syls []zhuyin.Syllable, pending string) []string {
	if !s.keysInSyllableOrder(pending) {
		return nil
	}
	dec := &decode.Decoder{Lex: s.model.Source(), Score: s.model}
	var words []string
	for _, tone := range []rune{zhuyin.Tone1, 'ˊ', 'ˇ', 'ˋ', '˙'} {
		done, ok := s.mixedReading(pending, tone)
		if !ok {
			continue
		}
		var text strings.Builder
		for _, g := range dec.Decode(input.Exact{}.Expand(append(slices.Clone(syls), done)), nil, false) {
			text.WriteString(g.Word)
		}
		if w := text.String(); w != "" && !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	return words
}

// afterLiteralNumber：游標前面緊接著照字面送出的數字寫法（3.、改回數字的 56），接著打的數字鍵照數字。
func (s *Session) afterLiteralNumber() bool {
	return strings.ContainsAny(s.literalNumberBefore(), "0123456789")
}
