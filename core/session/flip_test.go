package session

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// P8 ↓ 翻邊：神經判成中文的字，同一串按鍵的另一種切法排第二，選了照那樣切；切出來的字再按 ↓ 翻得回去。
func TestDownJudgedCharOffersOtherSplit(t *testing.T) {
	s := splitSession(map[string]float64{"斷": 0, "2萬": -10}, nil)
	mixedType(s, "ji32j04")
	if got := downItems(key(s, proto.KeyDown)); len(got) < 2 || got[0] != "斷" || got[1] != "2萬" {
		t.Fatalf("我斷 的 斷 按 ↓：%q，要 斷、2萬…", got)
	}
	s.Handle(proto.Request{Type: proto.Select, Index: 1})
	if got := downItems(key(s, proto.KeyDown)); len(got) < 2 || got[0] != "2萬" || got[1] != "斷" {
		t.Fatalf("選 2萬 之後 ↓ 開整段：%q，要 2萬、斷…", got)
	}
	s.Handle(proto.Request{Type: proto.Select, Index: 1})
	if commit := key(s, proto.KeyEnter).Commit; commit != "我斷" {
		t.Errorf("翻回 斷 後送出 %q", commit)
	}
}

// 神經判成中文、沒有其他切法的字（a趴 的 趴），原按鍵排最後；被切出去的字母照舊（a 的 ㄇ）。
func TestDownJudgedCharKeysLast(t *testing.T) {
	s := splitSession(map[string]float64{}, nil)
	mixedType(s, "ji3aq8 ")
	key(s, proto.KeyDown)
	if got := texts(allItems(s)); len(got) < 3 || got[0] != "趴" || got[len(got)-2] != "ㄆㄚ" || got[len(got)-1] != "q8 " {
		t.Fatalf("我a趴 的 趴 按 ↓：%q，要 趴…ㄆㄚ、q8", got)
	}
	key(s, proto.KeyEscape)
	key(s, proto.KeyLeft)
	key(s, proto.KeyLeft)
	if got := downItems(key(s, proto.KeyDown)); !slices.Equal(got, []string{"a", "as", "ㄇ"}) {
		t.Errorf("我a趴 的 a 按 ↓：%q，要 a、as、ㄇ", got)
	}
}

// 判成英文、照字面留下的英數（go up 的 up）：↓ 列出同開頭的英文詞、規則組得出的字與注音，空白當一聲用掉；
// 第一項是英數本身，選了不動；選英文詞只換掉英數，空白照留。
func TestDownEnglishRunOffersChinese(t *testing.T) {
	for _, tc := range []struct {
		pick int
		want string
	}{{0, "go up "}, {1, "go upon "}, {2, "go 音"}, {4, "go ㄧㄣ"}} {
		s := splitSession(map[string]float64{"up": 0, "音": -10, "go": 0}, nil)
		mixedType(s, "go up ")
		got := downItems(key(s, proto.KeyDown))
		if !slices.Equal(got, []string{"up", "upon", "音", "因", "ㄧㄣ"}) {
			t.Fatalf("go up␣ 按 ↓：%q，要 up、upon、音、因、ㄧㄣ", got)
		}
		s.Handle(proto.Request{Type: proto.Select, Index: tc.pick})
		if commit := key(s, proto.KeyEnter).Commit; commit != tc.want {
			t.Errorf("選第 %d 個送出 %q，要 %q", tc.pick, commit, tc.want)
		}
	}
}

// 組不出一個音節的英數（hello）不開英數翻邊；o 的清單只有自己一個，↓ 不開、畫面不變。
func TestDownEnglishRunWithoutReading(t *testing.T) {
	s := splitSession(nil, nil)
	mixedType(s, "hello")
	key(s, proto.KeyLeft) // 定案、游標移到 o 前面
	if snap := key(s, proto.KeyDown); s.cand != nil || snap.Text() != "hello" {
		t.Fatalf("hello 的 o 按 ↓：%q %+v，要不開", snap.Text(), s.cand)
	}
}

// 問不到神經時不翻邊：規則出的字照舊，清單裡沒有切法。
func TestDownJudgedNeedsNeural(t *testing.T) {
	s := splitSession(nil, nil)
	mixedType(s, "ji32j04")
	if got := downItems(key(s, proto.KeyDown)); len(got) == 0 || got[0] != "斷" || slices.Contains(got, "2萬") {
		t.Errorf("沒有評分器時 ↓ 不列切法：%q", got)
	}
}

// 全形時混打照常：全形的英數一樣列得出組得出的字，選了連全形空白一起換掉。
func TestDownEnglishRunFullWidth(t *testing.T) {
	s := splitSession(map[string]float64{"up": 0, "音": -10, "go": 0}, nil)
	s.fullWidth = true
	mixedType(s, "go up ")
	if got := downItems(key(s, proto.KeyDown)); !slices.Equal(got, []string{"ｕｐ", "ｕｐｏｎ", "音", "因", "ㄧㄣ"}) {
		t.Fatalf("全形 go up␣ 按 ↓：%q", got)
	}
	s.Handle(proto.Request{Type: proto.Select, Index: 2})
	if commit := key(s, proto.KeyEnter).Commit; commit != "ｇｏ　音" {
		t.Errorf("選 音 送出 %q", commit)
	}
}

// 數字連中文開整段（修改「2萬」）：句尾、前方模式在 萬 後面、後方模式在 2 前面都直接開，Tab 換到游標旁的那個字（萬、2）再換回來；
// 2|萬 兩種模式都不包 2，Tab 換不到別的清單，標題不寫 Tab 切換詞長。
func TestDownFlipSpan(t *testing.T) {
	scores := map[string]float64{"2萬": 0, "段": -5, "斷": -10}
	title := func(w string) string { return "修改「" + w + "」 · Tab 切換詞長" }
	for _, tc := range []struct {
		name   string
		keys   string
		before bool
		lefts  int
		char   string // Tab 換到的字；空字串是不開整段、Tab 不動
	}{
		{"萬|", "ji32j04", false, 0, "萬"},
		{"前方 萬|", "ji32j04", true, 0, "萬"},
		{"前方 萬|我", "ji32j04ji3", true, 1, "萬"},
		{"|2萬", "ji32j04", false, 2, "2"},
		{"後方 2|萬", "ji32j04", false, 1, ""},
		{"前方 2|萬", "ji32j04", true, 1, ""},
	} {
		s := splitSession(scores, nil)
		s.CandidateBeforeCursor = tc.before
		mixedType(s, tc.keys)
		for range tc.lefts {
			key(s, proto.KeyLeft)
		}
		snap := key(s, proto.KeyDown)
		if tc.char == "" {
			if got := downItems(snap); len(got) == 0 || got[0] == "2萬" || strings.Contains(snap.Candidates.Title, "Tab") {
				t.Errorf("%s ↓ 不該開整段、不寫 Tab：%q %q", tc.name, snap.Candidates.Title, got)
			}
			continue
		}
		want := []string{"2萬", "段", "斷", "2j04", "ㄉㄨㄢˋ"}
		if tc.keys != "ji32j04" {
			want = []string{"2萬", "斷", "段", "2j04", "ㄉㄨㄢˋ"} // 後面有 我，斷 段 照前後文排
		}
		if got := downItems(snap); !slices.Equal(got, want) || snap.Candidates.Title != title("2萬") {
			t.Fatalf("%s ↓：%q %q", tc.name, snap.Candidates.Title, got)
		}
		if got := downItems(key(s, proto.KeyTab)); len(got) == 0 || got[0] != tc.char {
			t.Errorf("%s ↓ Tab 要換到 %s：%q", tc.name, tc.char, got)
		}
		if got := downItems(key(s, proto.KeyTab)); len(got) == 0 || got[0] != "2萬" {
			t.Errorf("%s ↓ Tab Tab 要回到 2萬：%q", tc.name, got)
		}
	}
	s := splitSession(scores, nil)
	mixedType(s, "ji32j04")
	key(s, proto.KeyDown)
	s.Handle(proto.Request{Type: proto.Select, Index: 1})
	if got := downItems(key(s, proto.KeyDown)); len(got) < 2 || got[0] != "段" || got[1] != "2萬" {
		t.Errorf("選 段 之後 ↓：%q，要 段、2萬…", got)
	}
	key(s, proto.KeyEscape)
	if commit := key(s, proto.KeyEnter).Commit; commit != "我段" {
		t.Errorf("選 段 送出 %q", commit)
	}

	s = splitSession(scores, nil)
	mixedType(s, "ji32j04")
	snap := key(s, proto.KeyDown)
	if raw := snap.Candidates.Items[3]; raw.Text != "2j04" || raw.Note != "原始按鍵" {
		t.Fatalf("2萬 清單的原按鍵：%+v", raw)
	}
	s.Handle(proto.Request{Type: proto.Select, Index: snap.Candidates.Items[3].ID})
	if commit := key(s, proto.KeyEnter).Commit; commit != "我2j04" {
		t.Errorf("選原按鍵送出 %q", commit)
	}
}

// 市值|12萬：↓ 直接開 修改「12萬」，Tab 換到 1 自己的清單（1、ㄅ）；市值1|2萬 開從 2 開始的 修改「2萬」，Tab 換到 2、ㄉ。
func TestDownLiteralPrefixOpensSpan(t *testing.T) {
	for _, tc := range []struct {
		lefts       int
		span, chars []string
		pick        string
	}{
		{3, []string{"12萬", "1段", "1斷"}, []string{"1", "ㄅ"}, "我12萬"},
		{2, []string{"2萬", "斷", "段"}, []string{"2", "ㄉ"}, "我12萬"},
	} {
		s := splitSession(map[string]float64{"12萬": 0, "1段": -5, "1斷": -10}, nil)
		mixedType(s, "ji312j04")
		for range tc.lefts {
			key(s, proto.KeyLeft)
		}
		snap := key(s, proto.KeyDown)
		if got := downItems(snap); len(got) < 3 || !slices.Equal(got[:3], tc.span) {
			t.Fatalf("%d 次 ← ↓：%q %q，要 %q", tc.lefts, snap.Candidates.Title, got, tc.span)
		}
		if got := downItems(key(s, proto.KeyTab)); !slices.Equal(got, tc.chars) {
			t.Errorf("%d 次 ← ↓ Tab：%q，要 %q", tc.lefts, got, tc.chars)
		}
		key(s, proto.KeyTab)
		if snap := s.Handle(proto.Request{Type: proto.Select, Index: 0}); snap.Text() != tc.pick {
			t.Errorf("選第一個不動：%q", snap.Text())
		}
	}
}

func TestTabSkipsLengthWithOnlyRawKeys(t *testing.T) {
	s := splitSession(map[string]float64{"2萬": 0, "段": -5}, nil)
	mixedType(s, "ji32j04ji3")
	key(s, proto.KeyLeft)
	key(s, proto.KeyLeft)
	key(s, proto.KeyDown)
	if got := downItems(key(s, proto.KeyTab)); s.cand == nil || s.cand.length != 1 || len(got) == 0 || got[0] != "萬" {
		t.Errorf("我2|萬我 ↓ Tab：%q，不該開只有 j04ji3 的清單", got)
	}
}

// 前段不是照字面切出去的（斷 是整串 2j04）：沒有同一串按鍵的清單，↓ 開 斷、Tab 不動。
func TestDownFlipSpanOnlyWithLiteralPrefix(t *testing.T) {
	s := splitSession(map[string]float64{"斷": 0, "2萬": -10}, nil)
	mixedType(s, "ji32j04")
	if snap := key(s, proto.KeyDown); snap.Candidates.Title != "修改「斷」" {
		t.Errorf("斷 ↓ 不該有同一串按鍵的清單：%q %q", snap.Candidates.Title, downItems(snap))
	}
}

// 2萬 刪掉萬再打：沒選過的 2 跟新打的接成同一串重判，同第一次打字，↓ Tab 照樣換得到「2萬」；
// 游標在 2 和萬中間打的字不接，刪掉它 2 也不收回；2␣ 已經結算，不留待定按鍵。
func TestRetypeJoinsRunPrefix(t *testing.T) {
	scores := map[string]float64{"2萬": 0, "段": -5}
	s := splitSession(scores, nil)
	mixedType(s, "ji32j04")
	if key(s, proto.KeyBackspace); s.mixed.raw != "2" {
		t.Fatalf("刪掉萬之後 2 要回到待定按鍵：%q", s.mixed.raw)
	}
	mixedType(s, "j04")
	key(s, proto.KeyLeft)
	key(s, proto.KeyLeft)
	if snap := key(s, proto.KeyDown); snap.Candidates.Title != "修改「2萬」 · Tab 切換詞長" {
		t.Errorf("再打 j04 之後 2 ↓：%q %q", snap.Candidates.Title, downItems(snap))
	}

	s = splitSession(scores, nil)
	mixedType(s, "ji32j04")
	key(s, proto.KeyLeft)
	mixedType(s, "j04")
	if snap := key(s, proto.KeyBackspace); snap.Text() != "我2萬" || s.mixed.raw != "" || len(s.pendingLiterals) != 0 {
		t.Errorf("2|萬 打 j04 再退格：%q 待定 %q %v", snap.Text(), s.mixed.raw, s.pendingLiterals)
	}

	s = splitSession(scores, nil)
	if mixedType(s, "ji32 "); len(s.pendingLiterals) != 0 {
		t.Errorf("2␣ 不該留待定按鍵：%+v", s.pendingLiterals)
	}
}

// 改組字區的清單一律同一種（P8）：標題是畫面上的樣子，第一個是它，中文字、英文字接著，照順序打的原按鍵、注音排最後；
// 只有自己一個的清單 ↓ 不開。
func TestDownListsShownFirstZhuyinLast(t *testing.T) {
	s := splitSession(nil, nil)
	mixedType(s, "ji3a")
	snap := key(s, proto.KeyDown)
	if got := downItems(snap); !slices.Equal(got, []string{"a", "as", "ㄇ"}) || snap.Candidates.Title != "修改「a」" {
		t.Fatalf("待定的 a 按 ↓：%q %q，要 修改「a」：a、as、ㄇ", snap.Candidates.Title, got)
	}
	if snap := s.Handle(proto.Request{Type: proto.Select, Index: 0}); snap.Text() != "我a" {
		t.Fatalf("選第一個不動：%q", snap.Text())
	}

	// 打的注音只換得回原按鍵，不列整組注音符號。
	s = splitSession(nil, nil)
	mixedType(s, "ji32")
	snap = key(s, proto.KeyDown)
	if got := downItems(snap); !slices.Equal(got, []string{"ㄉ", "2"}) || snap.Candidates.Title != "修改「ㄉ」" {
		t.Fatalf("待定的 2 按 ↓：%q %q", snap.Candidates.Title, got)
	}
	pickText(t, s, "ㄉ")
	key(s, "Ctrl+,")
	key(s, proto.KeyLeft)
	key(s, proto.KeyLeft)
	snap = key(s, proto.KeyDown)
	if got := downItems(snap); !slices.Equal(got, []string{"ㄉ", "2"}) || snap.Candidates.Title != "修改「ㄉ」" {
		t.Fatalf("選成的 ㄉ 按 ↓：%q %q，要 修改「ㄉ」：ㄉ、2", snap.Candidates.Title, got)
	}
	if snap := s.Handle(proto.Request{Type: proto.Select, Index: 1}); snap.Text() != "我2，" {
		t.Fatalf("選回 2：%q", snap.Text())
	}
	// 不是打的注音（符號清單插入的）照舊列整組注音符號。
	s = splitSession(nil, nil)
	s.insertLiteral("ㄅ")
	s.cursor = 0
	if got := downItems(key(s, proto.KeyDown)); len(got) < 3 || got[0] != "ㄅ" || got[1] == "1" {
		t.Fatalf("插入的 ㄅ 按 ↓：%q，要整組注音符號", got)
	}

	// 標點也有標題；空白只有自己一個，↓ 不開。
	s = splitSession(nil, nil)
	mixedType(s, "ji3")
	if snap := key(s, "Ctrl+,"); snap.Text() != "我，" {
		t.Fatalf("fixture：%q", snap.Text())
	}
	if snap := key(s, proto.KeyDown); snap.Candidates == nil || snap.Candidates.Title != "修改「，」" {
		t.Fatalf("， 按 ↓：%+v", snap.Candidates)
	}
	key(s, proto.KeyEscape)
	key(s, " ")
	if snap := key(s, proto.KeyDown); snap.Candidates != nil || snap.Text() != "我， " {
		t.Fatalf("空白按 ↓ 不開：%q %+v", snap.Text(), snap.Candidates)
	}
}
