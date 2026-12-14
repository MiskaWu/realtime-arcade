package main

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

func lookupOf(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		return v, ok
	}
}

// 正式環境（沒設 MR_STAGE，或明寫 prod）照舊只開唯讀示範頁：沒有 API、沒有登入、只收讀取（G5，正式站維持關閉寫入）。
func TestProdKeepsReadOnlyPage(t *testing.T) {
	prodUnit := map[string]string{"MR_ADDR": "0.0.0.0:8080", "MR_SHUTDOWN_TIMEOUT_MS": "10000", "MR_TRUSTED_PROXIES": "172.30.0.2"} // 現在的部署單元
	for _, kv := range []map[string]string{{}, {"MR_STAGE": "prod"}, prodUnit} {
		s, err := newService(t.Context(), slog.Default(), lookupOf(kv))
		if err != nil {
			t.Fatal(err)
		}
		if s.app != nil {
			t.Errorf("%v：正式環境不該起 GM 服務", kv)
		}
		if code, _, _ := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusNotFound {
			t.Errorf("%v：/v1/info %d，要 404", kv, code)
		}
		if code, _, _ := do(t, s.handler, http.MethodPost, "/v1/demo/sessions"); code != http.StatusMethodNotAllowed {
			t.Errorf("%v：示範登入 %d，要 405", kv, code)
		}
		if code, _, body := do(t, s.handler, http.MethodGet, "/"); code != http.StatusOK || !strings.Contains(body, "<html") {
			t.Errorf("%v：頁面 %d", kv, code)
		}
	}
}

// 本機與預備環境起 GM 服務：API 在 /v1/（edge 剝掉 /gm 前綴），頁面與樣式表掛在同一個埠，健康檢查打服務的（停止時轉 503）。
func TestStagingServesAPIAndPage(t *testing.T) {
	s, err := newService(t.Context(), slog.Default(), lookupOf(map[string]string{"MR_STAGE": "next"}))
	if err != nil {
		t.Fatal(err)
	}
	if s.app == nil {
		t.Fatal("預備環境要起 GM 服務")
	}
	if code, _, body := do(t, s.handler, http.MethodGet, "/v1/info"); code != http.StatusOK || !strings.Contains(body, `"writes":true`) || !strings.Contains(body, `"env":"next"`) {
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

// 不認得的環境、或預備環境的設定不合規定：起不來，不猜。
func TestBadEnvFailsToStart(t *testing.T) {
	for name, kv := range map[string]map[string]string{
		"不認得的環境":    {"MR_STAGE": "dev"},
		"正式環境接遊戲":   {"MR_STAGE": "prod", "MR_GM_BACCARAT_PORT": "9200"},
		"預備環境的設定不對": {"MR_STAGE": "next", "MR_ADMIN_ADDR": "0.0.0.0:9090"},
	} {
		if _, err := newService(t.Context(), slog.Default(), lookupOf(kv)); err == nil {
			t.Errorf("%s：要起不來", name)
		}
	}
}
