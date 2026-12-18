package server

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func lookupOf(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		return v, ok
	}
}

// send 送一個帶 JSON 本文的請求。
func send(t *testing.T, h http.Handler, method, target, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body)))
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

// 正式環境的示範那一份（服務 gm-demo；沒設 MR_STAGE、明寫 prod、部署單元）跑和預備站同一個 GM 服務與主控台，只有示範身分
// （ADR-0005 決策 5、9；ADR-0007 B5 起是自己的服務）：示範登入照常、能寫，正式帳號登入不存在，頁面帶示範身分入口。
func TestProdServesDemoConsole(t *testing.T) {
	prodUnit := map[string]string{"MR_ADDR": "0.0.0.0:8080", "MR_SHUTDOWN_TIMEOUT_MS": "15000", "MR_TRUSTED_PROXIES": "172.30.0.2", "MR_STAGE": "prod"} // gm-demo 的部署單元
	for _, kv := range []map[string]string{{}, {"MR_STAGE": "prod"}, prodUnit} {
		s, err := newService(t.Context(), slog.Default(), Demo(), lookupOf(kv))
		if err != nil {
			t.Fatal(err)
		}
		if code, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusOK || !strings.Contains(body, `"env":"prod"`) || !strings.Contains(body, `"sign_in":false`) {
			t.Errorf("%v：/v1/info %d %s", kv, code, body)
		}
		if code, body := send(t, s.handler, http.MethodPost, "/v1/demo/sessions", `{"persona":"operator"}`); code != http.StatusCreated || !strings.Contains(body, `"demo":true`) {
			t.Errorf("%v：示範登入 %d %s，要 201", kv, code, body)
		}
		if code, _ := send(t, s.handler, http.MethodPost, "/v1/sessions", `{"account":"ops-ming","key":"`+strings.Repeat("A", 43)+`"}`); code != http.StatusNotFound {
			t.Errorf("%v：正式帳號登入 %d，要 404", kv, code)
		}
		if code, hdr, body := do(t, s.handler, http.MethodGet, "/gm-demo/"); code != http.StatusOK || !strings.Contains(body, `id="demo-entry"`) || hdr.Get("Content-Security-Policy") != csp {
			t.Errorf("%v：頁面 %d，要有示範身分入口", kv, code)
		}
	}
}

// 本機與預備環境：API 在 /v1/（edge 剝掉 /gm 前綴），頁面與樣式表掛在同一個埠，健康檢查打服務的（停止時轉 503）。
func TestStagingServesAPIAndPage(t *testing.T) {
	s, err := newService(t.Context(), slog.Default(), GM(), lookupOf(map[string]string{"MR_STAGE": "next"}))
	if err != nil {
		t.Fatal(err)
	}
	if code, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusOK || !strings.Contains(body, `"env":"next"`) {
		t.Errorf("/v1/info %d %s", code, body)
	}
	if code, _, body := do(t, s.handler, http.MethodGet, "/"); code != http.StatusOK || !strings.Contains(body, "<html") {
		t.Errorf("頁面 %d", code)
	}
	if code, _, _ := do(t, s.handler, http.MethodGet, "/static/style.css"); code != http.StatusOK {
		t.Errorf("樣式表 %d", code)
	}
	if code, _, _ := do(t, s.handler, http.MethodGet, "/readyz"); code != http.StatusOK {
		t.Errorf("就緒 %d", code)
	}
}

// 根路徑的 /readyz 歸 GM 服務，帶前綴直連的 /gm/readyz 落在頁面；兩個都跟著服務的排空狀態，停止後一起回 503。
func TestPageReadyzFollowsService(t *testing.T) {
	s, err := newService(t.Context(), slog.New(slog.DiscardHandler), GM(), lookupOf(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	ready := []string{"/readyz", "/gm/readyz"}
	for _, p := range ready {
		if code, _, _ := do(t, s.handler, http.MethodGet, p); code != http.StatusOK {
			t.Fatalf("啟動後 %s %d，要 200", p, code)
		}
	}
	var lc net.ListenConfig
	pub, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adm, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.app.Serve(ctx, pub, adm) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve：%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("停止之後 Serve 沒有返回")
	}
	for _, p := range ready {
		if code, _, _ := do(t, s.handler, http.MethodGet, p); code != http.StatusServiceUnavailable {
			t.Errorf("停止後 %s %d，要 503", p, code)
		}
	}
}

// 不認得的環境、正式環境給了正式帳號或接遊戲、設定不合規定：起不來，不猜。
func TestBadEnvFailsToStart(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"不認得的環境":    {"MR_STAGE": "dev"},
		"正式環境接遊戲":   {"MR_STAGE": "prod", "MR_GM_BACCARAT_PORT": "9200"},
		"正式環境給正式帳號": {"MR_GM_ACCOUNTS": "/run/secrets/gm_accounts"},
		"預備環境的設定不對": {"MR_STAGE": "next", "MR_ADMIN_ADDR": "0.0.0.0:9090"},
	} {
		if _, err := newService(t.Context(), slog.Default(), GM(), lookupOf(kv)); err == nil {
			t.Errorf("%s：要起不來", name)
		}
	}
}
