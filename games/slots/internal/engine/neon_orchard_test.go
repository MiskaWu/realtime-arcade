package engine_test

import (
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

func loadNeon(tb testing.TB, fsys fs.FS) *engine.Title {
	tb.Helper()
	t, err := engine.Load(fsys, neon, registry(tb))
	if err != nil {
		tb.Fatalf("載入 %s：%v", neon, err)
	}
	return t
}

// neon-orchard §11.1：數學複核過的三個版本雜湊。資料檔抄錯，或標準文字的實作與 engine.md §3.6 不一致，都會在這裡失敗。
var neonHashes = map[string]string{
	"rtp96": "b5837e5a18a0422cb0177cf2cadc51e3e90da91401d1665de5ef8ed5a18088b5",
	"rtp94": "9fd8a3529d0e13b3870274b66f389a36b67a8ec50564e68b7316bef22ff8a98a",
	"rtp92": "8782c05eb901caeed5b29bee6b5180f99f8bf65163ea008a325f096c377ddb9a",
}

func TestNeonOrchardVersionHash(t *testing.T) {
	t.Parallel()
	tl := loadNeon(t, titles.FS)
	if len(tl.Versions) != len(neonHashes) {
		t.Fatalf("有 %d 個版本，應為 %d", len(tl.Versions), len(neonHashes))
	}
	want, err := os.ReadFile("testdata/neon-orchard-rtp96.txt") // §11.1 的標準文字全文
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range tl.Versions {
		if got := hex.EncodeToString(v.Hash[:]); got != neonHashes[v.ID] {
			t.Errorf("%s 的版本雜湊 %s，應為 %s", v.ID, got, neonHashes[v.ID])
		}
		if len(v.Canonical) != 1074 {
			t.Errorf("%s 的標準文字 %d 位元組，應為 1074", v.ID, len(v.Canonical))
		}
		if v.ID == "rtp96" && v.Canonical != string(want) {
			t.Errorf("標準文字與 §11.1 不同：\n%s", v.Canonical)
		}
	}
}

// 憲法第 3 條、驗收條件 B2：每個版本由機制算出的理論 RTP 精確等於宣告值（V12）。
func TestDeclaredRTPMatchesAnalytic(t *testing.T) {
	t.Parallel()
	tl := loadNeon(t, titles.FS)
	for id, want := range map[string]*big.Rat{"rtp96": big.NewRat(24, 25), "rtp94": big.NewRat(47, 50), "rtp92": big.NewRat(23, 25)} {
		v, ok := tl.Version(id)
		if !ok {
			t.Errorf("沒有版本 %s", id)
			continue
		}
		sum := new(big.Rat)
		for _, m := range tl.Mechanics {
			r, err := m.ExpectedReturn(v.Machine.Strips())
			if err != nil {
				t.Fatal(err)
			}
			sum.Add(sum, r)
		}
		if sum.Cmp(want) != 0 || v.RTP.Cmp(want) != 0 {
			t.Errorf("%s：理論值 %s、宣告值 %s，應為 %s", id, sum.RatString(), v.RTP.RatString(), want.RatString())
		}
	}
}

// engine.md §3.6：顯示名稱、註解、排版、線注選項不影響雜湊；會影響結果的欄位都影響；加新版本不改變既有版本。
func TestVersionHashCoverage(t *testing.T) {
	t.Parallel()
	hash := func(fsys fstest.MapFS, id string) string {
		v, ok := loadNeon(t, fsys).Version(id)
		if !ok {
			t.Fatalf("沒有版本 %s", id)
		}
		return hex.EncodeToString(v.Hash[:])
	}
	for _, tc := range []struct {
		name, file, old, new string
		same                 bool
	}{
		{"顯示名稱", "title.yaml", "name: 霓虹果園", "name: 別的名字", true},
		{"符號的顯示名稱", "title.yaml", "百搭星", "星", true},
		{"註解", "paytable.yaml", "pays:", "# 註解\npays:", true},
		{"排版", "title.yaml", "grid: {reels: 5, rows: 3}", "grid:\n  rows: 3\n  reels: 5", true},
		{"線注選項", "title.yaml", "[1, 2, 5, 10]", "[1, 20]", true},
		{"預設版本", "title.yaml", "default_version: rtp96", "default_version: rtp92", true},
		{"寫明倍數 0", "paytable.yaml", "CHERRY: {3:", "CHERRY: {2: 0, 3:", true},
		{
			"加一個版本", "title.yaml", "default_version:",
			"  - {id: rtp96b, reels: reels/rtp96.yaml, rtp: \"24/25\"}\ndefault_version:", true,
		},
		{"換線的順序", "lines.yaml", "[1, 1, 1, 1, 1]", "[1, 1, 0, 1, 1]", false},
		{"符號 id", "title.yaml", "id: MELON", "id: WATERMELON", false},
		{"輪帶的順序", "reels/rtp96.yaml", "B W 7 M L G P C", "B W 7 M L G C P", false},
	} {
		fsys := neonFS(t, neon)
		replace(t, fsys, neon+"/"+tc.file, tc.old, tc.new)
		if tc.name == "符號 id" { // 賠付表要一起改才載得進來
			replace(t, fsys, neon+"/paytable.yaml", "MELON", "WATERMELON")
		}
		if same := hash(fsys, "rtp96") == neonHashes["rtp96"]; same != tc.same {
			t.Errorf("%s：雜湊相同 = %v，應為 %v", tc.name, same, tc.same)
		}
	}
	// 只動 rtp96 的輪帶，另外兩版的雜湊不變。
	fsys := neonFS(t, neon)
	replace(t, fsys, neon+"/reels/rtp96.yaml", "B W 7 M L G P C", "B W 7 M L G C P")
	if hash(fsys, "rtp94") != neonHashes["rtp94"] || hash(fsys, "rtp92") != neonHashes["rtp92"] {
		t.Error("改 rtp96 的輪帶影響了別的版本的雜湊")
	}
}

// neon-orchard §6：每輪 30 格、符號數、相鄰不同（含頭尾）、每個視窗最多一個 Wild、三版的 Wild 與 7 在同一個索引、第 2–4 輪三版相同。
func TestNeonOrchardReels(t *testing.T) {
	t.Parallel()
	tl := loadNeon(t, titles.FS)
	counts := map[string][5][8]int{ // W 7 B M G P L C
		"rtp96": {{1, 2, 4, 4, 4, 4, 6, 5}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {2, 1, 4, 3, 3, 6, 6, 5}},
		"rtp94": {{1, 2, 3, 5, 5, 3, 6, 5}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {2, 1, 4, 2, 4, 5, 5, 7}},
		"rtp92": {{1, 2, 2, 5, 6, 4, 4, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {1, 2, 3, 3, 4, 5, 6, 6}, {2, 1, 3, 2, 4, 6, 4, 8}},
	}
	base := tl.Versions[0].Machine.Strips()
	for _, v := range tl.Versions {
		for reel, strip := range v.Machine.Strips() {
			if len(strip) != 30 {
				t.Fatalf("%s 第 %d 輪 %d 格，應為 30", v.ID, reel+1, len(strip))
			}
			var got [8]int
			for i, s := range strip {
				got[s]++
				if s == strip[(i+1)%30] {
					t.Errorf("%s 第 %d 輪的 %d 與下一格符號相同", v.ID, reel+1, i)
				}
				if special := s <= 1 || base[reel][i] <= 1; special && s != base[reel][i] { // 0 = WILD、1 = SEVEN
					t.Errorf("%s 第 %d 輪索引 %d 的 Wild 或 7 與 %s 不同位置", v.ID, reel+1, i, tl.Versions[0].ID)
				}
			}
			for i := range strip { // 視窗是連續 Rows 格（含頭尾相接）：每一個視窗裡 Wild 最多一個
				wilds := 0
				for k := range tl.Model.Rows {
					if strip[(i+k)%len(strip)] == 0 {
						wilds++
					}
				}
				if wilds > 1 {
					t.Errorf("%s 第 %d 輪從索引 %d 起的 %d 格有 %d 個 Wild", v.ID, reel+1, i, tl.Model.Rows, wilds)
				}
			}
			if got != counts[v.ID][reel] {
				t.Errorf("%s 第 %d 輪的符號數 %v，應為 %v", v.ID, reel+1, got, counts[v.ID][reel])
			}
			if reel >= 1 && reel <= 3 && !slices.Equal(strip, base[reel]) {
				t.Errorf("%s 第 %d 輪與 %s 不同", v.ID, reel+1, tl.Versions[0].ID)
			}
		}
	}
	covered := make(map[int]bool)
	canonical := tl.Mechanics[0].Info().Canonical
	_, spec, _ := strings.Cut(canonical, "lines=")
	for _, line := range strings.Split(spec, "/") {
		for reel, row := range strings.Split(line, ",") {
			covered[reel*tl.Model.Rows+int(row[0]-'0')] = true
		}
	}
	if len(covered) != tl.Model.Reels*tl.Model.Rows || tl.Mechanics[0].Info().Units != 10 {
		t.Errorf("10 條線應經過每一個盤面位置，只經過 %d 格", len(covered))
	}
}

// 規章：引擎內沒有依款式或版本 id 的分支。非測試檔的字串常數不得出現任何一款的款式 id、版本 id 或符號 id。
func TestNoTitleSpecificCode(t *testing.T) {
	t.Parallel()
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	banned := make(map[string]string)
	for _, tl := range cat.Titles() {
		banned[tl.Model.ID] = "款式 id"
		for _, v := range tl.Versions {
			banned[v.ID] = "版本 id"
		}
		for _, s := range tl.Model.Symbols {
			banned[s.ID] = "符號 id"
		}
	}
	files := 0
	err = filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				for id, what := range banned {
					if containsWord(lit.Value, id) {
						t.Errorf("%s：字串 %s 含有%s %s；款式的差異只能來自資料與機制參數", fset.Position(lit.Pos()), lit.Value, what, id)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 5 || len(banned) < 10 {
		t.Fatalf("只掃了 %d 個檔、%d 個 id，檢查本身可能壞了", files, len(banned))
	}
}

// containsWord：s 裡有沒有完整的 id（前後不是英數字、底線或連字號）。只比子字串會把 SESSION_REPLACED 當成含有符號 ACE。
func containsWord(s, id string) bool {
	return regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(id) + `($|[^A-Za-z0-9_-])`).MatchString(s)
}

// containsWord 要抓得到完整的 id，也不能把較長的詞裡的片段當成 id。
func TestContainsWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s, id string
		want  bool
	}{
		{`"ACE"`, "ACE", true},
		{`"pay=ACE,3"`, "ACE", true},
		{`"neon-quarry"`, "neon-quarry", true},
		{`"/slots/?title=neon-quarry&x=1"`, "neon-quarry", true},
		{`"SESSION_REPLACED"`, "ACE", false},
		{`"TRACE"`, "ACE", false},
		{`"neon-quarry-2"`, "neon-quarry", false},
		{`"xrtp96"`, "rtp96", false},
	} {
		if got := containsWord(tc.s, tc.id); got != tc.want {
			t.Errorf("containsWord(%s, %q) = %v，應為 %v", tc.s, tc.id, got, tc.want)
		}
	}
}

// 沒指定款式時用的是第一款「霓虹果園」，而且寫明在 titles.Default：款式照 id 排序，第三款 neon-geode 排在它前面，
// 取排第一的會讓演練與 bot 悄悄換款（總押注從 10 倍變 25 倍線注）。
func TestDefaultTitleIsOrchard(t *testing.T) {
	t.Parallel()
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	if titles.Default != "neon-orchard" {
		t.Errorf("預設款式是 %s，應為第一款 neon-orchard（前端 pickTitle 也預設它）", titles.Default)
	}
	if _, ok := cat.Title(titles.Default); !ok {
		t.Errorf("內建的款式資料沒有預設款式 %s", titles.Default)
	}
}
