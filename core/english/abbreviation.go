package english

import "strings"

var abbreviations = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "pdf": true, "csv": true, "json": true,
	"exe": true, "dll": true, "html": true, "css": true, "sql": true, "ssl": true, "url": true, "vpn": true,
	"dns": true, "wifi": true, "npm": true, "cpu": true, "gpu": true, "ssd": true, "usb": true, "ios": true,
	"kpi": true, "ceo": true, "ms": true, "kb": true, "us": true, "rpm": true, "ok": true, "ip": true,
	"gg": true, "4k": true, "8k": true,
}

// Abbreviation 不分大小寫
func Abbreviation(t string) bool { return abbreviations[strings.ToLower(t)] }
