package session

import (
	"slices"
	"testing"

	"github.com/0c-biggo/0c-ime/core/english"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func listSession() *Session {
	lex, sys := lexicon.NewMem(), lm.NewMem()
	for _, e := range []struct {
		w, r string
		p    float64
	}{
		{"西", "ㄒㄧ", 1e-3}, {"希", "ㄒㄧ", 5e-4}, {"但", "ㄉㄢˋ", 1e-3}, {"蛋", "ㄉㄢˋ", 5e-4}, {"詩", "ㄕ", 1e-3},
		{"我", "ㄨㄛˇ", 1e-2}, {"是", "ㄕˋ", 1e-2}, {"事", "ㄕˋ", 5e-3}, {"試", "ㄕˋ", 4e-3}, {"視", "ㄕˋ", 3e-3},
		{"室", "ㄕˋ", 2e-3}, {"式", "ㄕˋ", 1e-3},
	} {
		lex.Add(lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: 1})
		sys.SetUni(e.w, e.p)
	}
	s := New(personal.NewModel(lex, sys))
	var words []english.Word
	for _, w := range []string{"uv", "uveitis", "vu", "vue", "run", "read"} {
		words = append(words, english.Word{Text: w, Weight: 65})
	}
	s.English = english.New(words)
	return s
}

// 英數的清單：畫面上的 → 同開頭的英文詞 → 組得出的中文（反過來打的排正、重複的鍵合併、數字照官方組字）→ 注音。
func TestDownEnglishListWordsThenChinese(t *testing.T) {
	for _, tc := range []struct {
		keys string
		want []string
	}{
		{"uv{Right}", []string{"uv", "uveitis", "西", "希", "ㄒㄧ"}},
		{"2024", []string{"2024", "但", "蛋", "ㄉㄢˋ"}},
		{"gg ", []string{"gg", "詩", "ㄕ"}},
		{"r ", []string{"r", "read", "run", "ㄐ"}}, // 最後是英數後的空白：開前一個
	} {
		s := listSession()
		for _, k := range tokensOf(tc.keys) {
			key(s, k)
		}
		key(s, proto.KeyDown)
		if s.cand == nil {
			t.Errorf("%q ↓ 沒開清單", tc.keys)
			continue
		}
		if got := texts(allItems(s)); !slices.Equal(got, tc.want) {
			t.Errorf("%q ↓：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// 注音的清單：畫面上的注音 → 原按鍵 → 原按鍵開頭的英文詞，不列中文字。
func TestDownZhuyinListKeysThenWords(t *testing.T) {
	for _, tc := range []struct {
		keys string
		want []string
	}{
		{"vu", []string{"ㄒㄧ", "vu", "vue"}},
		{"uv", []string{"ㄒㄧ", "uv", "uveitis"}},
	} {
		s := listSession()
		mixedType(s, tc.keys)
		key(s, proto.KeyDown)
		if got := texts(allItems(s)); !slices.Equal(got, tc.want) {
			t.Errorf("%q ↓：%q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// 選英數清單裡的英文詞：換掉英數，後面的空白照留。
func TestDownEnglishListPicksWord(t *testing.T) {
	s := listSession()
	mixedType(s, "r ")
	key(s, proto.KeyDown)
	pickText(t, s, "run")
	if commit := key(s, proto.KeyEnter).Commit; commit != "run " {
		t.Errorf("選 run 送出 %q", commit)
	}
}

// ↑ 只在畫面上的字和後面 3 個候選之間輪換；換的字固定（後面打的字不改），但不當成手選學。
func TestUpCyclesFourAndDoesNotLearn(t *testing.T) {
	s := listSession()
	symbolSyl(s, "ㄕˋ")
	if got := ups(t, s, 5); !slices.Equal(got, []string{"事", "試", "視", "是", "事"}) {
		t.Fatalf("ㄕˋ ↑：%q", got)
	}
	if l := s.locks[0]; l.Word != "事" || !l.Cycled {
		t.Fatalf("↑ 換的字要固定：%+v", s.locks)
	}
	if len(s.rejected) != 0 {
		t.Fatalf("↑ 不記被換掉的字：%+v", s.rejected)
	}
	if commit := key(s, proto.KeyEnter).Commit; commit != "事" {
		t.Fatalf("送出 %q", commit)
	}
	if s.model.PickedSingle(zhuyin.Syllable("ㄕˋ"), "事") {
		t.Fatal("↑ 換的字不學成手選")
	}
}

func tokensOf(keys string) []string {
	var out []string
	for keys != "" {
		if keys[0] == '{' {
			end := 1
			for keys[end] != '}' {
				end++
			}
			out = append(out, keys[1:end])
			keys = keys[end+1:]
			continue
		}
		out = append(out, keys[:1])
		keys = keys[1:]
	}
	return out
}
