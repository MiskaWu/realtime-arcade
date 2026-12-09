package app

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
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
	}
	for name, v := range want {
		if g, ok := got[name]; !ok || g != v {
			t.Errorf("%s 應為 %v，得到 %v（有沒有這個指標：%v）", name, v, g, ok)
		}
	}
}
