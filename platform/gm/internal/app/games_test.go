package app_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// 驗收 S1（g-gm-slots-link）：遊戲清單的資料表，載入時驗；表錯就啟動失敗。
func TestParseGames(t *testing.T) {
	t.Parallel()
	ok := `games:
  - {id: baccarat, name: 百家樂, link: {game: baccarat}}
  - {id: slots-a, name: 老虎機・甲, link: {game: slots, title: a}}
  - {id: slots-b, name: 老虎機・乙, link: {game: slots, title: b}}
  - {id: memory-rush, name: 搶記憶體}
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
	a := build(t, map[string]string{"MR_STAGE": "next"})
	_, info := send(t, a.Handler(), http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	want := [][2]string{
		{"baccarat", "百家樂"},
		{"slots-neon-orchard", "老虎機・霓虹果園"},
		{"slots-neon-quarry", "老虎機・霓虹礦坑"},
		{"slots-neon-geode", "老虎機・霓虹晶洞"},
		{"slots-neon-glacier", "老虎機・霓虹冰川"},
		{"memory-rush", "搶記憶體"},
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
