package app

import (
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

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
		"baccarat_ledger_busy_adjust_keys_total":       0,
	}
	for name, v := range want {
		if g, ok := got[name]; !ok || g != v {
			t.Errorf("%s 應為 %v，得到 %v（有沒有這個指標：%v）", name, v, g, ok)
		}
	}
}

// 每來源上限的計數出現在指標上（protocol.md §5.3）：拒絕依原因、擠掉依範圍分開，登入被擋的次數與表裡的來源數也看得到。
func TestSourceLimitMetrics(t *testing.T) {
	t.Parallel()
	conns, err := sourcelimit.NewConns(sourcelimit.ConnConfig{PerSource: 1, Pending: 4, MaxSources: 4, BlockPending: 4, BlockSources: 4})
	if err != nil {
		t.Fatal(err)
	}
	src := netip.MustParseAddr("198.51.100.7")
	tk, err := conns.Acquire(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tk.Release()
	if _, err = conns.Acquire(src); !errors.Is(err, sourcelimit.ErrPerSource) {
		t.Fatalf("同一來源的第二條：%v，要 ErrPerSource", err)
	}
	guests, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: 1, Per: time.Minute, MaxKeys: 4})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	guests.Allow(src, now)
	guests.Allow(src, now)
	drillFails, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: 2, Per: time.Minute, MaxKeys: 4})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		drillFails.Allow(src, now)
	}
	drillFails.Allow(netip.MustParseAddr("198.51.100.8"), now)

	reg := prometheus.NewRegistry()
	registerSourceLimit(reg, conns, guests, drillFails)
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			var name strings.Builder
			name.WriteString(mf.GetName())
			for _, l := range m.GetLabel() {
				name.WriteString("{" + l.GetName() + "=" + l.GetValue() + "}")
			}
			got[name.String()] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
		}
	}
	want := map[string]float64{
		"baccarat_sourcelimit_sources":                              0,
		"baccarat_sourcelimit_blocks":                               1,
		"baccarat_sourcelimit_conns":                                1,
		"baccarat_sourcelimit_pending":                              1,
		"baccarat_sourcelimit_rejected_total{reason=per_source}":    1,
		"baccarat_sourcelimit_rejected_total{reason=block_sources}": 0,
		"baccarat_sourcelimit_rejected_total{reason=sources}":       0,
		"baccarat_sourcelimit_rejected_total{reason=conns}":         0,
		"baccarat_sourcelimit_evicted_total{scope=block}":           0,
		"baccarat_sourcelimit_evicted_total{scope=global}":          0,
		"baccarat_guest_login_sources":                              1,
		"baccarat_guest_login_limited_total":                        1,
		"baccarat_guest_login_dropped_total":                        0,
		"baccarat_drill_login_fail_sources":                         2,
		"baccarat_drill_login_limited_total":                        1,
		"baccarat_drill_login_dropped_total":                        0,
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s = %v（有沒有：%v），要 %v", k, g, ok, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("指標有 %d 個，要 %d 個：%v", len(got), len(want), got)
	}
}

// 同一區塊的座位上限要在 1 到全桌座位數之間（table.md §3 SEATS_PER_BLOCK）；0 表示沒給、用規格值。超出範圍啟動失敗。
func TestSeatsPerBlockUpTo(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		seats int
		err   error
	}{{0, nil}, {1, nil}, {table.Seats, nil}, {table.Seats + 1, config.ErrInvalid}, {-1, config.ErrInvalid}} {
		cfg := config.Config{
			JWTSecret: []byte("unit-test-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: time.Second, SeatsPerBlock: tt.seats,
			Conn: config.ConnLimits{PerSource: 4, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 8},
		}
		if _, err := New(t.Context(), cfg, slog.New(slog.DiscardHandler), clock.Real{}, "unit"); !errors.Is(err, tt.err) {
			t.Errorf("SeatsPerBlock %d：%v，要 %v", tt.seats, err, tt.err)
		}
	}
}
