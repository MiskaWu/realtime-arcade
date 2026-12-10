package main

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 監聽位址讀 MR_ADDR（部署單元給 0.0.0.0:8080）；沒設時只聽本機，免得本機試跑時對外開埠。
func TestListenAddr(t *testing.T) {
	cases := map[string]string{"0.0.0.0:8080": "0.0.0.0:8080", "": "127.0.0.1:8080"}
	for env, want := range cases {
		got := listenAddr(func(k string) string {
			if k == "MR_ADDR" {
				return env
			}
			return ""
		})
		if got != want {
			t.Errorf("MR_ADDR=%q 時應該聽 %q，得到 %q", env, want, got)
		}
	}
}

// 信任的代理讀 MR_TRUSTED_PROXIES（部署單元給 edge-caddy 的固定位址）；格式不對就不啟動。
func TestTrustedProxies(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "MR_TRUSTED_PROXIES" {
				return v
			}
			return ""
		}
	}
	got, err := trustedProxies(env("172.30.0.2"))
	if err != nil || len(got) != 1 || got[0].String() != "172.30.0.2" {
		t.Fatalf("MR_TRUSTED_PROXIES=172.30.0.2 應該讀到一個位址，得到 %v %v", got, err)
	}
	if got, err := trustedProxies(env("")); err != nil || len(got) != 0 {
		t.Errorf("沒設時是不在代理後面，得到 %v %v", got, err)
	}
	if _, err := trustedProxies(env("edge-caddy")); err == nil {
		t.Error("寫成名稱應該拒收")
	}
}

// 接線（L-604）：組好的服務真的把 MR_TRUSTED_PROXIES 交給限流。從 edge 連進來、帶不同 X-Real-IP 的訪客各自一桶；
// 讀了變數卻沒傳下去時，所有人都算成 edge 一個來源，第二位訪客會跟著拿 429。
func TestAppLimitsPerVisitorBehindEdge(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), func(k string) string {
		if k == "MR_TRUSTED_PROXIES" {
			return "172.30.0.2"
		}
		return ""
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hit := func(realIP string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, base, nil)
		req.RemoteAddr = "172.30.0.2:40000"
		req.Header.Set("X-Real-IP", realIP)
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec.Code
	}
	limited := false
	for range 1000 {
		if hit("203.0.113.7") == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("同一位訪客連打 1000 次都沒被限流")
	}
	if c := hit("203.0.113.8"); c == http.StatusTooManyRequests {
		t.Errorf("edge 帶來的另一位訪客要有自己的桶，得到 %d", c)
	}
}

func envOf(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }

// page 刷新一次後取公開頁的內容。
func page(t *testing.T, a app) string {
	t.Helper()
	a.srv.SetView(a.ref.Build(t.Context(), backoffice.RealNow()))
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, base, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("公開頁應該是 200，得到 %d", rec.Code)
	}
	b, _ := io.ReadAll(rec.Result().Body)
	return string(b)
}

// 驗收 BR4：MR_STAGE 選模式。沒設或 prod 是示範模式（ADR-0006 決策 5：正式環境還沒有到遊戲的連線）；
// next 讀內嵌的預備站設定跑正式模式；其他值不啟動。預備站要有合格式的 MR_BUILD_VERSION（裁決 D-2026-12-11-D-01）。
func TestStageSelectsMode(t *testing.T) {
	for _, stage := range []string{"", "prod"} {
		a, err := newApp(slog.New(slog.DiscardHandler), envOf(map[string]string{"MR_STAGE": stage}), t.TempDir())
		if err != nil {
			t.Fatalf("MR_STAGE=%q 應該啟動示範模式：%v", stage, err)
		}
		if body := page(t, a); !strings.Contains(body, backoffice.DemoNotice) {
			t.Errorf("MR_STAGE=%q 應該是示範模式，頁面沒有示範標示", stage)
		}
	}
	for _, stage := range []string{"staging", "next "} {
		if _, err := newApp(slog.New(slog.DiscardHandler), envOf(map[string]string{"MR_STAGE": stage, "MR_BUILD_VERSION": "sha-1a2b3c4"}), t.TempDir()); err == nil {
			t.Errorf("MR_STAGE=%q 不是認得的環境，應該不啟動", stage)
		}
	}
	for _, v := range []string{"", "dev", "unknown", "v1.0.1"} {
		if _, err := newApp(slog.New(slog.DiscardHandler), envOf(map[string]string{"MR_STAGE": "next", "MR_BUILD_VERSION": v}), t.TempDir()); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("預備站的 MR_BUILD_VERSION=%q 應該不啟動，得到 %v", v, err)
		}
	}
}

// 驗收 BR4：預備站的正式模式沒有示範標示；三款的開關都還關著，各自顯示「檢查中」，沒有任何數字；
// 頁面寫明只顯示目前部署版本上的演練（SPEC §11 預備環境的寫法）。開關都關著時不讀憑據、不連任何遊戲。
func TestLiveModeHasNoDemoLabel(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), envOf(map[string]string{"MR_STAGE": "next", "MR_BUILD_VERSION": "sha-1a2b3c4"}), t.TempDir())
	if err != nil {
		t.Fatalf("預備站應該啟動：%v", err)
	}
	body := page(t, a)
	for _, s := range []string{backoffice.DemoNotice, "示範", "契約替身"} {
		if strings.Contains(body, s) {
			t.Errorf("正式模式不應該出現 %q", s)
		}
	}
	for _, s := range []string{"搶記憶體", "老虎機", "百家樂", "目前部署版本（sha-1a2b3c4）", "目前沒有公開中的遊戲。"} {
		if !strings.Contains(body, s) {
			t.Errorf("頁面應該有 %q", s)
		}
	}
	if n := strings.Count(body, "檢查中"); n < 3 {
		t.Errorf("三款都還沒開放，應該各標「檢查中」，只找到 %d 次", n)
	}
}
