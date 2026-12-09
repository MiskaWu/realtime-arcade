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

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/app"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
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
  "plan": 1, "game": "slots", "scenario": "l3", "scenario_sha256": "test", "duration": "60s",
  "bots": [
    {"name": "gd-casual-1", "population": "casual", "seed": 1, "network": {}, "play": {"line_bets": [1, 2], "gap_ms": [2000, 5000]}},
    {"name": "gd-normal-1", "population": "normal", "seed": 2, "network": {}, "play": {"line_bets": [1, 2, 5], "gap_ms": [800, 2000]}},
    {"name": "gd-whale-1", "population": "whale", "seed": 3, "network": {}, "play": {"line_bets": [5, 10], "gap_ms": [300, 600]}},
    {"name": "gd-flaky-1", "population": "flaky", "seed": 4, "play": {"line_bets": [1, 2, 5], "gap_ms": [800, 2000]},
     "network": {"send_delay_ms": [80, 400], "reconnect_every": "10s"}},
    {"name": "gd-malicious-1", "population": "malicious", "seed": 5, "network": {},
     "play": {"line_bets": [1], "gap_ms": [250, 400],
              "attacks": ["bad_line_bet", "bad_round_id", "bad_commit", "conflict", "replay", "unseen", "garbage", "trimmed_replay"]},
     "malicious": {"every": "2s"}}
  ]
}`

// 五種族群各一個 bot 轉一分鐘：每一局的餘額接續與序號、最後的餘額、最近 50 局的局紀錄、揭露種子後的重算全部對得上；
// 每一種不合法輸入都送到、全被拒或關線（重送已修剪的局號拿到 ROUND_ID_CONFLICT），網路不穩的 bot 重連後照樣對得上。
func TestGamedayReconcilesAgainstServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plan, err := LoadPlan(strings.NewReader(testPlan))
		if err != nil {
			t.Fatal(err)
		}
		logs := &logBuf{}
		a, err := app.New(config.Config{
			JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 100, ShutdownTimeout: 5 * time.Second,
		}, slog.New(slog.NewJSONHandler(logs, nil)), clock.Real{})
		if err != nil {
			t.Fatal(err)
		}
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
		t.Logf("%s；局 %d、押 %d、贏 %d、RTP %.3f、重連 %d、惡意 %+v、回覆 %+v", res.Verdict, res.Rounds, res.Wagered, res.Returned, res.RTP, res.Reconnects, res.Malicious, res.Ack)
		if !res.OK || res.DiffPoints != 0 || res.Duplicates != 0 || res.Unverified != 0 {
			t.Fatalf("對帳應通過：%s\n%+v", res.Verdict, res)
		}
		if res.Rounds < 150 || res.Rows < res.Rounds || res.Wagered == 0 || res.Ack.N == 0 {
			t.Errorf("一分鐘應轉上百局、每局都對過、有押注與回覆時間：%+v", res)
		}
		m := res.Malicious
		for _, k := range knownAttacks {
			if m.Kinds[string(k)] == 0 {
				t.Errorf("不合法輸入 %s 一次都沒送到：%+v", k, m.Kinds)
			}
		}
		if m.Accepted != 0 || m.Rejected+m.Closed+m.Unanswered != m.Sent || m.Unanswered != 0 || m.Closed != m.Kinds[string(AttackGarbage)] {
			t.Errorf("不合法輸入應全數被拒，只有亂碼被關線：%+v", m)
		}
		if res.Reconnects < m.Closed+4 {
			t.Errorf("網路不穩的 bot 每 10 秒斷線一次；重連共 %d、亂碼關線 %d", res.Reconnects, m.Closed)
		}
	})
}
