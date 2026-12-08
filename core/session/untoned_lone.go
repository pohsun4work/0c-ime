package session

import (
	"slices"
	"strings"

	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 單獨一個不打聲調的音節（#360）。
//
// 沒有前文時，解碼與候選都從句首算：P(w | 句首) 是系統的句首配對與詞頻的內插。系統的句首配對其實是語料的
// 「片段開頭」（語料在非漢字處切開），接在阿拉伯數字後面的字（年、月、日、號、億、萬）在那裡特別多：0.2.13 的資料包
// 「號」的句首配對是它詞頻的 3.4 倍，「好」只有 0.43 倍。打了聲調時是同一個聲調的字互相比，差距通常夠大、看不出來；
// 不打聲調時五個聲調最常用的字放在一起比，ㄏㄠ 就成了「號」在「好」前面、ㄧ 是「以」在「一」前面。
//
// 一段組字（標點、英數隔開的一段）只有一個音節、那個音節沒打聲調、又沒有任何前文時，這個字沒有別的線索：
// 句首不看系統的句首配對，只照詞頻（loneScorer）；單字再改用含詞內的字頻（#374）。解碼、候選、補全與神經評分的
// N-best 都經 configureDocumentContext 設定評分器，用的是同一套分數。組字條顯示的字還會看「以它開頭、學過的更長的詞」
// （尾端前綴，學過「號碼」的人單打 ㄏㄠ 是「號」加上補全），候選只列剛好一個字的詞；候選第一個一律是組字條上的字
// （session.go 的 shownFirst）。以下情形照舊，由語言模型決定：
//
//   - 這一段有兩個以上的音節（前後文在組字裡）。
//   - 有已確認的文件前文、接在字面數字或字面英文詞後面（configureDocumentContext 前面幾項）。
//   - 游標前是阿拉伯數字（#337）：句首配對偏向的正是這種位置，「3」後面的 ㄏㄠ 照舊是「號」。
//   - 打了聲調的音節（含打了聲調的簡拼 ㄏˋ）：解碼與分數不變。字頻會讓中英混打的「第2季」「漲3.21」變成「地」「長」。
//
// 沒打聲調的簡拼（ㄏ、ㄧ）也算。

// loneScorer 在句首不看系統語言模型的句首配對（personal.Model.UnigramProb）；其他前詞照原模型。
// 個人在句首的觀察照算：單獨打 ㄏㄠ 選過「號」的人，下次照樣是「號」。
//
// 句首的單字另外用含詞內的字頻（chars，personal.Model.CharUnigrams，#374）代替單字詞頻：單字詞頻是這個字
// 「不在任何已收的詞裡」的次數，不成詞的字（卅、人名用字）反而排在常用字（薩、民）前面。多字詞照原來的詞頻。
type loneScorer struct {
	*personal.Model
	chars personal.CharUnigrams
}

func (m *loneScorer) Prob(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.Prob(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramProbOf(left, w, u)
	}
	return m.Model.UnigramProb(left, w)
}

func (m *loneScorer) SystemProb(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.SystemProb(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramSystemProbOf(u)
	}
	return m.Model.UnigramSystemProb(w)
}

func (m *loneScorer) PriorMass(left, w string) float64 {
	if left != lm.BOS {
		return m.Model.PriorMass(left, w)
	}
	if u, ok := m.chars.Of(w); ok {
		return m.Model.UnigramPriorMassOf(left, u)
	}
	return m.Model.UnigramPriorMass(left, w)
}

func (m *loneScorer) HasContext(left string) bool {
	return left == lm.BOS || m.Model.HasContext(left)
}

// loneBases 是 start 那個單獨、沒打聲調的音節裡，單字要照字頻查的讀音（不帶聲調）：打的那一個。近音、鄰鍵修正換出來的音
// 不是打的音，不算。
//
// 簡拼分兩種：
//
//   - 打的注音本身就是完整音節（ㄨ*、ㄓ*、ㄧ*）：展開出來的音節（ㄨㄛ、ㄨㄟ……）用字頻，打的那個音節（ㄨ）照原來的
//     單字詞頻。展開成其他音節要付成本（input.AbbreviationCost），那個成本是照單字詞頻校準的；打的音節的字也換成
//     字頻（普遍高好幾倍）的話，整組會排到展開出來的常用字前面，ㄨ 的「我」「為」、ㄓ 的「這」、ㄧ 的「有」「要」
//     掉出候選的前幾格。這樣展開的字只會被別的展開的字超過，不會被打的音節的字超過。
//   - 只打聲母（ㄉ*，loneInitial）：整列照原來的單字詞頻，不用字頻。單打一個聲母要的多半是虛詞（跟、但、都、被），
//     它們幾乎都是單獨成詞，字頻會把常出現在詞裡的實詞（國、台、公）排到前面。
func (s *Session) loneBases(start int) []zhuyin.Syllable {
	if s.loneInitial(start) {
		return nil
	}
	typed := zhuyin.Syllable(s.syls[start].Text())
	var out []zhuyin.Syllable
	for _, h := range s.expand(s.syls)[start] {
		if !h.Untoned || h.Corrected || h.Width() != 1 {
			continue
		}
		b := h.Syl.Base()
		if h.Abbreviated && b == typed || slices.Contains(out, b) {
			continue
		}
		out = append(out, b)
	}
	return out
}

// loneInitial 回報 start 是不是只打聲母的簡拼音節（ㄉ*）：打的注音本身不是完整音節。
func (s *Session) loneInitial(start int) bool {
	y := s.syls[start]
	return y.Abbreviated() && !y.Base().Legal()
}

// toneOpen 回報音節 y 的聲調是不是完全沒打：沒打聲調的音節，或沒打聲調的簡拼（ㄏ*；ㄏ*ˋ 打了聲調，不算）。
func toneOpen(y zhuyin.Syllable) bool {
	return y.Untoned() && (!y.Abbreviated() || strings.HasSuffix(string(y), string(zhuyin.AbbrevMark)))
}

// loneSyllable 回報從 start 開始的那一段組字（到下一個字面文字為止）是不是只有一個音節，打沒打聲調都算。
// start 不是一段的開頭時回報 false。
func (s *Session) loneSyllable(start int) bool {
	if start < 0 || start >= len(s.syls) || s.literals[start] {
		return false
	}
	return !(start > 0 && !s.literals[start-1] || start+1 < len(s.syls) && !s.literals[start+1])
}

// loneUntoned 回報從 start 開始的那一段組字是不是只有一個音節、而且沒打聲調。
func (s *Session) loneUntoned(start int) bool {
	return s.loneSyllable(start) && toneOpen(s.syls[start])
}
