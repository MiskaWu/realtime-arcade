//go:build integration

package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/opsstats"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var drillKey = strings.Repeat("d", 32) // 明顯是假的值，秘密掃描不會當成金鑰

func drillConfig() config.Config {
	c := statsConfig()
	c.DrillKeys = [][]byte{[]byte(drillKey)}
	return c
}

// who 是統計的一組玩家維度：真人，或某次演練的某個族群。
type who struct {
	bot           bool
	drill, cohort string
}

// totals 是 bot 端自己記的押注與拿回的積分（含本金）。
type totals struct{ wager, payout int64 }

// 驗收 D7（platform/opsmetrics/SPEC.md §3、驗收 F2）：演練登入的 bot 與真人同時玩，統計依玩家種類、演練與族群分組，
// 每一列都等於那一組玩家自己記的押注與派彩。族群跨演練分布（d1 有 a 與 b、d2 也有 a），把演練與族群接反就對不上。
func TestDrillBotsSplitInStats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, err := New(t.Context(), drillConfig(), slog.New(slog.DiscardHandler), clock.Real{}, "l3")
		if err != nil {
			t.Fatal(err)
		}
		a.Start(t.Context())
		mux := http.NewServeMux()
		mux.Handle(prefix+"/", http.StripPrefix(prefix, a.Handler()))
		srv := httptest.NewTestServer(t, mux)
		start := time.Now()
		groups := []who{{}, {true, "d1", "a"}, {true, "d1", "b"}, {true, "d2", "a"}}
		var (
			mu   sync.Mutex
			want = map[who]totals{}
			wg   sync.WaitGroup
		)
		for i, g := range groups {
			// 記憶體網路的測試伺服器收任何位址：用本機位址，演練憑證才送得出去（只送到 https 或本機）
			cli := &botclient.Client{Base: "http://127.0.0.1" + prefix, HTTP: srv.Client()}
			if g.bot {
				cli.Drill = &botclient.Drill{Key: drillKey, ID: g.drill, Cohort: g.cohort}
			}
			for b := range 2 {
				wg.Go(func() {
					for n := range 2 {
						res, err := cli.PlayOne(t.Context(), fmt.Sprintf("D7-%d-%d-%d", i, b, n), pb.Area_AREA_BANKER, uint32(20*(i+1)))
						if err != nil {
							t.Errorf("%+v 的第 %d 個 bot 第 %d 局：%v", g, b, n, err)
							return
						}
						mu.Lock()
						w := want[g]
						w.wager += int64(res.Amount)
						w.payout += int64(res.After) - int64(res.Before) + int64(res.Amount)
						want[g] = w
						mu.Unlock()
					}
				})
			}
		}
		wg.Wait()
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatalf("關機：%v", err)
		}

		from := start.Truncate(time.Minute).Add(-time.Hour)
		res, err := a.StatsBackend().Query(t.Context(), &ops.QueryStatsRequest{
			InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from.UnixMilli(), ToUnixMs: from.Add(24 * time.Hour).UnixMilli(), Bucket: ops.Bucket_BUCKET_ALL,
			GroupBy: []ops.Dimension{ops.Dimension_DIMENSION_PLAYER_KIND, ops.Dimension_DIMENSION_DRILL_ID, ops.Dimension_DIMENSION_BOT_COHORT},
		}, opsmetrics.Exclusion{})
		if err != nil {
			t.Fatalf("統計查詢：%v", err)
		}
		got := map[who]totals{}
		for _, r := range res.GetEconomyRows() {
			d := r.GetDimensions()
			g := who{d.GetPlayerKind() == ops.PlayerKind_PLAYER_KIND_BOT, d.GetDrillId(), d.GetBotCohort()}
			got[g] = totals{r.GetValues().GetWagerTotal(), r.GetValues().GetPayoutTotal()}
		}
		if len(got) != len(want) {
			t.Fatalf("統計的列 %+v，bot 端 %+v", got, want)
		}
		for g, w := range want {
			if got[g] != w {
				t.Errorf("%+v：統計 %+v，bot 端 %+v", g, got[g], w)
			}
		}
	})
}
