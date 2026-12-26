package app_test

import (
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// 驗收 S1（g-gm-slots-link）：遊戲清單的資料表，載入時驗；表錯就啟動失敗。
func TestParseGames(t *testing.T) {
	t.Parallel()
	ok := `games:
  - {id: baccarat, name: 百家樂, link: {game: baccarat}}
  - {id: slots-a, name: 老虎機・甲, link: {game: slots, title: a}}
  - {id: slots-b, name: 老虎機・乙, link: {game: slots, title: b}}
  - {id: memory-rush, name: 搶記憶體, link: {game: memory-rush}, features: [matches], note: '每局從 1,000 起算', targets: {ssd: SSD, gpu-boss: 顯示卡 Boss}}
  - {id: both, name: 兩者都有, link: {game: x-1}, features: [points, matches]}
  - {id: stub, name: 只在後台, features: [points]}
  - {id: n9, name: 數字開頭, link: {game: 9lives}}
  - {id: demo-ledger, name: 示範帳本, envs: [next], note: 示範用}
  - {id: both-envs, name: 兩個環境, envs: [prod, next]}
`
	if err := app.ParseGames([]byte(ok)); err != nil {
		t.Fatalf("合格的表被拒：%v", err)
	}
	for name, src := range map[string]string{
		"一列都沒有":          "games: []\n",
		"編號重複":           "games:\n  - {id: a, name: 甲}\n  - {id: a, name: 乙}\n",
		"編號有斜線":          "games:\n  - {id: a/b, name: 甲}\n",
		"編號是空的":          "games:\n  - {id: '', name: 甲}\n",
		"名稱是空的":          "games:\n  - {id: a, name: ' '}\n",
		"名稱重複":           "games:\n  - {id: a, name: 甲}\n  - {id: b, name: 甲}\n",
		"服務名稱有大寫":        "games:\n  - {id: a, name: 甲, link: {game: Slots}}\n",
		"服務名稱是空的":        "games:\n  - {id: a, name: 甲, link: {game: ''}}\n",
		"款式有斜線":          "games:\n  - {id: a, name: 甲, link: {game: slots, title: x/y}}\n",
		"同一個服務兩列沒寫款式":    "games:\n  - {id: a, name: 甲, link: {game: slots}}\n  - {id: b, name: 乙, link: {game: slots}}\n",
		"同一個服務一列有款式一列沒有": "games:\n  - {id: a, name: 甲, link: {game: slots, title: x}}\n  - {id: b, name: 乙, link: {game: slots}}\n",
		"同一個服務款式重複":      "games:\n  - {id: a, name: 甲, link: {game: slots, title: x}}\n  - {id: b, name: 乙, link: {game: slots, title: x}}\n",
		"不認得的欄位":         "games:\n  - {id: a, name: 甲, port: 9200}\n",
		"不認得的功能":         "games:\n  - {id: a, name: 甲, features: [wallet]}\n",
		"功能重複":           "games:\n  - {id: a, name: 甲, features: [points, points]}\n",
		"功能是空的":          "games:\n  - {id: a, name: 甲, features: []}\n",
		"查局紀錄卻沒有 link":   "games:\n  - {id: a, name: 甲, features: [points, matches]}\n",
		"沒有積分卻沒寫說明":      "games:\n  - {id: a, name: 甲, link: {game: a}, features: [matches]}\n",
		"沒有局紀錄卻寫了目標名稱":   "games:\n  - {id: a, name: 甲, targets: {ssd: SSD}}\n",
		"目標代號有空白":        "games:\n  - {id: a, name: 甲, link: {game: a}, features: [points, matches], targets: {'a b': 甲}}\n",
		"目標名稱是空白":        "games:\n  - {id: a, name: 甲, link: {game: a}, features: [points, matches], targets: {ssd: ' '}}\n",
		"目標名稱太長":         "games:\n  - {id: a, name: 甲, link: {game: a}, features: [points, matches], targets: {ssd: " + strings.Repeat("a", 61) + "}}\n",
		"說明是空白":          "games:\n  - {id: a, name: 甲, link: {game: a}, features: [matches], note: ' '}\n",
		"服務名稱連字號開頭":      "games:\n  - {id: a, name: 甲, link: {game: -rush}}\n",
		"服務名稱連字號結尾":      "games:\n  - {id: a, name: 甲, link: {game: rush-}}\n",
		"服務名稱有底線":        "games:\n  - {id: a, name: 甲, link: {game: memory_rush}}\n",
		"服務名稱超過 40 字":    "games:\n  - {id: a, name: 甲, link: {game: " + strings.Repeat("a", 41) + "}}\n",
		"環境是空的":          "games:\n  - {id: a, name: 甲}\n  - {id: b, name: 乙, envs: []}\n",
		"不認得的環境":         "games:\n  - {id: a, name: 甲}\n  - {id: b, name: 乙, envs: [staging]}\n",
		"環境重複":           "games:\n  - {id: a, name: 甲}\n  - {id: b, name: 乙, envs: [next, next]}\n",
		"正式站一列都沒有":       "games:\n  - {id: a, name: 甲, envs: [next]}\n",
		"不是 YAML":        "games: [\n",
		"兩份文件":           "games:\n  - {id: a, name: 甲}\n---\ngames:\n  - {id: b, name: 乙}\n",
	} {
		if err := app.ParseGames([]byte(src)); !errors.Is(err, app.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
}

// 驗收 S2、S6（g-gm-slots-link）：畫面的遊戲選單照表的順序；老虎機每一款一個遊戲項目。
func TestInfoListsGamesInTableOrder(t *testing.T) {
	t.Parallel()
	a := build(t, map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both"})
	_, info := send(t, a.Handler(), http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	// 照內建的資料表比對，新增老虎機款式只加表的一列（款式和 games/slots/titles/ 一一對上由 L0 的 check-gm-titles.sh 管）。
	// 表本身的形狀另外釘住：百家樂在最前，接著老虎機至少三款、每款編號是 slots-<款式>，然後搶記憶體；預備站最後多一列示範帳本。
	want := app.TableGames(api.EnvNext)
	slots := app.SlotsTitles()
	if len(want) != len(slots)+3 || len(slots) < 3 || want[0] != [2]string{"baccarat", "百家樂"} ||
		want[len(want)-2] != [2]string{"memory-rush", "搶記憶體"} || want[len(want)-1] != [2]string{"demo-ledger", "示範帳本"} {
		t.Fatalf("資料表 %v（老虎機 %v）", want, slots)
	}
	for i, title := range slots {
		if want[i+1][0] != "slots-"+title {
			t.Errorf("第 %d 列 %v，要 slots-%s", i+2, want[i+1], title)
		}
	}
	if len(games) != len(want) {
		t.Fatalf("遊戲 %v，要 %v", games, want)
	}
	for i, g := range games {
		m, _ := g.(map[string]any)
		if m["id"] != want[i][0] || m["name"] != want[i][1] {
			t.Errorf("第 %d 個遊戲 %v，要 %v", i+1, m, want[i])
		}
	}
}

// 驗收 S4（g-gm-slots-link）：日誌的設定記每個遊戲服務的埠，沒設是 0。
func TestMaskedLogsEachServicePort(t *testing.T) {
	t.Parallel()
	cfg, err := app.Load(env(map[string]string{"MR_STAGE": "next", "MR_PROJECT": "arcade-next", "MR_GM_SLOTS_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24"}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	kv := cfg.Masked()
	for i := 0; i+1 < len(kv); i += 2 {
		k, _ := kv[i].(string)
		got[k] = kv[i+1]
	}
	if got["slots_port"] != uint16(9200) || got["baccarat_port"] != uint16(0) {
		t.Errorf("日誌的埠 slots_port=%v baccarat_port=%v，要 9200 與 0", got["slots_port"], got["baccarat_port"])
	}
}

// 驗收 ML4：服務名稱收連字號；埠變數是 MR_GM_<大寫、連字號換底線>_PORT。例子和 deploy/bundle/per-env.sh 的測試讀同一份。
func TestPortVarMatchesDeploy(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/port_vars.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		svc, want, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("例子 %q 要是「服務<tab>變數」", line)
		}
		if got := app.PortVar(svc); got != want {
			t.Errorf("%s 的埠變數 %s，要 %s", svc, got, want)
		}
		n++
	}
	if n < 3 {
		t.Fatalf("例子只有 %d 筆", n)
	}
	if app.PortVar("40-chars-"+strings.Repeat("a", 31)) != "MR_GM_40_CHARS_"+strings.Repeat("A", 31)+"_PORT" {
		t.Error("40 字的名稱換錯")
	}
	if err := app.ParseGames([]byte("games:\n  - {id: a, name: 甲, link: {game: " + strings.Repeat("a", 40) + "}}\n")); err != nil {
		t.Errorf("剛好 40 字的服務名稱被拒：%v", err)
	}
}

// 驗收 g-gm-match-screen MS7：目標種類的名稱是清單上的資料，經 /v1/info 給畫面；沒寫的遊戲沒有這一欄。
func TestInfoCarriesTargetNames(t *testing.T) {
	t.Parallel()
	a := build(t, map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both"})
	_, info := send(t, a.Handler(), http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	want := map[string]any{"memory-card": "記憶卡", "memory-module": "記憶體", "ssd": "SSD", "refurb": "翻新貨", "gpu-boss": "顯示卡 Boss"}
	found := false
	for _, g := range games {
		m, _ := g.(map[string]any)
		names, has := m["targets"].(map[string]any)
		if m["id"] != "memory-rush" {
			if has {
				t.Errorf("%v 沒有局紀錄，不該有目標名稱 %v", m["id"], names)
			}
			continue
		}
		found = true
		if !reflect.DeepEqual(names, want) {
			t.Errorf("搶記憶體的目標名稱 %v，要 %v", names, want)
		}
	}
	if !found {
		t.Error("清單上沒有搶記憶體")
	}
}
