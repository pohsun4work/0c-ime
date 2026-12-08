package settings

// keywords 是設定程式搜尋用的關鍵字（Item.Keywords，#363）：使用者找這一項時會打、但名稱、說明、選項名稱與
// 選項提示裡都沒有的詞（同義詞、別的輸入法的叫法、相關的鍵名）。已經寫在那些文字裡的詞不必列，搜尋本來就找得到。
// 每項 0–6 個、每個不超過 8 個字；規則由 TestKeywords* 把關。
func keywords(key string) []string {
	switch key {
	case "selection":
		return []string{"AI", "智慧"}
	case "punctuation":
		return []string{"自動標點", "逗號", "句號", "AI"}
	case "document-context":
		return []string{"上下文", "前後文", "語境"}
	case "english-autocomplete":
		return []string{"自動完成", "補完", "聯想"}
	case "toggle-key":
		return []string{"中文", "快速鍵", "熱鍵"}
	case "start-mode":
		return []string{"預設", "中文", "啟動"}
	case "mode-memory":
		return []string{"記憶", "全域", "中文"}
	case "esc-clear":
		return []string{"取消", "Escape", "刪除"}
	case "candidate-cursor":
		return []string{"選字", "前面", "後面"}
	case "advance-after-select":
		return []string{"候選", "移動"}
	case "candidate-size": // #396：家人眼力不好想放大候選字
		return []string{"字體", "字型", "字級", "看不清楚", "老花眼", "Font"}
	case "candidate-layout":
		return []string{"候選窗", "直式", "橫式", "垂直", "水平"}
	case "selection-keys":
		return []string{"候選鍵", "asdf", "qwer"}
	case "shift-tap-ms":
		return []string{"中英切換", "延遲", "靈敏度", "誤觸"}
	case "personal-learning":
		return []string{"記憶", "隱私", "不學習", "個人化"}
	// 四組模糊音在設定程式合成一個開關，關鍵字也合在一起顯示。
	case "fuzzy-z-zh":
		return []string{"捲舌", "ㄓㄗ"}
	case "fuzzy-c-ch":
		return []string{"捲舌", "ㄔㄘ"}
	case "fuzzy-s-sh":
		return []string{"捲舌", "ㄕㄙ"}
	case "fuzzy-en-eng":
		return []string{"鼻音", "ㄣㄥ"}
	case "shift-space":
		return []string{"Space", "空格"}
	case "candidate-space":
		return []string{"Space", "空格", "翻頁"}
	case "candidate-enter":
		return []string{"Return"}
	case "shift-delete":
		return []string{"刪除"}
	case "candidate-navigation":
		return []string{"箭頭鍵", "上下左右"}
	}
	return nil
}
