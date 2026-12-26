package server

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// 示範的進入點（platform/gm-demo，驗收 b-gm-demo-service DS2）：只跑示範。MR_GM_MODE 沒設或 demo 才起得來；
// 正式帳號、稽核紀錄的資料夾、憑據、遊戲的 GM 監聽埠一概不收；起來之後帳號＋金鑰登入不存在。
func TestDemoCopyOnlyRunsDemo(t *testing.T) {
	t.Parallel()
	for _, kv := range []map[string]string{
		{},
		{"MR_STAGE": "prod"},
		{"MR_STAGE": "next"},
		{"MR_STAGE": "next", "MR_GM_MODE": "demo"},
		{"MR_GM_MODE": ""},
		{"MR_ADDR": "0.0.0.0:8080", "MR_SHUTDOWN_TIMEOUT_MS": "15000", "MR_TRUSTED_PROXIES": "172.30.0.2", "MR_STAGE": "prod", "GOMEMLIMIT": "96MiB"}, // 部署單元
	} {
		s, err := newService(t.Context(), slog.New(slog.DiscardHandler), Demo(), lookupOf(kv))
		if err != nil {
			t.Fatalf("%v：%v", kv, err)
		}
		if code, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusOK || !strings.Contains(body, `"demo":true`) || !strings.Contains(body, `"sign_in":false`) {
			t.Errorf("%v：/v1/info %d %s，要只有示範", kv, code, body)
		}
		if code, _ := send(t, s.handler, http.MethodPost, "/v1/sessions", `{"account":"ops-ming","key":"`+strings.Repeat("A", 43)+`"}`); code != http.StatusNotFound {
			t.Errorf("%v：帳號＋金鑰登入 %d，要 404", kv, code)
		}
		if code, body := send(t, s.handler, http.MethodPost, "/v1/demo/sessions", `{"persona":"operator"}`); code != http.StatusCreated {
			t.Errorf("%v：示範登入 %d %s，要 201", kv, code, body)
		}
	}
	for name, kv := range map[string]map[string]string{
		"只正式":      {"MR_GM_MODE": "official"},
		"兩種並存":     {"MR_GM_MODE": "both"},
		"不認得的模式":   {"MR_GM_MODE": "Demo"},
		"正式帳號":     {"MR_STAGE": "next", "MR_GM_ACCOUNTS": "/run/secrets/gm_accounts"},
		"稽核紀錄的資料夾": {"MR_STATE_DIR": "/var/lib/gm"},
		"憑據":       {"MR_STAGE": "next", "MR_SVC_BUNDLE": "/run/secrets/svc"},
		"接遊戲":      {"MR_STAGE": "next", "MR_PROJECT": "arcade-next", "MR_EDGE_NET": "172.30.0.0/24", "MR_GM_BACCARAT_PORT": "9200"},
	} {
		if _, err := newService(t.Context(), slog.New(slog.DiscardHandler), Demo(), lookupOf(kv)); err == nil {
			t.Errorf("%s：示範的進入點起來了，要拒絕", name)
		}
	}
}

// GM 的進入點（platform/gm，DS1）：沒設模式是只正式，示範身分不在這一份；設了 demo、both 照設的跑（本機與 L4）。
func TestGMCopyDefaultsToOfficial(t *testing.T) {
	t.Parallel()
	for _, kv := range []map[string]string{{}, {"MR_STAGE": "prod"}, {"MR_STAGE": "next"}} {
		s, err := newService(t.Context(), slog.New(slog.DiscardHandler), GM(), lookupOf(kv))
		if err != nil {
			t.Fatalf("%v：%v", kv, err)
		}
		if code, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusOK || !strings.Contains(body, `"demo":false`) {
			t.Errorf("%v：/v1/info %d %s，要沒有示範", kv, code, body)
		}
		if code, _, _ := do(t, s.handler, http.MethodGet, "/v1/demo/personas"); code != http.StatusNotFound {
			t.Errorf("%v：示範人物 %d，要 404", kv, code)
		}
		if code, _, body := do(t, s.handler, http.MethodGet, "/gm/"); code != http.StatusOK || !strings.Contains(body, `id="demo-link" href="/gm-demo/"`) {
			t.Errorf("%v：頁面 %d，要有連到示範那一份的按鈕", kv, code)
		}
	}
	for mode, demo := range map[string]string{"demo": `"demo":true`, "both": `"demo":true`, "official": `"demo":false`} {
		s, err := newService(t.Context(), slog.New(slog.DiscardHandler), GM(), lookupOf(map[string]string{"MR_GM_MODE": mode}))
		if err != nil {
			t.Fatalf("%s：%v", mode, err)
		}
		if _, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); !strings.Contains(body, demo) {
			t.Errorf("%s：/v1/info %s，要 %s", mode, body, demo)
		}
	}
}

// 網址前綴跟著模式（DS3）：示範那一份在 /gm-demo/（自己的服務），頁面的樣式表、腳本與 API 都指到那裡；
// 直接連服務時 /gm-demo 轉到 /gm-demo/、/gm/ 是 404；edge 剝掉前綴轉進來的 / 是頁面。只正式與兩種並存在 /gm/。
func TestBaseFollowsMode(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		copy       Copy
		mode, base string
		other      string
	}{
		{Demo(), "", "/gm-demo/", "/gm/"},
		{GM(), "demo", "/gm-demo/", "/gm/"},
		{GM(), "", "/gm/", "/gm-demo/"},
		{GM(), "both", "/gm/", "/gm-demo/"},
	} {
		at := c.mode + "@" + c.base
		s, err := newService(t.Context(), slog.New(slog.DiscardHandler), c.copy, lookupOf(map[string]string{"MR_GM_MODE": c.mode}))
		if err != nil {
			t.Fatalf("%s：%v", at, err)
		}
		for _, path := range []string{c.base, "/"} {
			code, _, body := do(t, s.handler, http.MethodGet, path)
			if code != http.StatusOK {
				t.Fatalf("%s：%s 回 %d", at, path, code)
			}
			for _, want := range []string{`href="` + c.base + `static/style.css"`, `src="` + c.base + `static/console.js"`, `data-api="` + c.base + `v1/"`} {
				if !strings.Contains(body, want) {
					t.Errorf("%s：%s 的頁面少了 %s", at, path, want)
				}
			}
			if strings.Contains(body, `"`+c.other+`static/`) || strings.Contains(body, `"`+c.other+`v1/`) {
				t.Errorf("%s：%s 的頁面指到別的前綴 %s", at, path, c.other)
			}
		}
		for _, f := range []string{"static/style.css", "static/console.js", "static/office-header.webp", "readyz", "healthz"} {
			if code, _, _ := do(t, s.handler, http.MethodGet, c.base+f); code != http.StatusOK {
				t.Errorf("%s：%s%s 回 %d，要 200", at, c.base, f, code)
			}
		}
		if code, hdr, _ := do(t, s.handler, http.MethodGet, strings.TrimSuffix(c.base, "/")); code != http.StatusPermanentRedirect || hdr.Get("Location") != c.base {
			t.Errorf("%s：少了結尾斜線回 %d %q，要 308 到 %s", at, code, hdr.Get("Location"), c.base)
		}
		if code, _, _ := do(t, s.handler, http.MethodGet, c.other); code != http.StatusNotFound {
			t.Errorf("%s：別的前綴 %s 回 %d，要 404", at, c.other, code)
		}
		// 頁面的腳本照 data-api 打 <前綴>v1/：直接連服務時由服務剝掉前綴交給 API（經 edge 時前綴已剝掉，打的是 /v1/）。
		// 前綴只有一個來源，頁面上寫的和服務剝的不會分岔（B5 的 L4 抓到過：示範的頁面打 /gm-demo/v1/ 落到 404）
		for _, path := range []string{c.base + "v1/info", "/v1/info"} {
			if code, _, body := do(t, s.handler, http.MethodGet, path); code != http.StatusOK || !strings.Contains(body, `"demo":`) {
				t.Errorf("%s：%s 回 %d %q，要 API 的 200", at, path, code, body)
			}
		}
		if code, _, _ := do(t, s.handler, http.MethodGet, c.other+"v1/info"); code != http.StatusNotFound {
			t.Errorf("%s：別的前綴的 API %sv1/info 回 %d，要 404", at, c.other, code)
		}
	}
}
