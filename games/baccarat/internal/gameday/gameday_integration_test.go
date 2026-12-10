//go:build integration

package gameday

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
)

// logBuf 是伺服器的 JSON 日誌：伺服器邊寫、對帳邊讀，所以要鎖。
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) open() (io.ReadCloser, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return io.NopCloser(bytes.NewReader(bytes.Clone(l.b.Bytes()))), nil
}

const testPlan = `{
  "plan": 1, "game": "baccarat", "scenario": "l3", "scenario_sha256": "test", "duration": "45s",
  "bots": [
    {"name": "gd-casual-1", "population": "casual", "seed": 1, "network": {},
     "play": {"bet_chance": 60, "bets_per_round": [1, 1], "stake_units": [1, 5], "areas": {"player": 45, "banker": 45, "tie": 10}}},
    {"name": "gd-normal-1", "population": "normal", "seed": 2, "network": {},
     "play": {"bet_chance": 100, "bets_per_round": [1, 3], "stake_units": [5, 25], "areas": {"player": 40, "banker": 50, "tie": 10}}},
    {"name": "gd-whale-1", "population": "whale", "seed": 3, "network": {},
     "play": {"bet_chance": 100, "bets_per_round": [2, 4], "stake_units": [50, 100], "areas": {"player": 50, "banker": 50}}},
    {"name": "gd-flaky-1", "population": "flaky", "seed": 4,
     "play": {"bet_chance": 100, "bets_per_round": [1, 3], "stake_units": [5, 25], "areas": {"player": 40, "banker": 50, "tie": 10}},
     "network": {"send_delay_ms": [80, 400], "reconnect_every": "15s"}},
    {"name": "gd-malicious-1", "population": "malicious", "seed": 5, "network": {},
     "play": {"bet_chance": 100, "bets_per_round": [1, 2], "stake_units": [1, 10], "areas": {"player": 50, "banker": 50},
              "attacks": ["bad_amount", "over_limit", "bad_area", "wrong_round", "dup_bet_id", "garbage"]},
     "malicious": {"every": "2s"}}
  ]
}`

// 五種族群同桌押兩三局：每一注依公開種子自己算的結算、每次回報的餘額、最後帳本的餘額、伺服器日誌的每局注數都對得上；
// 惡意輸入全被拒或關線，網路不穩的 bot 重連後照樣對得上。
func TestGamedayReconcilesAgainstServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plan, err := LoadPlan(strings.NewReader(testPlan))
		if err != nil {
			t.Fatal(err)
		}
		logs := &logBuf{}
		a, err := app.New(t.Context(), config.Config{
			JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 100, ShutdownTimeout: 40 * time.Second,
			// bot 都從同一個位址連：每來源的連線上限放寬到不會擋（protocol.md §5.3）
			Conn:           config.ConnLimits{PerSource: 1 << 14, Pending: 1 << 14, MaxSources: 1 << 14, BlockPending: 1 << 14, BlockSources: 1 << 14},
			SeatsPerSource: table.Seats, // 同一來源的座位上限也放寬到整桌（table.md §1）
		}, slog.New(slog.NewJSONHandler(logs, nil)), clock.Real{}, "l3")
		if err != nil {
			t.Fatal(err)
		}
		a.Start(t.Context())
		srv := httptest.NewTestServer(t, a.Handler())
		t.Cleanup(func() {
			if err := a.Shutdown(context.Background()); err != nil {
				t.Errorf("關機：%v", err)
			}
		})
		res, err := Run(t.Context(), Config{
			Base: srv.URL, HTTP: srv.Client(), Plan: plan, Clock: clock.Real{}, Logger: slog.New(slog.DiscardHandler), ServerLog: logs.open,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s；局 %d、注額 %d、拿回 %d、重連 %d、補帳 %d、惡意 %+v、回覆 %+v", res.Verdict, res.Rounds, res.Wagered, res.Returned, res.Reconnects, res.GapRebases, res.Malicious, res.Ack)
		if !res.OK || res.DiffPoints != 0 || res.Duplicates != 0 || res.Rows == 0 {
			t.Fatalf("對帳應通過：%s\n%+v", res.Verdict, res)
		}
		if res.Rounds < 2 || res.Wagered == 0 || res.Ack.N == 0 {
			t.Errorf("45 秒應押到至少兩局、有押注與回覆時間：%+v", res)
		}
		m := res.Malicious
		if m.Sent == 0 || m.Accepted != 0 || m.Rejected+m.Closed+m.Unanswered != m.Sent || m.Unanswered > 2 || m.Closed == 0 {
			t.Errorf("惡意輸入應全數被拒或關線，亂碼要換到關線：%+v", m)
		}
		if res.Reconnects < m.Closed+2 {
			t.Errorf("網路不穩的 bot 每 7.5–22.5 秒重連一次；重連共 %d、亂碼關線 %d", res.Reconnects, m.Closed)
		}
	})
}
