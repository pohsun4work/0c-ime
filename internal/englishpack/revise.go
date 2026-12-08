package englishpack

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/0c-biggo/0c-ime/core/english"
)

//go:embed revise.tsv
var reviseTSV string

// Revise 回傳照 revise.tsv 增刪的詞頻字典（中英混打用）。編進執行檔、不改英文資料包。
func Revise(d *english.Dictionary) (*english.Dictionary, error) {
	var add, remove []string
	for _, line := range strings.Split(strings.TrimSuffix(reviseTSV, "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			panic(fmt.Sprintf("revise.tsv 欄位數不是 3：%q", line)) // 編進執行檔的檔案，壞了是建置錯誤
		}
		switch fields[1] {
		case "add":
			add = append(add, fields[0])
		case "remove":
			remove = append(remove, fields[0])
		default:
			panic(fmt.Sprintf("revise.tsv 處理不合法：%q", fields))
		}
	}
	return d.Revised(add, remove)
}
