package engine_test

import (
	"errors"
	"io/fs"
	"math/big"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/lines"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const neon = "neon-orchard"

// stub 是測試用的機制：角色與宣告都可以指定，什麼都不贏。
type stub struct {
	id   string
	kind mech.Kind
	info mech.Info
}

func (s stub) ID() string                                             { return s.id }
func (s stub) Kind() mech.Kind                                        { return s.kind }
func (s stub) Compile(*sim.Title, mech.Params) (mech.Compiled, error) { return s, nil }
func (s stub) Info() mech.Info                                        { return s.info }
func (s stub) Apply(*sim.Spin) error                                  { return nil }
func (s stub) ExpectedReturn([][]sim.Symbol) (*big.Rat, error)        { return new(big.Rat), nil }

func registry(tb testing.TB, extra ...mech.Mechanic) *engine.Registry {
	tb.Helper()
	r, err := engine.NewRegistry(append(mechset.All(), extra...)...)
	if err != nil {
		tb.Fatalf("NewRegistry: %v", err)
	}
	return r
}

// neonFS 是第一款資料的可改副本，放在目錄 dir 底下。
func neonFS(tb testing.TB, dir string) fstest.MapFS {
	tb.Helper()
	out := fstest.MapFS{}
	sub, err := fs.Sub(titles.FS, neon)
	if err != nil {
		tb.Fatal(err)
	}
	err = fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(sub, path)
		out[dir+"/"+path] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		tb.Fatal(err)
	}
	return out
}

// replace 把檔案裡的 from 換成 to（每一處）；找不到 from 就是測試寫錯了。
func replace(tb testing.TB, fsys fstest.MapFS, file, from, to string) {
	tb.Helper()
	f, ok := fsys[file]
	if !ok || !strings.Contains(string(f.Data), from) {
		tb.Fatalf("測試寫錯了：%s 裡沒有 %q", file, from)
	}
	f.Data = []byte(strings.ReplaceAll(string(f.Data), from, to))
}

// engine.md §4：每一條結構規則至少一個反例。一列只改一處，其他都是合規的第一款資料。
func TestStructureRules(t *testing.T) {
	t.Parallel()
	const (
		title, pay, line, reels = "title.yaml", "paytable.yaml", "lines.yaml", "reels/rtp96.yaml"
		reel1                   = "B W 7 M L G P C L B M C G P L C B 7 M L G P C L B M G P L C"
		mechanics               = "  - id: lines\n    params: {min_count: 3, lines_file: lines.yaml}\n"
		versions                = `  - {id: rtp96, reels: reels/rtp96.yaml, rtp: "24/25"}` + "\n"
		cherry                  = "  - {code: C, id: CHERRY, name: 櫻桃, kind: normal}\n"
		scatter                 = cherry + "  - {code: S, id: STAR, name: 星, kind: scatter}\n"
	)
	feature := stub{id: "bonus", kind: mech.Feature}
	noUnits := stub{id: "nounits", kind: mech.Evaluator}

	for _, tc := range []struct {
		rule, name     string
		file, old, new string
		extra          []mech.Mechanic
		want           error
	}{
		{"V1", "未知的格式版本", title, "slots.title/v1", "slots.title/v2", nil, engine.ErrSchema},
		{"V1", "id 與目錄名不同", title, "id: neon-orchard", "id: neon", nil, engine.ErrSchema},
		{"V1", "多出來的欄位", title, "schema:", "surprise: 1\nschema:", nil, engine.ErrSchema},
		{"V1", "重複的欄位", title, "name: 霓虹果園", "name: 霓虹果園\nname: 別的", nil, engine.ErrSchema},
		{"V1", "不是 YAML", title, "grid: {", "grid: [", nil, engine.ErrSchema},
		{"V1", "多份文件", title, "default_version: rtp96", "default_version: rtp96\n---\nx: 1", nil, engine.ErrSchema},
		{"V1", "浮點數", title, "reels: 5,", "reels: 5.0,", nil, engine.ErrSchema},
		{"V2", "輪數太少", title, "reels: 5,", "reels: 2,", nil, engine.ErrSchema},
		{"V2", "輪數太多", title, "reels: 5,", "reels: 7,", nil, engine.ErrSchema},
		{"V2", "沒有列", title, "rows: 3", "rows: 0", nil, engine.ErrSchema},
		{"V2", "列太多", title, "rows: 3", "rows: 6", nil, engine.ErrSchema},
		{"V3", "代碼重複", title, "code: C,", "code: L,", nil, engine.ErrSymbol},
		{"V3", "代碼不是單一字元", title, "code: C,", "code: CC,", nil, engine.ErrSymbol},
		{"V3", "代碼是小寫", title, "code: C,", "code: c,", nil, engine.ErrSymbol},
		{"V3", "符號 id 重複", title, "id: CHERRY", "id: LEMON", nil, engine.ErrSymbol},
		{"V3", "符號 id 格式", title, "id: CHERRY", "id: Cherry", nil, engine.ErrSymbol},
		{"V3", "未知的種類", title, "櫻桃, kind: normal", "櫻桃, kind: bonus", nil, engine.ErrSymbol},
		{"V4", "兩個 wild", title, "櫻桃, kind: normal", "櫻桃, kind: wild", nil, engine.ErrSymbol},
		{"V4", "沒有機制使用的 scatter", title, cherry, scatter, nil, engine.ErrSymbol},
		{"V5", "沒有線注", title, "[1, 2, 5, 10]", "[]", nil, engine.ErrBet},
		{"V5", "線注為 0", title, "[1, 2, 5, 10]", "[0, 2]", nil, engine.ErrBet},
		{"V5", "線注是負的", title, "[1, 2, 5, 10]", "[-1, 2]", nil, engine.ErrBet},
		{"V5", "線注重複", title, "[1, 2, 5, 10]", "[1, 2, 2]", nil, engine.ErrBet},
		{"V5", "線注沒有遞增", title, "[1, 2, 5, 10]", "[1, 5, 2]", nil, engine.ErrBet},
		{"V5", "線注太大", title, "[1, 2, 5, 10]", "[1, 1001]", nil, engine.ErrBet},
		{"V6", "未宣告的符號", pay, "CHERRY:", "GHOST:", nil, engine.ErrPaytable},
		{"V6", "連線數為 0", pay, "CHERRY: {3: 8", "CHERRY: {0: 0, 3: 8", nil, engine.ErrPaytable},
		{"V6", "連線數超過輪數", pay, "5: 60}", "5: 60, 6: 80}", nil, engine.ErrPaytable},
		{"V6", "倍數是負的", pay, "CHERRY: {3: 8", "CHERRY: {2: -1, 3: 8", nil, engine.ErrPaytable},
		{"V6", "倍數遞減", pay, "4: 20, 5: 60", "4: 20, 5: 19", nil, engine.ErrPaytable},
		{"V6", "中間漏了一格", pay, "3: 8, 4: 20,", "3: 8,", nil, engine.ErrPaytable},
		{"V6", "倍數不是整數", pay, "3: 12,", "3: 12.5,", nil, engine.ErrPaytable},
		{"V6", "倍數大到會溢位", pay, "5: 60", "5: 1000000001", nil, engine.ErrPaytable},
		{"V6", "找不到賠付表", title, "paytable: paytable.yaml", "paytable: nope.yaml", nil, engine.ErrPaytable},
		{"V6", "賠付表在款式目錄外", title, "paytable: paytable.yaml", "paytable: ../paytable.yaml", nil, engine.ErrPaytable},
		{"V7", "沒有機制", title, "mechanics:\n" + mechanics, "mechanics: []\n", nil, engine.ErrMechanic},
		{"V7", "第一個不是判獎", title, mechanics, "  - id: bonus\n" + mechanics, []mech.Mechanic{feature}, engine.ErrMechanic},
		{"V7", "只有追加流程", title, mechanics, "  - id: bonus\n", []mech.Mechanic{feature}, engine.ErrMechanic},
		{"V7", "兩個判獎", title, mechanics, mechanics + "  - id: ways\n", nil, engine.ErrMechanic},
		{"V7", "判獎機制沒有宣告單位數", title, mechanics, "  - id: nounits\n", []mech.Mechanic{noUnits}, engine.ErrMechanic},
		{"V8", "線太短", line, "[0, 1, 2, 1, 0]", "[0, 1, 2, 1]", nil, engine.ErrMechanic},
		{"V8", "線超出盤面", line, "[0, 1, 2, 1, 0]", "[0, 1, 3, 1, 0]", nil, engine.ErrMechanic},
		{"V8", "線重複", line, "[0, 1, 2, 1, 0]", "[1, 1, 1, 1, 1]", nil, engine.ErrMechanic},
		{"V8", "最少連線數太小", title, "min_count: 3", "min_count: 1", nil, engine.ErrMechanic},
		{"V8", "最少連線數太大", title, "min_count: 3", "min_count: 6", nil, engine.ErrMechanic},
		{"V8", "賠付小於最少連線數", title, "min_count: 3", "min_count: 4", nil, engine.ErrMechanic},
		{"V8", "多出來的參數", title, "min_count: 3,", "min_count: 3, speed: 2,", nil, engine.ErrMechanic},
		{"V8", "找不到線的檔", title, "lines_file: lines.yaml", "lines_file: nope.yaml", nil, engine.ErrMechanic},
		{"V9", "版本 id 重複", title, "id: rtp94", "id: rtp96", nil, engine.ErrVersion},
		{"V9", "版本 id 格式", title, "id: rtp94", "id: rtp-94", nil, engine.ErrVersion},
		{"V9", "預設版本不存在", title, "default_version: rtp96", "default_version: rtp95", nil, engine.ErrVersion},
		{"V10", "少一條輪帶", reels, `  - "` + reel1 + `"` + "\n", "", nil, engine.ErrReels},
		{"V10", "輪帶太短", reels, reel1, "B W", nil, engine.ErrReels},
		{"V10", "輪帶太長", reels, reel1, reel1 + strings.Repeat(" C", 971), nil, engine.ErrReels},
		{"V10", "未宣告的代碼", reels, "B W 7 M", "B X 7 M", nil, engine.ErrReels},
		{"V10", "連續兩個空白", reels, "B W 7 M", "B W  7 M", nil, engine.ErrReels},
		{"V10", "有符號從不出現", reels, "7", "C", nil, engine.ErrReels},
		{"V10", "找不到輪帶檔", title, "reels: reels/rtp96.yaml", "reels: reels/nope.yaml", nil, engine.ErrReels},
		{"V11", "不是既約分數", title, "24/25", "48/50", nil, engine.ErrVersion},
		{"V11", "大於 1", title, "24/25", "25/24", nil, engine.ErrVersion},
		{"V11", "等於 1", title, "24/25", "1/1", nil, engine.ErrVersion},
		{"V11", "等於 0", title, "24/25", "0/1", nil, engine.ErrVersion},
		{"V11", "分母為 0", title, "24/25", "1/0", nil, engine.ErrVersion},
		{"V11", "負的", title, "24/25", "-24/25", nil, engine.ErrVersion},
		{"V11", "小數", title, "24/25", "0.96", nil, engine.ErrVersion},
		{"V11", "前導零", title, "24/25", "024/25", nil, engine.ErrVersion},
		{"V12", "宣告的 RTP 不等於理論值", title, "24/25", "19/20", nil, engine.ErrRTPMismatch},
		{"V12", "改了賠付", pay, "3: 8,", "3: 9,", nil, engine.ErrRTPMismatch},
		{"V12", "換了一格輪帶", reels, "B W 7 M L G P C", "B W 7 M L G P L", nil, engine.ErrRTPMismatch},
		{
			"V13", "抽樣次數超過上限", title, mechanics, mechanics + "  - id: bonus\n",
			[]mech.Mechanic{stub{id: "bonus", kind: mech.Feature, info: mech.Info{MaxDraws: 1<<15 - 4}}},
			engine.ErrMechanic,
		},
		// 以下是對照：合規的改法要載得進來，上面的列才證明擋下的是規則本身。
		{"對照", "沒改", title, versions, versions, nil, nil},
		{
			"對照", "抽樣次數剛好在上限", title, mechanics, mechanics + "  - id: bonus\n",
			[]mech.Mechanic{stub{id: "bonus", kind: mech.Feature, info: mech.Info{MaxDraws: 1<<15 - 5}}},
			nil,
		},
	} {
		t.Run(tc.rule+" "+tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := neonFS(t, neon)
			replace(t, fsys, neon+"/"+tc.file, tc.old, tc.new)
			_, err := engine.Load(fsys, neon, registry(t, tc.extra...))
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Errorf("錯誤是 %v，應為 %v", err, tc.want)
			}
		})
	}
}

// 有機制宣告使用時，scatter 可以存在，也不必出現在輪帶上（V4、V10）。
func TestScatterAllowedWhenDeclared(t *testing.T) {
	t.Parallel()
	fsys := neonFS(t, neon)
	replace(t, fsys, neon+"/title.yaml", "bet:\n", "  - {code: S, id: STAR, name: 星, kind: scatter}\nbet:\n")
	replace(t, fsys, neon+"/title.yaml", "paytable: paytable.yaml", "  - id: bonus\npaytable: paytable.yaml")
	bonus := stub{id: "bonus", kind: mech.Feature, info: mech.Info{UsesScatter: true}}
	if _, err := engine.Load(fsys, neon, registry(t, bonus)); err != nil {
		t.Errorf("宣告使用 scatter 的款式載不進來：%v", err)
	}
}

// V1：目錄名不合格式也擋下（id 與目錄名相同仍然不行）。
func TestTitleIDFormat(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"Neon", "neon_orchard", "-neon", "neon-", "neon--orchard"} {
		fsys := neonFS(t, id)
		replace(t, fsys, id+"/title.yaml", "id: neon-orchard", "id: "+id)
		if _, err := engine.Load(fsys, id, registry(t)); !errors.Is(err, engine.ErrSchema) {
			t.Errorf("id %q 的錯誤是 %v，應為 ErrSchema", id, err)
		}
	}
	if _, err := engine.Load(neonFS(t, neon), "no-such-title", registry(t)); !errors.Is(err, engine.ErrSchema) {
		t.Errorf("不存在的款式的錯誤是 %v，應為 ErrSchema", err)
	}
}

// 沒有版本時擋下（V9；清單要整段拿掉，不能用一次字串替換）。
func TestVersionsRequired(t *testing.T) {
	t.Parallel()
	fsys := neonFS(t, neon)
	f := fsys[neon+"/title.yaml"]
	head, rest, _ := strings.Cut(string(f.Data), "versions:\n")
	_, tail, _ := strings.Cut(rest, "default_version:")
	f.Data = []byte(head + "versions: []\ndefault_version:" + tail)
	if _, err := engine.Load(fsys, neon, registry(t)); !errors.Is(err, engine.ErrVersion) {
		t.Errorf("錯誤是 %v，應為 ErrVersion", err)
	}
}

// 錯誤訊息帶檔名與欄位路徑（engine.md §4）。
func TestErrorsNameFileAndField(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ file, old, new, want string }{
		{"title.yaml", "code: C,", "code: L,", "neon-orchard/title.yaml：symbols[7].code"},
		{"title.yaml", "rows: 3", "rows: 9", "neon-orchard/title.yaml：grid.rows"},
		{"title.yaml", "47/50", "94/100", "neon-orchard/title.yaml：versions[1].rtp"},
		{"paytable.yaml", "5: 60", "5: 1", "neon-orchard/paytable.yaml：pays.CHERRY.5"},
		{"lines.yaml", "[0, 1, 2, 1, 0]", "[0, 1, 2, 1]", "lines.yaml 的 lines[3]"},
		{"reels/rtp94.yaml", "G W 7 L", "G X 7 L", "neon-orchard/reels/rtp94.yaml：strips[0]"},
		{"reels/rtp92.yaml", "strips:", "strip:", "neon-orchard/reels/rtp92.yaml"},
	} {
		fsys := neonFS(t, neon)
		replace(t, fsys, neon+"/"+tc.file, tc.old, tc.new)
		_, err := engine.Load(fsys, neon, registry(t))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("錯誤訊息 %q 沒有指出 %q", err, tc.want)
		}
	}
}

func TestRegistryRejectsDuplicateID(t *testing.T) {
	t.Parallel()
	if _, err := engine.NewRegistry(lines.New(), lines.New()); !errors.Is(err, engine.ErrMechanic) {
		t.Errorf("重複註冊的錯誤是 %v，應為 ErrMechanic", err)
	}
}

// 伺服器啟動時載入全部款式；任何一款不通過就整個失敗（engine.md §8）。
func TestLoadAll(t *testing.T) {
	t.Parallel()
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	tl, ok := cat.Title(neon)
	if !ok || len(cat.Titles()) == 0 {
		t.Fatalf("找不到 %s", neon)
	}
	for _, v := range tl.Versions {
		if m, ok := cat.Machine(v.Hash); !ok || m != v.Machine || m.Version() != v.ID || m.Title().ID != neon {
			t.Errorf("以版本雜湊找不回 %s", v.ID)
		}
	}
	if _, ok := cat.Machine([32]byte{1}); ok {
		t.Error("不存在的版本雜湊卻找得到")
	}
	if _, ok := cat.Title("no-such-title"); ok {
		t.Error("不存在的款式卻找得到")
	}
	for bet, want := range map[int64]bool{0: false, 1: true, 2: true, 3: false, 5: true, 10: true, 11: false, -1: false} {
		if got := tl.AllowsLineBet(bet); got != want {
			t.Errorf("線注 %d：%v，應為 %v", bet, got, want)
		}
	}
	if v, ok := tl.Version("rtp94"); !ok || v.ID != "rtp94" || tl.Default.ID != "rtp96" {
		t.Errorf("版本 %+v、預設 %s", v, tl.Default.ID)
	}

	two := neonFS(t, neon)
	for path, f := range neonFS(t, "broken") {
		two[path] = f
	}
	if _, err := engine.LoadAll(two, registry(t)); !errors.Is(err, engine.ErrSchema) {
		t.Errorf("有一款壞掉時的錯誤是 %v，應為 ErrSchema", err)
	}
	if _, err := engine.LoadAll(fstest.MapFS{"README.md": &fstest.MapFile{}}, registry(t)); !errors.Is(err, engine.ErrSchema) {
		t.Errorf("沒有任何款式時的錯誤是 %v，應為 ErrSchema", err)
	}
}

// binder 是要用判獎機制的追加流程替身（mech.Binder）：記下接到的判獎機制；err 不是 nil 時接不上。
type binder struct {
	stub
	got *[]mech.Compiled
	err error
}

func (b binder) Compile(*sim.Title, mech.Params) (mech.Compiled, error) { return b, nil }
func (b binder) Bind(e mech.Compiled) error {
	*b.got = append(*b.got, e)
	return b.err
}

// engine.md §10 第 1 項：載入器編譯完全部機制後，把款式的判獎機制交給要用它的追加流程；接不上就整款載入失敗。
func TestLoaderBindsEvaluator(t *testing.T) {
	t.Parallel()
	fsys := neonFS(t, neon)
	replace(t, fsys, neon+"/title.yaml", "paytable: paytable.yaml", "  - id: bonus\npaytable: paytable.yaml")
	var got []mech.Compiled
	if _, err := engine.Load(fsys, neon, registry(t, binder{stub: stub{id: "bonus", kind: mech.Feature}, got: &got})); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("追加流程沒有接到判獎機制")
	}
	for _, e := range got {
		if _, self := e.(binder); self || e.Info().Units != 10 {
			t.Fatalf("接到的不是款式的判獎機制（固定線 10 條）：%#v", e)
		}
	}
	got = nil
	_, err := engine.Load(fsys, neon, registry(t, binder{stub: stub{id: "bonus", kind: mech.Feature}, got: &got, err: errors.New("接不上")}))
	if !errors.Is(err, engine.ErrMechanic) {
		t.Errorf("接不上的錯誤是 %v，應為 ErrMechanic", err)
	}
}

// V7：資料檔用了沒有註冊的機制。用永遠不會註冊的 id；拿已註冊的 id（例如 ways）會被那個機制的 V8 擋下，走不到這條路。
func TestUnregisteredMechanic(t *testing.T) {
	t.Parallel()
	fsys := neonFS(t, neon)
	replace(t, fsys, neon+"/title.yaml", "id: lines", "id: nope")
	_, err := engine.Load(fsys, neon, registry(t))
	if !errors.Is(err, engine.ErrMechanic) || !strings.Contains(err.Error(), `沒有註冊機制 "nope"`) {
		t.Errorf("錯誤是 %v，應為 ErrMechanic 而且寫明沒有註冊 nope", err)
	}
}
