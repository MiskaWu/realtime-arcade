package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// 頁面的處理者（每個環境同一份）：edge 把 /gm 前綴剝掉再轉進來，健康檢查打根路徑的 /readyz、/healthz（部署的接法照營運後台 #160）。

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	p, err := renderPage(api.EnvNext, api.ModeBoth)
	if err != nil {
		t.Fatal(err)
	}
	return newHandler(p, func() bool { return false })
}

func do(t *testing.T, h http.Handler, method, target string) (int, http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, rec.Result().Header, string(body)
}

func TestHealthAtRoot(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/readyz", "/healthz", "/gm/readyz", "/gm/healthz"} {
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			if code, _, _ := do(t, h, m, p); code != http.StatusOK {
				t.Errorf("%s %s 應該回 200，得到 %d", m, p, code)
			}
		}
	}
}

// 剝過前綴（edge 轉來的）與沒剝的（直接連服務）都拿得到頁面與樣式表，頁面裡的連結帶 /gm/。
func TestPageWithAndWithoutPrefix(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/", "/gm/", "/?x=1", "/gm/?x=1"} {
		code, hdr, body := do(t, h, http.MethodGet, p)
		if code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
			t.Errorf("%s 應該回頁面，得到 %d %s", p, code, hdr.Get("Content-Type"))
			continue
		}
		if !strings.Contains(body, `href="/gm/static/style.css"`) {
			t.Errorf("%s 的頁面沒有連到 /gm/static/style.css", p)
		}
	}
	for _, p := range []string{"/static/style.css", "/gm/static/style.css"} {
		if code, hdr, _ := do(t, h, http.MethodGet, p); code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/css") {
			t.Errorf("%s 應該回樣式表，得到 %d %s", p, code, hdr.Get("Content-Type"))
		}
	}
	if code, hdr, _ := do(t, h, http.MethodGet, "/gm"); code != http.StatusPermanentRedirect || hdr.Get("Location") != "/gm/" {
		t.Errorf("/gm 應該轉到 /gm/，得到 %d %q", code, hdr.Get("Location"))
	}
}

// 每個動作與角色都有中文名稱：權限表加了新的動作或角色，這裡會先紅。
func TestEveryActionAndRoleHasLabel(t *testing.T) {
	for _, a := range gm.Actions() {
		if actionLabels[a] == "" {
			t.Errorf("動作 %s 沒有名稱", a)
		}
	}
	for _, r := range gm.Roles() {
		if roleLabels[r] == "" || roleNotes[r] == "" {
			t.Errorf("角色 %s 沒有名稱或「能做什麼」的一句（示範身分入口的按鈕用）", r)
		}
	}
}

// 每個拒絕原因、結果、申請事件與申請狀態都有中文名稱：服務加了新的拒絕原因，這裡會先紅（gm.Codes 列出全部）。
func TestEveryCodeAndStateHasLabel(t *testing.T) {
	for _, c := range gm.Codes() {
		if codeLabels[c] == "" {
			t.Errorf("拒絕原因 %s 沒有名稱", c)
		}
	}
	for _, o := range []gm.Outcome{gm.OutcomeDone, gm.OutcomePending, gm.OutcomeRefused, gm.OutcomeApplying} {
		if outcomeLabels[o] == "" {
			t.Errorf("結果 %s 沒有名稱", o)
		}
	}
	for _, e := range []gm.Event{gm.EventApproving, gm.EventApproved, gm.EventRejected, gm.EventFailed, gm.EventExpired} {
		if eventLabels[e] == "" {
			t.Errorf("申請事件 %s 沒有名稱", e)
		}
	}
	for _, s := range []gm.RequestState{gm.StatePending, gm.StateApproving, gm.StateApproved, gm.StateRejected, gm.StateFailed, gm.StateExpired} {
		if stateLabels[s] == "" {
			t.Errorf("申請狀態 %s 沒有名稱", s)
		}
	}
}

func TestUnknownPathIs404(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/nope", "/gm/nope", "/gm/static/nope.css", "/gm/static/", "/gmx"} {
		if code, _, _ := do(t, h, http.MethodGet, p); code != http.StatusNotFound {
			t.Errorf("%s 應該回 404，得到 %d", p, code)
		}
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/", "/gm/", "/readyz", "/gm/static/style.css", "/nope"} {
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
			code, hdr, _ := do(t, h, m, p)
			if code != http.StatusMethodNotAllowed || hdr.Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s 應該回 405 並帶 Allow，得到 %d %q", m, p, code, hdr.Get("Allow"))
			}
		}
	}
}

// 回應帶安全標頭：腳本與連線只准同源（TestConsoleCSP）、不准外部資源、不准被別的網站嵌進框架。
func TestSecurityHeaders(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/gm/", "/gm/static/style.css", "/readyz", "/nope"} {
		_, hdr, _ := do(t, h, http.MethodGet, p)
		if got := hdr.Get("Content-Security-Policy"); got != csp {
			t.Errorf("%s 的 CSP 是 %q", p, got)
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s 少了安全標頭：%v", p, hdr)
		}
	}
}

// 關機的約定和遊戲伺服器相同（docs/backend.md §8 第 1 步）：排空時 /readyz 回 503，/healthz 與頁面照常。
func TestReadyzFailsWhileDraining(t *testing.T) {
	p, err := renderPage(api.EnvNext, api.ModeBoth)
	if err != nil {
		t.Fatal(err)
	}
	var draining atomic.Bool
	h := newHandler(p, draining.Load)
	if code, _, _ := do(t, h, http.MethodGet, "/readyz"); code != http.StatusOK {
		t.Fatalf("排空前 /readyz 應該回 200，得到 %d", code)
	}
	draining.Store(true)
	for _, p := range []string{"/readyz", "/gm/readyz"} {
		if code, _, _ := do(t, h, http.MethodGet, p); code != http.StatusServiceUnavailable {
			t.Errorf("排空時 %s 應該回 503，得到 %d", p, code)
		}
	}
	for _, p := range []string{"/healthz", "/gm/"} {
		if code, _, _ := do(t, h, http.MethodGet, p); code != http.StatusOK {
			t.Errorf("排空時 %s 應該照常回 200，得到 %d", p, code)
		}
	}
}

// 監聽位址讀 MR_ADDR，沒設只聽本機（驗收 GR7）。
func TestListenAddr(t *testing.T) {
	for want, kv := range map[string]map[string]string{
		"127.0.0.1:8080": {},
		"0.0.0.0:8080":   {"MR_ADDR": "0.0.0.0:8080"},
	} {
		s, err := newService(t.Context(), slog.New(slog.DiscardHandler), GM(), lookupOf(kv))
		if err != nil {
			t.Fatal(err)
		}
		if s.cfg.Addr != want {
			t.Errorf("%v：監聽 %q，要 %q", kv, s.cfg.Addr, want)
		}
	}
}
