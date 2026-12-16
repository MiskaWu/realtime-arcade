package engine_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// 第一款資料檔裡 stages 那一行（engine.md §3.2）。
const openEverywhere = "stages: [next, prod]\n"

// V14：stages 沒寫就只開預備環境；有寫就要是 next、prod 裡的幾個，不重複、不空。stages 不進版本雜湊。
func TestStagesRule(t *testing.T) {
	t.Parallel()
	base, err := engine.Load(neonFS(t, neon), neon, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, line string
		want       []string
		err        error
	}{
		{"沒寫：只開預備環境", "", []string{engine.StageNext}, nil},
		{"只開正式環境", "stages: [prod]\n", []string{engine.StageProd}, nil},
		{"兩個都開", openEverywhere, []string{engine.StageNext, engine.StageProd}, nil},
		{"空的", "stages: []\n", nil, engine.ErrSchema},
		{"不認得的環境", "stages: [next, dev]\n", nil, engine.ErrSchema},
		{"重複", "stages: [next, next]\n", nil, engine.ErrSchema},
	} {
		fsys := neonFS(t, neon)
		replace(t, fsys, neon+"/title.yaml", openEverywhere, tc.line)
		tl, err := engine.Load(fsys, neon, registry(t))
		if !errors.Is(err, tc.err) {
			t.Errorf("%s：錯誤 %v，應為 %v", tc.name, err, tc.err)
			continue
		}
		if err != nil {
			if !strings.Contains(err.Error(), "stages") {
				t.Errorf("%s：錯誤沒有指出欄位：%v", tc.name, err)
			}
			continue
		}
		if !slices.Equal(tl.Stages, tc.want) {
			t.Errorf("%s：stages %v，應為 %v", tc.name, tl.Stages, tc.want)
		}
		for _, s := range []string{engine.StageNext, engine.StageProd} {
			if tl.OpenIn(s) != slices.Contains(tc.want, s) {
				t.Errorf("%s：在 %s 開不開放答錯", tc.name, s)
			}
		}
		if tl.Versions[0].Hash != base.Versions[0].Hash {
			t.Errorf("%s：stages 改了版本雜湊", tc.name)
		}
	}
}

// 伺服器只載入在自己環境開放的款式：正式環境看不到只開預備環境的款式，預備環境兩款都看得到；一款都沒開或環境不認得就不啟動。
func TestCatalogOpenIn(t *testing.T) {
	t.Parallel()
	const staged = "neon-staged"
	fsys := neonFS(t, neon)
	for path, f := range neonFS(t, staged) {
		fsys[path] = f
	}
	replace(t, fsys, staged+"/title.yaml", "id: "+neon, "id: "+staged)
	replace(t, fsys, staged+"/title.yaml", openEverywhere, "")
	cat, err := engine.LoadAll(fsys, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	ids := func(c *engine.Catalog) []string {
		out := make([]string, 0, len(c.Titles()))
		for _, tl := range c.Titles() {
			out = append(out, tl.Model.ID)
		}
		return out
	}
	for stage, want := range map[string][]string{engine.StageProd: {neon}, engine.StageNext: {neon, staged}} {
		open, oerr := cat.OpenIn(stage)
		if oerr != nil {
			t.Fatalf("%s：%v", stage, oerr)
		}
		if got := ids(open); !slices.Equal(got, want) {
			t.Errorf("%s 開放的款式 %v，應為 %v", stage, got, want)
		}
		_, found := open.Title(staged)
		if found != (stage == engine.StageNext) {
			t.Errorf("%s：只開預備環境的款式找不找得到答錯", stage)
		}
		hash := cat.Titles()[1].Versions[0].Hash
		if _, ok := open.Machine(hash); ok != (stage == engine.StageNext) {
			t.Errorf("%s：只開預備環境的款式的版本雜湊找不找得到答錯", stage)
		}
	}
	if _, err = cat.OpenIn("dev"); !errors.Is(err, engine.ErrStage) {
		t.Errorf("不認得的環境：%v", err)
	}
	if _, err = cat.OpenIn(""); !errors.Is(err, engine.ErrStage) {
		t.Errorf("空的環境：%v", err)
	}
	only := neonFS(t, neon)
	replace(t, only, neon+"/title.yaml", openEverywhere, "")
	c2, err := engine.LoadAll(only, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.OpenIn(engine.StageProd); !errors.Is(err, engine.ErrStage) {
		t.Errorf("正式環境一款都沒開：%v", err)
	}
}

// 正式環境開放的款式恰好是這張表；其他款式只開預備環境。新款式預設只開預備環境（裁決 D-2026-12-15-S2-01 決定 4），
// 要上正式站就得在資料檔加 prod、也在這裡加一列：上架是排隊事項，這張表讓它在審查裡看得到。第三到五款由擁有者 2026-12-16 決定上正式站（D-2026-12-16-Z-01）。
func TestShippedTitleStages(t *testing.T) {
	t.Parallel()
	prod := []string{"neon-orchard", "neon-quarry", "neon-geode", "neon-glacier", "neon-hive"}
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range cat.Titles() {
		want := []string{engine.StageNext}
		if slices.Contains(prod, tl.Model.ID) {
			want = append(want, engine.StageProd)
		}
		if !slices.Equal(tl.Stages, want) {
			t.Errorf("%s 開在 %v，應為 %v", tl.Model.ID, tl.Stages, want)
		}
	}
	for _, id := range prod {
		if _, ok := cat.Title(id); !ok {
			t.Errorf("表上的 %s 不存在", id)
		}
	}
}

// 大廳（web-lobby/catalog.json）每個環境用同一份目錄，只照遊戲過濾、不照款式過濾：
// 大廳上的老虎機款式一定要在正式環境開放，只開預備環境的款式不能放進大廳，否則正式站的大廳會出現進不去的入口。
func TestLobbyListsOnlyProdTitles(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "web-lobby", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lobby struct {
		Games []struct{ ID, Game, Path string } `json:"games"`
	}
	if err = json.Unmarshal(b, &lobby); err != nil {
		t.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, registry(t))
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, g := range lobby.Games {
		if g.Game != "slots" && (g.Game != "" || g.ID != "slots") {
			continue
		}
		id := "neon-orchard" // 網址沒帶款式就是第一款（前端的 pickTitle）
		if _, q, ok := strings.Cut(g.Path, "?"); ok {
			v, perr := url.ParseQuery(q)
			if perr != nil {
				t.Fatalf("%s 的網址 %q：%v", g.ID, g.Path, perr)
			}
			if v.Has("title") {
				id = v.Get("title")
			}
		}
		listed++
		if tl, ok := cat.Title(id); !ok || !tl.OpenIn(engine.StageProd) {
			t.Errorf("大廳的 %s 連到 %s：這一款不存在或沒有在正式環境開放", g.ID, id)
		}
	}
	if listed == 0 {
		t.Error("大廳沒有任何老虎機的入口：目錄的格式變了，這個檢查要跟著改")
	}
}
