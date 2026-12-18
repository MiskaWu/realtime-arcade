package app_test

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// infoIDs 是 /v1/info 的遊戲編號，照清單的順序；also 收每一款的完整內容給呼叫端再檢查。
func infoIDs(t *testing.T, h http.Handler) ([]string, map[string]any) {
	t.Helper()
	_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	out := make([]string, 0, len(games))
	for _, g := range games {
		m, _ := g.(map[string]any)
		id, _ := m["id"].(string)
		out = append(out, id)
	}
	return out, info
}

// MR_GM_MODE（驗收 g-gm-split-modes SM1、SM2、SM4，b-gm-demo-service DS1）：沒設是只正式（B5 起）；official、demo、both（兩種並存，B5 上線後拆掉）；
// 只示範不收正式帳號、遊戲的埠與稽核紀錄的資料夾；只正式在正式環境照舊不收正式帳號與接遊戲（ADR-0007 C2 才拿掉）。
func TestLoadMode(t *testing.T) {
	t.Parallel()
	link := map[string]string{"MR_STAGE": "next", "MR_PROJECT": "arcade-next", "MR_GM_BACCARAT_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24"}
	with := func(base map[string]string, kv ...string) map[string]string {
		m := maps.Clone(base)
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		kv   map[string]string
		want api.Mode
	}{
		"沒設":           {map[string]string{"MR_STAGE": "next"}, api.ModeOfficial},
		"空字串":          {map[string]string{"MR_STAGE": "next", "MR_GM_MODE": ""}, api.ModeOfficial},
		"沒設環境也沒設模式":    {map[string]string{}, api.ModeOfficial},
		"兩種並存":         {map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both"}, api.ModeBoth},
		"正式站兩種並存":      {map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "both"}, api.ModeBoth},
		"預備站只正式接遊戲":    {with(link, "MR_GM_MODE", "official"), api.ModeOfficial},
		"預備站只正式帶帳號與狀態": {map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "official", "MR_GM_ACCOUNTS": "/run/secrets/accounts", "MR_STATE_DIR": "/var/lib/gm"}, api.ModeOfficial},
		"正式站只正式":       {map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "official", "MR_STATE_DIR": "/var/lib/gm"}, api.ModeOfficial},
		"預備站只示範":       {map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "demo"}, api.ModeDemo},
		"正式站只示範":       {map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "demo"}, api.ModeDemo},
		"沒設環境（當正式）只示範": {map[string]string{"MR_GM_MODE": "demo"}, api.ModeDemo},
	} {
		cfg, err := app.Load(env(c.kv))
		if err != nil || cfg.Mode != c.want {
			t.Errorf("%s：模式 %q、%v，要 %q", name, cfg.Mode, err, c.want)
		}
	}
	for name, kv := range map[string]map[string]string{
		"不認得的模式":       {"MR_GM_MODE": "combined"},
		"大寫的兩種並存":      {"MR_GM_MODE": "Both"},
		"正式站沒設模式帶帳號":   {"MR_STAGE": "prod", "MR_GM_ACCOUNTS": "/run/secrets/accounts"},
		"大寫":           {"MR_GM_MODE": "Demo"},
		"兩個都寫":         {"MR_GM_MODE": "official,demo"},
		"只示範帶正式帳號":     {"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_GM_ACCOUNTS": "/run/secrets/accounts"},
		"只示範帶稽核紀錄的資料夾": {"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_STATE_DIR": "/var/lib/gm"},
		"只示範帶憑據":       {"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_SVC_BUNDLE": "/run/secrets/svc"},
		"只示範接百家樂":      with(link, "MR_GM_MODE", "demo"),
		"只示範接老虎機":      {"MR_STAGE": "next", "MR_GM_MODE": "demo", "MR_PROJECT": "arcade-next", "MR_GM_SLOTS_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24"},
		"正式站只正式帶帳號":    {"MR_STAGE": "prod", "MR_GM_MODE": "official", "MR_GM_ACCOUNTS": "/run/secrets/accounts"},
		"正式站只正式接遊戲":    with(link, "MR_STAGE", "prod", "MR_GM_MODE", "official"),
	} {
		if _, err := app.Load(env(kv)); !errors.Is(err, app.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
}

// 只示範（SM3）：兩個環境都是正式站現在那一份清單：每一款記在後台自己的帳本、示範身分都能動，沒有示範帳本那一列；
// 帳號＋金鑰登入不存在，示範登入照常。
func TestDemoModeGames(t *testing.T) {
	t.Parallel()
	prodGames := app.TableGames(api.EnvProd)
	want := make([]string, 0, len(prodGames))
	for _, g := range prodGames {
		want = append(want, g[0])
	}
	for _, stage := range []string{"next", "prod"} {
		h := build(t, map[string]string{"MR_STAGE": stage, "MR_GM_MODE": "demo"}).Handler()
		ids, info := infoIDs(t, h)
		if !slices.Equal(ids, want) || slices.Contains(ids, "demo-ledger") {
			t.Errorf("%s 只示範的遊戲 %v，要 %v（沒有示範帳本）", stage, ids, want)
		}
		if info["demo"] != true || info["sign_in"] != false {
			t.Errorf("%s 只示範的 info：demo %v、sign_in %v", stage, info["demo"], info["sign_in"])
		}
		games, _ := info["games"].([]any)
		for _, g := range games {
			m, _ := g.(map[string]any)
			if m["connected"] != false || m["demo"] != true {
				t.Errorf("%s 只示範：%v 要只在後台、示範身分能動", stage, m)
			}
		}
		if code, _ := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "operator"}); code != http.StatusCreated {
			t.Errorf("%s 只示範：示範登入 %d，要 201", stage, code)
		}
		if code, _ := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": "ops-ming", "key": "x"}); code != http.StatusNotFound {
			t.Errorf("%s 只示範：帳號登入 %d，要 404", stage, code)
		}
	}
}

// 只正式（SM4）：遊戲清單只列接上的那幾款（沒有替身、沒有示範帳本）；示範入口不存在。
// 沒接任何遊戲時清單是空的（正式站在 ADR-0007 C2 之前就是這樣）。
func TestOfficialModeGames(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"next", "prod"} {
		h := build(t, map[string]string{"MR_STAGE": stage, "MR_GM_MODE": "official"}).Handler()
		ids, info := infoIDs(t, h)
		if len(ids) != 0 || info["demo"] != false {
			t.Errorf("%s 只正式沒接遊戲：遊戲 %v、demo %v，要空的、false", stage, ids, info["demo"])
		}
		if code, _ := send(t, h, http.MethodGet, "/v1/demo/personas", "", nil); code != http.StatusNotFound {
			t.Errorf("%s 只正式：示範人物 %d，要 404", stage, code)
		}
	}
	cfg, _ := linkTo(t, "baccarat")
	cfg.Mode = api.ModeOfficial
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids, info := infoIDs(t, a.Handler())
	if !slices.Equal(ids, []string{"baccarat"}) {
		t.Errorf("只正式接百家樂：遊戲 %v，要只有 baccarat", ids)
	}
	games, _ := info["games"].([]any)
	if m, _ := games[0].(map[string]any); m["connected"] != true {
		t.Errorf("只正式接百家樂：%v 要接上", m)
	}
	if p := app.Policy(cfg); !slices.Equal(p.Games, []gm.GameID{"baccarat"}) {
		t.Errorf("只正式接百家樂：服務的遊戲 %v，要只有 baccarat", p.Games)
	}
}
