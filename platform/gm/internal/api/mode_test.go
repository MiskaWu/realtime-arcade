package api_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// 兩種模式（驗收 g-gm-split-modes SM1、SM5，b-gm-demo-service DS1）：沒設是只正式（B5 起），both 是分兩份之前的做法（兩種身分並存）。
func TestParseMode(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]api.Mode{"": api.ModeOfficial, "official": api.ModeOfficial, "demo": api.ModeDemo, "both": api.ModeBoth} {
		if got, err := api.ParseMode(s); err != nil || got != want {
			t.Errorf("ParseMode(%q) = %q, %v，要 %q", s, got, err, want)
		}
	}
	for _, s := range []string{"Both", "Official", "DEMO", "prod", "official,demo", " demo"} {
		if _, err := api.ParseMode(s); !errors.Is(err, api.ErrConfig) {
			t.Errorf("ParseMode(%q)：%v，要 ErrConfig", s, err)
		}
	}
	for m, want := range map[api.Mode][2]bool{api.ModeBoth: {true, true}, api.ModeOfficial: {false, true}, api.ModeDemo: {true, false}} {
		if m.Demo() != want[0] || m.Official() != want[1] {
			t.Errorf("%q：收示範 %v、收正式 %v，要 %v", m, m.Demo(), m.Official(), want)
		}
	}
}

// 只正式（SM4、SM5）：示範人物與示範登入不存在（404），info 寫明這一份不收示範登入；正式帳號照常登入。
func TestOfficialModeHasNoDemo(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, func(c *api.Config) { c.Mode, c.Accounts = api.ModeOfficial, accounts })
	wantStatus(t, h.call(http.MethodGet, "/v1/demo/personas", "", nil), http.StatusNotFound, "not_found")
	wantStatus(t, h.call(http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "support"}), http.StatusNotFound, "not_found")
	if info := h.call(http.MethodGet, "/v1/info", "", nil); info.body["demo"] != false || info.body["sign_in"] != true {
		t.Errorf("只正式的 info %s：demo 要 false、sign_in 要 true", info.raw)
	}
	if r := h.call(http.MethodPost, "/v1/sessions", "", map[string]string{"account": string(accounts[0].ID), "key": key(1)}); r.status != http.StatusCreated {
		t.Errorf("只正式：正式帳號登入 %d %s", r.status, r.raw)
	}
}

// 只示範（SM2、SM3、SM5）：示範登入照常，info 寫明收示範登入、沒有正式帳號；帶正式帳號的設定建不起來。
func TestDemoModeHasNoAccounts(t *testing.T) {
	t.Parallel()
	for _, env := range []api.Env{api.EnvNext, api.EnvProd} {
		h := newHarness(t, env, func(c *api.Config) { c.Mode = api.ModeDemo })
		h.login("support")
		if info := h.call(http.MethodGet, "/v1/info", "", nil); info.body["demo"] != true || info.body["sign_in"] != false {
			t.Errorf("%s 只示範的 info %s：demo 要 true、sign_in 要 false", env, info.raw)
		}
		wantStatus(t, h.call(http.MethodPost, "/v1/sessions", "", map[string]string{"account": string(accounts[0].ID), "key": key(1)}), http.StatusNotFound, "not_found")
	}
	cfg := api.Config{Service: stubService{}, Env: api.EnvNext, Mode: api.ModeDemo, Clock: &clock{}, Accounts: accounts[:1], Games: []api.Game{{ID: baccarat, Name: "百家樂"}}}
	if _, err := api.New(cfg); !errors.Is(err, api.ErrConfig) {
		t.Errorf("只示範帶正式帳號：%v，要 ErrConfig", err)
	}
	cfg.Mode = "both"
	cfg.Accounts = nil
	if _, err := api.New(cfg); !errors.Is(err, api.ErrConfig) {
		t.Errorf("不認得的模式：%v，要 ErrConfig", err)
	}
}

// 沒設模式（SM7）：和現在一樣兩種身分並存，info 的 demo 是 true。
func TestBothModeKeepsDemo(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, func(c *api.Config) { c.Accounts = accounts })
	h.login("support")
	if info := h.call(http.MethodGet, "/v1/info", "", nil); info.body["demo"] != true || info.body["sign_in"] != true {
		t.Errorf("沒設模式的 info %s：demo、sign_in 都要 true", info.raw)
	}
}

// 網址前綴跟著模式（驗收 b-gm-demo-service DS3）：示範那一份是 /gm-demo/，只正式與兩種並存是 /gm/；前綴就是服務名稱，站台照它轉送。
func TestModeBase(t *testing.T) {
	t.Parallel()
	for m, want := range map[api.Mode]string{api.ModeDemo: "/gm-demo/", api.ModeOfficial: "/gm/", api.ModeBoth: "/gm/"} {
		if got := m.Base(); got != want {
			t.Errorf("模式 %q 的前綴是 %q，要 %q", m, got, want)
		}
	}
}
