package app

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
)

// GM 端點只在 GM 埠：GM 埠上沒有 /metrics 與 /debug/pprof，管理埠與公開埠打 GM 路徑都是 404（protocol.md §8）。
func TestGMPortRoutes(t *testing.T) {
	t.Parallel()
	const tok = "app-test-gm-token-0123456789abcdef"
	const balance = "/internal/gm/v1/balance?player=a"
	for _, c := range []struct {
		name  string
		token string
		gm    int
	}{{"沒設權杖", "", http.StatusNotFound}, {"設了權杖", tok, http.StatusOK}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, err := New(t.Context(), config.Config{
				JWTSecret: []byte("app-test-jwt-secret-0123456789abcdef"), GuestPerMin: 10, GMToken: []byte(c.token),
			}, slog.New(slog.DiscardHandler), clock.Real{}, "test")
			if err != nil {
				t.Fatal(err)
			}
			get := func(h http.Handler, path string) int {
				r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
				r.Header.Set("Authorization", "Bearer "+tok)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w.Code
			}
			for _, p := range []struct {
				port string
				h    http.Handler
				path string
				want int
			}{
				{"GM 埠", a.gm.Handler, balance, c.gm},
				{"GM 埠", a.gm.Handler, "/metrics", http.StatusNotFound},
				{"GM 埠", a.gm.Handler, "/debug/pprof/", http.StatusNotFound},
				{"GM 埠", a.gm.Handler, "/debug/pprof/cmdline", http.StatusNotFound},
				{"管理埠", a.admin.Handler, balance, http.StatusNotFound},
				{"管理埠", a.admin.Handler, "/metrics", http.StatusOK},
				{"管理埠", a.admin.Handler, "/debug/pprof/", http.StatusOK},
				{"公開埠", a.Handler(), balance, http.StatusNotFound},
			} {
				if got := get(p.h, p.path); got != p.want {
					t.Errorf("%s %s 得到 %d，應為 %d", p.port, p.path, got, p.want)
				}
			}
		})
	}
}

// 記憶體帳本碰到上界的次數出現在指標上：玩家數上界 1 位、三位玩家輪流進來，就移除了兩位。
func TestLedgerMetrics(t *testing.T) {
	t.Parallel()
	led := ledger.NewMemoryWithLimits(ledger.Limits{KeepRounds: 1, MaxBets: 10, MaxPlayers: 1, MaxForgotten: 1})
	reg := prometheus.NewRegistry()
	registerLedger(reg, led)
	for _, p := range []ledger.PlayerID{"a", "b", "c"} {
		if err := led.Grant(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	if err := led.Seat(t.Context(), "c"); err != nil {
		t.Fatal(err)
	}
	if err := led.Grant(t.Context(), "d"); err == nil {
		t.Fatal("唯一的玩家在座時，新玩家應拿不到帳戶")
	}
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, mf := range mfs {
		got[mf.GetName()] = mf.GetMetric()[0].GetCounter().GetValue()
	}
	want := map[string]float64{
		"baccarat_ledger_evicted_players_total":        2,
		"baccarat_ledger_early_forgotten_rounds_total": 0,
		"baccarat_ledger_full_bets_total":              0,
		"baccarat_ledger_full_players_total":           1,
		"baccarat_ledger_full_adjust_keys_total":       0,
	}
	for name, v := range want {
		if g, ok := got[name]; !ok || g != v {
			t.Errorf("%s 應為 %v，得到 %v（有沒有這個指標：%v）", name, v, g, ok)
		}
	}
}
