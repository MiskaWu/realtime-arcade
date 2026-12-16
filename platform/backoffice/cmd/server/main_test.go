package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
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
	a, err := newApp(slog.New(slog.DiscardHandler), hostOf(func(k string) string {
		if k == "MR_TRUSTED_PROXIES" {
			return "172.30.0.2"
		}
		return ""
	}), t.TempDir())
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

// hostOf 是只有環境變數的主機：沒有任何檔案（讀內部連線的憑據會失敗），時鐘是 svclinktest 的固定時刻。
func hostOf(getenv func(string) string) backoffice.LinkEnv {
	return backoffice.LinkEnv{
		Getenv:   getenv,
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
		Now:      svclinktest.Now,
	}
}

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
		a, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(map[string]string{"MR_STAGE": stage})), t.TempDir())
		if err != nil {
			t.Fatalf("MR_STAGE=%q 應該啟動示範模式：%v", stage, err)
		}
		if body := page(t, a); !strings.Contains(body, backoffice.DemoNotice) {
			t.Errorf("MR_STAGE=%q 應該是示範模式，頁面沒有示範標示", stage)
		}
	}
	for _, stage := range []string{"staging", "next "} {
		if _, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(map[string]string{"MR_STAGE": stage, "MR_BUILD_VERSION": "sha-1a2b3c4"})), t.TempDir()); err == nil {
			t.Errorf("MR_STAGE=%q 不是認得的環境，應該不啟動", stage)
		}
	}
	for _, v := range []string{"", "dev", "unknown", "v1.0.1"} {
		if _, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(map[string]string{"MR_STAGE": "next", "MR_BUILD_VERSION": v})), t.TempDir()); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("預備站的 MR_BUILD_VERSION=%q 應該不啟動，得到 %v", v, err)
		}
	}
}

// 驗收 BR4：預備站的正式模式沒有示範標示；三款都還沒有公開的資料，各自顯示一個狀態、沒有任何數字；
// 頁面寫明只顯示目前部署版本上的演練（SPEC §11 預備環境的寫法）。
// 驗收 BR13、BR15：預備站設定打開了百家樂與老虎機，後台讀部署掛的內部連線憑據與兩款各自的營運金鑰（部署的依環境設定 deploy/bundle/secrets.tsv）；
// 少了任何一樣就不啟動，不會默默少問一款。這裡連不到遊戲（名稱查不到），頁面照舊沒有數字。
func TestLiveModeHasNoDemoLabel(t *testing.T) {
	ca := svclinktest.NewCA(t)
	key := strings.Repeat("k", opsmetrics.MinKeyBytes)
	env := map[string]string{"MR_STAGE": "next", "MR_BUILD_VERSION": "sha-1a2b3c4", "MR_OPS_KEY_BACCARAT": key, "MR_OPS_KEY_SLOTS": key}
	host := hostOf(envOf(env))
	host.ReadFile = func(p string) ([]byte, error) {
		if p != "/run/secrets/svc" {
			return nil, os.ErrNotExist
		}
		return ca.PEM(t, "backoffice.arcade-next.internal", svclink.RoleClient), nil
	}
	host.Resolve = func(context.Context, string, uint16) ([]netip.AddrPort, error) {
		return nil, errors.New("查無此名")
	}

	noFile := host
	noFile.ReadFile = hostOf(envOf(env)).ReadFile
	if _, err := newApp(slog.New(slog.DiscardHandler), noFile, t.TempDir()); err == nil {
		t.Error("打開了遊戲卻沒有內部連線的憑據，應該不啟動")
	}
	for _, missing := range []string{"MR_OPS_KEY_BACCARAT", "MR_OPS_KEY_SLOTS"} {
		e := maps.Clone(env)
		delete(e, missing)
		noKey := hostOf(envOf(e))
		noKey.ReadFile = host.ReadFile
		if _, err := newApp(slog.New(slog.DiscardHandler), noKey, t.TempDir()); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("打開的遊戲少了一把營運金鑰（%s），應該不啟動，得到 %v", missing, err)
		}
	}

	a, err := newApp(slog.New(slog.DiscardHandler), host, t.TempDir())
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
	// 每款恰好一個狀態、都沒有數字：沒打開的搶記憶體「還在檢查」；打開的百家樂與老虎機連不到，「這次沒拿到完整資料」
	for s, want := range map[string]int{"這款遊戲還在檢查，暫不公開。": 1, "這次更新沒拿到完整的資料，為了不顯示錯的數字先隱藏，下次更新會再試。": 2} {
		if n := strings.Count(body, s); n != want {
			t.Errorf("「%s」應該出現 %d 次（每款一次），得到 %d 次", s, want, n)
		}
	}
}
