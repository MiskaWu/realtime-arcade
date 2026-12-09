//go:build integration

package gameday

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// countingSeats 記下對帳讀了幾列，確認結果裡的列數真的來自伺服器的帳，不是 bot 自己對自己。
type countingSeats struct {
	SeatReader
	rows int
}

func (c *countingSeats) SeatsByPlayers(ctx context.Context, ids []string) ([]store.PlayerSeat, error) {
	rows, err := c.SeatReader.SeatsByPlayers(ctx, ids)
	c.rows = len(rows)
	return rows, err
}

const testPlan = `{
  "plan": 1, "game": "memory-rush", "scenario": "l3", "scenario_sha256": "test", "duration": "10s",
  "bots": [
    {"name": "gd-normal-1", "population": "normal", "seed": 1, "play": {"bet": 2, "min_gap": 6, "max_gap": 10}, "network": {}},
    {"name": "gd-whale-1", "population": "whale", "seed": 2, "play": {"bet": 5, "min_gap": 4, "max_gap": 4}, "network": {}},
    {"name": "gd-flaky-1", "population": "flaky", "seed": 3, "play": {"bet": 2, "min_gap": 6, "max_gap": 10},
     "network": {"send_delay_ms": [80, 400], "reconnect_every": "20s"}},
    {"name": "gd-malicious-1", "population": "malicious", "seed": 4,
     "play": {"bet": 2, "min_gap": 6, "max_gap": 10, "attacks": ["invalid_bet", "bad_angle", "stale_seq", "garbage"]},
     "network": {}, "malicious": {"every": "3s"}}
  ]
}`

// 四種族群同房打完一局：bot 自己記的帳和伺服器落庫的每一列都對得上；惡意輸入全被拒或關線，網路不穩的 bot 重連後照樣對得上。
func TestGamedayReconcilesAgainstStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plan, err := LoadPlan(strings.NewReader(testPlan))
		if err != nil {
			t.Fatal(err)
		}
		st := store.NewMemory()
		cfg := config.Config{
			JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), TestMode: true, GuestPerMin: 100,
			MatchWait: 3 * time.Second, HelloWait: 5 * time.Second, MaxRooms: 10, ShutdownTimeout: 120 * time.Second,
		}
		a, err := app.New(t.Context(), cfg, slog.New(slog.DiscardHandler), clock.Real{}, "l3", app.WithStore(st))
		if err != nil {
			t.Fatal(err)
		}
		a.Start(t.Context())
		srv := httptest.NewTestServer(t, a.Handler())
		t.Cleanup(func() {
			if err := a.Shutdown(context.Background()); err != nil {
				t.Errorf("shutdown: %v", err)
			}
			a.Close()
		})
		seats := &countingSeats{SeatReader: st}
		res, err := Run(t.Context(), Config{
			Base: srv.URL, HTTP: srv.Client(), DialHTTP: srv.Client(), Plan: plan, Seats: seats,
			Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.OK || res.Rows != 4 || res.DiffPoints != 0 || res.Duplicates != 0 {
			t.Fatalf("對帳應通過、4 列：%s\n%+v", res.Verdict, res)
		}
		if seats.rows != res.Rows {
			t.Errorf("伺服器回了 %d 列，結果卻寫對了 %d 列", seats.rows, res.Rows)
		}
		if res.Malicious.Sent == 0 || res.Malicious.Accepted != 0 || res.Malicious.Rejected+res.Malicious.Closed+res.Malicious.Unanswered != res.Malicious.Sent ||
			res.Malicious.Unanswered > 2 {
			t.Errorf("惡意輸入應全數被拒或關線：%+v", res.Malicious)
		}
		if res.Malicious.Closed == 0 {
			t.Errorf("亂碼應讓伺服器關線、bot 重連：%+v", res.Malicious)
		}
		if res.Reconnects < res.Malicious.Closed+3 {
			t.Errorf("網路不穩的 bot 每 10–30 秒重連一次，一局 90 秒應至少 3 次；重連共 %d、亂碼關線 %d", res.Reconnects, res.Malicious.Closed)
		}
		if res.Wagered == 0 || res.Ack.N == 0 {
			t.Errorf("應有押注與回覆時間：%+v", res)
		}
	})
}
