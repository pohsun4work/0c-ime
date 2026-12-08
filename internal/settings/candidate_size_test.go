package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #396：「候選字大小」預設標準，舊設定檔沒有欄位時也是；三級可以存、讀回，讀不懂的值退回標準並保留原文。
func TestCandidateSizeDefaultsStandardAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if s, err := Load(path); err != nil || s.CandidateSize != SizeStandard {
		t.Fatalf("預設標準：%+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"selection":"statistical","candidate_layout":"grid","future":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || s.CandidateSize != SizeStandard || s.ReadOnly() {
		t.Fatalf("舊設定檔沒有這個欄位時是標準：%+v %v", s, err)
	}
	for _, size := range []string{SizeExtraLarge, SizeLarge, SizeStandard, SizeExtraLarge} {
		s, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set("candidate-size", size); err != nil {
			t.Fatal(err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		back, err := Load(path)
		if err != nil || back.CandidateSize != size || back.Selection != Statistical || back.CandidateLayout != "grid" {
			t.Fatalf("重新讀取：%+v %v", back, err)
		}
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), `"candidate_size": "`+size+`"`) || !strings.Contains(string(b), `"future": 42`) {
			t.Fatalf("settings.json：%s", b)
		}
	}
	for _, raw := range []string{`"huge"`, `32`, `true`} {
		if err := os.WriteFile(path, []byte(`{"schema":1,"candidate_size":`+raw+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(path)
		if err != nil || s.CandidateSize != SizeStandard {
			t.Fatalf("讀不懂的值 %s 退回標準：%+v %v", raw, s, err)
		}
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"candidate_size": `+raw) {
			t.Fatalf("讀不懂的原值應保留：%s", b)
		}
	}
	if s := Default(); s.Set("candidate-size", "32") == nil {
		t.Fatal("不認得的值應拒絕")
	}
}

// 字級：標準維持 0.2.16 以前寫死的 18（既有使用者看到的不變），特大到 32；不認得的值當標準。
func TestCandidateFontSizeLevels(t *testing.T) {
	want := map[string]int{SizeStandard: 18, SizeLarge: 24, SizeExtraLarge: 32, "": 18, "huge": 18}
	for size, pt := range want {
		if got := CandidateFontSize(size); got != pt {
			t.Errorf("%q：%d，應是 %d", size, got, pt)
		}
	}
	prev := 0
	for _, size := range CandidateSizes {
		if CandidateFontSize(size) <= prev {
			t.Fatalf("選項要由小到大：%v", CandidateSizes)
		}
		prev = CandidateFontSize(size)
	}
}

// 設定程式的這一項排在「選字排列」下面，選項名稱白話；health 帶設定的值給 0c-update 比較，帶字級給外殼放大候選窗。
func TestCandidateSizeItemAndHealth(t *testing.T) {
	s := Default()
	s.CandidateSize = SizeLarge
	items := s.Items()
	found := false
	for i, it := range items {
		if it.Key != "candidate-size" {
			continue
		}
		found = true
		labels := it.ValueLabels
		if it.Value != SizeLarge || it.Default != SizeStandard || it.Label != "候選字大小" || it.Disabled ||
			strings.Join(it.Values, ",") != "standard,large,extra-large" ||
			labels[SizeStandard] != "標準" || labels[SizeLarge] != "大" || labels[SizeExtraLarge] != "特大" ||
			len(it.Keywords) == 0 || items[i-1].Key != "candidate-layout" {
			t.Fatalf("項目：%+v（前一項 %s）", it, items[i-1].Key)
		}
	}
	if !found {
		t.Fatal("設定程式看不到候選字大小")
	}
	info := s.HealthInfo()
	if info["candidate_size"] != SizeLarge || info["candidate_font_size"] != "24" {
		t.Fatalf("health：%s %s", info["candidate_size"], info["candidate_font_size"])
	}
	if RunningValues(info)["candidate-size"] != SizeLarge {
		t.Fatalf("RunningValues：%v", RunningValues(info))
	}
}
