// Package proto 定義核心與平台外殼之間的訊息協定。
//
// 請求是語義事件；回應一律是完整快照，外殼不需要保存狀態。v0 以 JSON 編碼。
package proto

import "strings"

// Version 是協定版本。
const Version = 0

// 請求類型。
const (
	Context    = "context"    // On：確認最近提交的文件位置；ContextID 必須相符。false 清除前文
	Key        = "key"        // 桌面：實體按鍵，排列由核心解讀。Key 為單一字元或具名鍵
	Symbol     = "symbol"     // 觸控：直接送注音符號，不假造按鍵
	Backspace  = "backspace"  //
	Cursor     = "cursor"     // To：組字位置（每音節或字面符號各占一格）
	Candidates = "candidates" // 開啟候選；Length 可指定詞長，0 表示由核心決定
	Page       = "page"       // Index：頁碼
	Select     = "select"     // Index：候選的 ID
	Close      = "close"      // 關閉候選，保留組字
	Accept     = "accept"     // 接受 Tab 補全
	Complete   = "complete"   // Word：接受補全（觸控：候選列上的補全詞）；未打完的注音先不打聲調就完成，補全仍是 Word 才接受
	Commit     = "commit"     // 外殼替使用者結束組字（失焦、換輸入法等）：送出已組好的字，未打完的注音不送（#322）；帶 Word（觸控）時送出外殼畫面上的這句，解出來不同時照這串字重新斷詞，對不齊就不送（Handled false）；On：回報 CommitCaret（貼上）
	Cancel     = "cancel"     // 放棄組字，不學習
	Forget     = "forget"     // Word：撤銷與該詞有關的學習
	Fix        = "fix"        // To、Length、Word：把從 To 起 Length 個音節直接固定成 Word，不必先開候選（觸控從句首清單點詞）
	Literal    = "literal"    // Length、Word：把組字尾端最後 Length 個打的音節（原樣留下的注音算一個）連同未打完的注音換成字面文字 Word，不核對讀音；之後游標在這段文字後面時退格還原成原本的注音（觸控：點注音鍵拼出的英文字，APP#33）
	Predict    = "predict"    // 沒在組字時，列出已確認前文之後最可能接的詞（觸控的聯想詞）；以 select 送出
	Unlearn    = "unlearn"    // Word：撤銷與該詞有關的學習，不留 tombstone，之後照常可以再學（觸控：長按學過的候選）
	UndoLearn  = "undo_learn" // 還原上一次提交（或點聯想詞）學到的內容，不留 tombstone（觸控：送出後立刻退格）；只能還原一次
	Pause      = "pause"      // On：暫停／恢復學習
	Mode       = "mode"       // On：設定中英模式（true 為英文）；外殼重連後用它還原模式
	Toggle     = "toggle"     // 中英模式切換（單按 Shift）；Restore 見 Request
	Display    = "display"    // 外殼可呈現的欄數；1 表示原生直排。
	Wrap       = "wrap"       // Key：沒在組字、文件有反白時打的鍵；是會配對的開括號就回 Wrap，不改組字
)

// 輸入模式。
const (
	ModeZhuyin  = "zhuyin"
	ModeEnglish = "english"
)

// 具名鍵。
const (
	KeyEnter      = "Enter"
	KeyEscape     = "Escape"
	KeyBackspace  = "Backspace"
	KeyDelete     = "Delete"
	KeyTab        = "Tab"
	KeyShiftSpace = "ShiftSpace"
	KeyBackTab    = "BackTab" // Shift+Tab；組字中吃掉不動作
	KeyLeft       = "Left"
	KeyRight      = "Right"
	KeyUp         = "Up"
	KeyDown       = "Down"
	KeyPageDown   = "PageDown"
	KeyPageUp     = "PageUp"
	KeyHome       = "Home" // 組字中移到組字區最前；候選開啟時到第一個候選
	KeyEnd        = "End"  // 組字中移到組字區最後；候選開啟時到最後一個候選
	// 0.2.0（#123）：外殼只在引擎回報 vocab_keys=true 時送這些鍵；引擎沒有開放這些功能（Preview02 為零值）時回 handled=false。
	KeyShiftLeft      = "ShiftLeft"      // 組字中往左標示要加入詞庫的範圍
	KeyShiftRight     = "ShiftRight"     // 組字中往右標示
	KeyShiftDelete    = "ShiftDelete"    // 候選窗的反悔鍵：刪除自訂詞或忘記學到的詞
	KeyShiftBackspace = "ShiftBackspace" // 同上（Shift＋Backspace）
)

// Ctrl＋標點（#168）：中文模式按 Ctrl＋, 打「，」等全形標點。Key 為 CtrlPrefix 加上不按 Ctrl 時這一鍵產生的字元
// （Ctrl+Shift+/ 是 "Ctrl+?"、Ctrl+Shift+1 是 "Ctrl+!"）。外殼只在中文模式時
// 送這些鍵，其他 Ctrl 組合鍵照舊交給應用程式；引擎在設定關閉或英文模式時回 handled=false，外殼照一般快捷鍵處理
// （先送出組字再交給應用程式，#106）。
//
// #231 加了 Ctrl+Shift+; ( ) 的 "Ctrl+:"、"Ctrl+("、"Ctrl+)"。舊引擎不認得，外殼只在引擎的 ctrl_punctuation_keys
// （CtrlPunctKeys）列了這個字元時才送。
const (
	CtrlPrefix       = "Ctrl+"
	KeyCtrlComma     = "Ctrl+," // ，
	KeyCtrlPeriod    = "Ctrl+." // 。
	KeyCtrlQuote     = "Ctrl+'" // 、
	KeyCtrlSemicolon = "Ctrl+;" // ；
	KeyCtrlQuestion  = "Ctrl+?" // ？（Ctrl+Shift+/）
	KeyCtrlExclaim   = "Ctrl+!" // ！（Ctrl+Shift+1）
	// #231
	KeyCtrlColon      = "Ctrl+:" // ：（Ctrl+Shift+;）
	KeyCtrlParenLeft  = "Ctrl+(" // （（Ctrl+Shift+9）
	KeyCtrlParenRight = "Ctrl+)" // ）（Ctrl+Shift+0）

	KeyCtrlBracketLeft  = "Ctrl+[" // 「
	KeyCtrlBracketRight = "Ctrl+]" // 」
	KeyCtrlBraceLeft    = "Ctrl+{" // 【（Ctrl+Shift+[）
	KeyCtrlBraceRight   = "Ctrl+}" // 】（Ctrl+Shift+]）
	KeyCtrlLess         = "Ctrl+<" // 《（Ctrl+Shift+,）
	KeyCtrlGreater      = "Ctrl+>" // 》（Ctrl+Shift+.）
)

// CtrlPunctKeys 是引擎認得的 Ctrl＋標點鍵（去掉 CtrlPrefix 的字元），在 health 與 open 的 info 以 ctrl_punctuation_keys 回報。
const CtrlPunctKeys = ",.';?!:()[]{}<>"

// CtrlPunct 回傳 Ctrl＋標點鍵打出的全形標點；不是 CtrlPunctKeys 裡的鍵回傳 false。
func CtrlPunct(k string) (string, bool) {
	p, ok := map[string]string{KeyCtrlComma: "，", KeyCtrlPeriod: "。", KeyCtrlQuote: "、",
		KeyCtrlSemicolon: "；", KeyCtrlQuestion: "？", KeyCtrlExclaim: "！",
		KeyCtrlColon: "：", KeyCtrlParenLeft: "（", KeyCtrlParenRight: "）",
		KeyCtrlBracketLeft: "「", KeyCtrlBracketRight: "」", KeyCtrlBraceLeft: "【", KeyCtrlBraceRight: "】",
		KeyCtrlLess: "《", KeyCtrlGreater: "》"}[k]
	return p, ok
}

// KeypadPrefix 標示數字鍵盤（NumLock 開啟時的數字與 . + - * / =）：Key 為前綴加上該鍵產生的字元，
// 例如 "KP1"、"KP."。核心不把它當注音鍵；沒在組字時交還應用程式，由系統送出原本的字元。
const KeypadPrefix = "KP"

// KeypadChar 解出數字鍵盤按鍵產生的字元；不是數字鍵盤回傳 false。
func KeypadChar(k string) (rune, bool) {
	rest, ok := strings.CutPrefix(k, KeypadPrefix)
	if !ok {
		return 0, false
	}
	r := []rune(rest)
	if len(r) != 1 || r[0] < 0x21 || r[0] > 0x7e {
		return 0, false
	}
	return r[0], true
}

type Request struct {
	ContextEnabled bool   `json:"context_enabled,omitempty"` // 外殼具備文件位置確認能力
	ContextID      uint64 `json:"context_id,omitempty"`
	Type           string `json:"type"`
	Key            string `json:"key,omitempty"`
	Symbol         string `json:"symbol,omitempty"`
	Index          int    `json:"index,omitempty"`
	Length         int    `json:"length,omitempty"`
	To             int    `json:"to,omitempty"`
	Word           string `json:"word,omitempty"`
	On             bool   `json:"on,omitempty"`
	Private        bool   `json:"private,omitempty"` // 平台標示密碼／敏感欄位；本次組字不學習
	Columns        int    `json:"columns,omitempty"`
	// Restore 只用於 Toggle：外殼確認上一次切換之後沒有任何按鍵或其他操作（防誤觸的立即切回），
	// 核心才把上次切到英文時清掉的未打完注音放回。舊外殼不送，切回時不還原。
	Restore bool `json:"restore,omitempty"`
	// Near（觸控鍵盤，只用於 Symbol）：這次點按也可能是想按的鄰鍵，Cost 是比打到的鍵多出的負對數機率，
	// 由外殼依觸控位置的空間模型算出。核心在音節格放入換成鄰鍵的讀音，
	// 打的鍵接不上音節時也可改用鄰鍵；沒有 Near 時行為與沒有此功能時相同。
	Near []NearKey `json:"near,omitempty"`
	// DigitBefore（#337）：外殼讀到的游標前一個字是不是阿拉伯數字；nil 是外殼沒讀或讀不到。核心只在沒有組字時看，
	// 記成選字模型的一個位元（見 rerank.Request.DigitBefore），不記數字本身。外殼看不到英數模式的按鍵時才需要送
	// （Windows TSF 在開始組字的第一個按鍵讀）；其他外殼的英數按鍵都經過核心，由核心自己記。
	DigitBefore *bool `json:"digit_before,omitempty"`
}

// NearKey 是一次點按的鄰鍵假設。
type NearKey struct {
	Symbol string  `json:"symbol"`
	Cost   float64 `json:"cost"`
}

// 組字區分段的樣式。
const (
	StyleNormal    = "normal"
	StyleLocked    = "locked"    // 使用者選過；永不自動更改
	StyleCorrected = "corrected" // 輸入法自動修正了讀音；以低調樣式標示
	StylePartial   = "partial"   // 尾端：某個更長的詞的前綴
	StylePending   = "pending"   // 尚未完成的注音符號
	StyleMarked    = "marked"    // 組字中用 Shift＋←／→ 標示、要加入詞庫的範圍（#123）
)

type Segment struct {
	Text  string `json:"text"`
	Style string `json:"style"`
}

// CursorPos 同時以兩種單位給出游標在組字區文字中的位置，外殼不自行換算。
type CursorPos struct {
	Rune  int `json:"rune"`
	UTF16 int `json:"utf16"`
}

type CandidateItem struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	// Note 是低調的附註；模糊音近音候選為「近音 ㄓ ㄕˋ」（詞庫的對應讀音）。沒有附註時省略。
	Note string `json:"note,omitempty"`
	// Label 是候選的顯示原因，不參與排序；未知值可忽略。近音候選優先顯示 Note。
	Label string `json:"label,omitempty"`
	// Key 是這一項的選字鍵（#112），外殼照著畫成鍵標（1、q、;）。預設是 1–0；使用者可改成 1234qweras
	// 或 asdfghjkl;，這時數字 1–0 仍照位置選字。英文模式的自動補字候選只能按 Tab 接受，沒有 Key、不畫鍵標。
	// 舊核心沒有這個欄位：外殼退回依位置畫 1–0（英文模式不畫）。
	Key string `json:"key,omitempty"`
}

const (
	CandidateCommon   = "common"
	CandidateRelated  = "related"
	CandidatePersonal = "personal"
	// CandidateCorrected：這個候選的讀音是把某個按鍵換成鄰鍵才得到的（觸控的相鄰鍵容錯）。外殼把它排在
	// 打的音本身的候選後面，不當成一般候選的長短順序。
	CandidateCorrected = "corrected"
	// CandidateReading：這個候選是打的音本身照字面寫出來（單字清單結尾的原樣注音，例如 ㄏㄠˇ；拼音排列是拼音），
	// 不是字。選了照字面留在組字裡、不學習。手機外殼靠它排候選，不必自己猜「整個都是注音符號」（#361）；
	// 桌面外殼照舊把它當最後一項，不認得的標示略過。舊核心沒有這一項。
	CandidateReading = "reading"
)

type CandidateList struct {
	Items  []CandidateItem `json:"items"` // 目前這一頁
	Page   int             `json:"page"`
	Pages  int             `json:"pages"`
	Start  int             `json:"start"`  // 候選對應的組字起點
	Length int             `json:"length"` // 替換格數；0 表示插入符號或選取未完成注音
	// Highlight 是反白的候選在 Items 裡的索引；上下鍵移動、Enter 選取。外殼只照著畫。
	Highlight int    `json:"highlight"`
	Columns   int    `json:"columns,omitempty"` // 0/1: legacy vertical; 2..5: row-major grid; 9/10: one horizontal page.
	Kind      string `json:"kind,omitempty"`    // emoji / kaomoji; absent for ordinary candidates.
	Title     string `json:"title,omitempty"`
	// PageSize：每頁最多幾個候選；外殼照一整頁決定直排清單放游標上方還是下方。
	PageSize int `json:"page_size,omitempty"`
	// StepKeys：這是改字的候選，小寫 j／k 把要修改的字換到前一個／後一個字（#193）。外殼據此顯示「J K 換字」；
	// 舊核心沒有這個欄位，也沒有 j／k 換字。
	StepKeys bool `json:"step_keys,omitempty"`
}

// SuggestionEdit 描述按 Tab 後替換的組字範圍，位置單位是顯示字元（rune）；Text 同 suggestion。
type SuggestionEdit struct {
	Start  int    `json:"start"`
	Length int    `json:"length"`
	Text   string `json:"text"`
}

type Snapshot struct {
	FullWidth           bool            `json:"full_width,omitempty"`
	EnglishAutocomplete bool            `json:"english_autocomplete,omitempty"`
	EnglishPending      bool            `json:"english_pending,omitempty"` // 組字只有英文自動補字的這個字；接在保留的中文組字裡時是 false，照一般組字（#372）
	EnglishCanStart     bool            `json:"english_can_start,omitempty"`
	PersonalChanged     bool            `json:"personal_changed,omitempty"` // confirmed palette ordering changed; host may save.
	VocabChanged        bool            `json:"vocab_changed,omitempty"`    // 組字中加詞或反悔鍵改了自訂詞彙：宿主立即存 vocab.json（#123）
	Forgot              bool            `json:"forgot,omitempty"`           // 反悔鍵忘記了學到的詞：宿主同 Forget 請求盡快存檔
	ContextID           uint64          `json:"context_id,omitempty"`       // 本次提交可供外殼確認的代號；不是文件文字
	Revision            int             `json:"revision"`
	Handled             bool            `json:"handled"`              // false：外殼把原始按鍵交還應用程式
	Commit              string          `json:"commit,omitempty"`     // 至多一次
	Preedit             []Segment       `json:"preedit,omitempty"`    //
	Cursor              CursorPos       `json:"cursor"`               //
	Suggestion          string          `json:"suggestion,omitempty"` // 小視窗的 Tab 提示：按 Tab 後那段變成的樣子（另 → 另外、png → ㄕㄣ）
	SuggestionEdit      *SuggestionEdit `json:"suggestion_edit,omitempty"`
	Candidates          *CandidateList  `json:"candidates,omitempty"`   //
	Notices             []string        `json:"notices,omitempty"`      //
	Mode                string          `json:"mode"`                   // zhuyin 或 english
	CommitCaret         *int            `json:"commit_caret,omitempty"` // Commit 請求帶 On：組字區的游標在 Commit 裡的位置（UTF-16）
	Wrap                *WrapPair       `json:"wrap,omitempty"`
}

type WrapPair struct {
	Open  string `json:"open"`
	Close string `json:"close"`
}

// SetSuggestion 設定 Tab 提示：組字區從 start 起 length 個字元按 Tab 後換成 text。
func (s *Snapshot) SetSuggestion(start, length int, text string) {
	s.Suggestion = text
	s.SuggestionEdit = &SuggestionEdit{Start: start, Length: length, Text: text}
}

// SuggestedText 回傳按 Tab 接受後預覽的完整組字；無建議或範圍不合法時為空。
func (s Snapshot) SuggestedText() string {
	e, r := s.SuggestionEdit, []rune(s.Text())
	if s.Suggestion == "" || e == nil || e.Start < 0 || e.Length < 0 || e.Start > len(r) || e.Length > len(r)-e.Start {
		return ""
	}
	return string(r[:e.Start]) + e.Text + string(r[e.Start+e.Length:])
}

// Text 回傳組字區的完整文字。
func (s Snapshot) Text() string {
	out := ""
	for _, g := range s.Preedit {
		out += g.Text
	}
	return out
}
