package table

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

// 關機的關線（SHUTTING_DOWN）先送完已經排入的訊息：最後一局的結果還在送出佇列裡時就收到關線指令，玩家照樣先收到結果、
// 再收到關線（table.md §10）。寫出端同時看得到佇列與關線指令時 Go 的 select 隨機挑一個，順序沒有保證的實作每次有一半機會
// 先關線、丟掉結果；連做 20 次，那種實作幾乎一定會失敗（全部碰巧過的機率約百萬分之一）。
func TestShutdownCloseSendsQueuedFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const tries, queued = 20, 3
		srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			c := newConn(ws, "p", "p")
			for i := range queued {
				c.offer([]byte{byte(i)})
			}
			c.kick(pb.ErrorCode_ERROR_CODE_SHUTTING_DOWN, int(websocket.StatusGoingAway))
			c.writeLoop(context.WithoutCancel(r.Context()), NewMetrics(nil))
		}))
		srv.Client() // 第一次呼叫才啟動並填 URL
		for try := range tries {
			ws, _, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1), //nolint:bodyclose // 由 websocket 套件管理
				&websocket.DialOptions{HTTPClient: srv.Client()})
			if err != nil {
				t.Fatal(err)
			}
			var got [][]byte
			for {
				_, b, err := ws.Read(t.Context())
				if err != nil {
					if s := websocket.CloseStatus(err); s != websocket.StatusGoingAway {
						t.Fatalf("第 %d 次：應以 1001 關線，得到 %v（%v）", try+1, s, err)
					}
					break
				}
				got = append(got, b)
			}
			if len(got) != queued+1 {
				t.Fatalf("第 %d 次：關線前應收到排入的 %d 則加上關機通知，只收到 %d 則", try+1, queued, len(got))
			}
			for i := range queued {
				if !bytes.Equal(got[i], []byte{byte(i)}) {
					t.Fatalf("第 %d 次：第 %d 則順序不對：%v", try+1, i+1, got[i])
				}
			}
		}
	})
}

// 送出佇列滿被踢（4008）的玩家，在那個事件處理完時離開牌桌，帳本也知道他離座了：
// 帳本的玩家數滿了、有新玩家要入座時，他可以被移除，新玩家坐得下。
func TestSlowConsumerLeavesTable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		led := ledger.NewMemoryWithLimits(ledger.Limits{KeepRounds: 12, MaxBets: 1000, MaxPlayers: 2, MaxForgotten: 10})
		tb := New(Config{
			ID: "t1", Ledger: led, NewSeed: func() prf.Seed { return prf.Seed{} }, Clock: clock.Real{},
			Metrics: NewMetrics(prometheus.NewRegistry()), Logger: slog.New(slog.DiscardHandler),
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { _ = tb.Run(ctx) }()
		slow := newConn(nil, "slow", "slow")
		for _, c := range []*conn{slow, newConn(nil, "ok", "ok")} {
			if err := tb.Join(ctx, c); err != nil {
				t.Fatal(err)
			}
		}
		for len(slow.out) < cap(slow.out) { // 寫出端沒有在跑，佇列塞滿之後下一則廣播就放不下
			slow.out <- nil
		}
		time.Sleep(BetWindow + time.Second)
		synctest.Wait()
		select {
		case req := <-slow.stop:
			if req.status != 4008 {
				t.Fatalf("佇列滿應以 4008 關線：%d", req.status)
			}
		default:
			t.Fatal("佇列滿了沒有被踢")
		}
		if err := tb.Join(ctx, newConn(nil, "late", "late")); err != nil {
			t.Fatalf("被踢的玩家應該已經離座、可以移出帳本，新玩家要坐得下：%v", err)
		}
	})
}

// 送出額度以玩家為單位：用完之後同一位玩家拿不到，要等補；已經補滿的桶會被清掉，
// 所以一直有新玩家來，表的大小也只跟最近補不滿的玩家數有關，不會一直長。
func TestRateBookPerPlayerAndBounded(t *testing.T) {
	t.Parallel()
	r := newRateBook()
	now := time.Unix(1_800_000_000, 0)
	for i := range rateBurst {
		if !r.take("a", now) {
			t.Fatalf("第 %d 則就拿不到額度", i+1)
		}
	}
	if r.take("a", now) {
		t.Fatal("額度用完了還拿得到")
	}
	if !r.take("b", now) {
		t.Fatal("別的玩家的額度不該被 a 用掉")
	}
	if !r.take("a", now.Add(time.Second/ratePerSecond)) {
		t.Fatal("過了補一則的時間應該拿得到")
	}
	// 每毫秒一位新玩家送一則：一則 0.1 秒就補回來，補滿的桶清掉之後，表的大小停在清理門檻附近
	peak := 0
	for i := range 100_000 {
		r.take(ledger.PlayerID(fmt.Sprintf("p-%d", i)), now.Add(time.Second+time.Duration(i)*time.Millisecond))
		peak = max(peak, r.size())
	}
	if peak > 4*minSweep {
		t.Fatalf("10 萬位玩家輪流送之後，額度表最大到 %d 筆，應不超過 %d", peak, 4*minSweep)
	}
}
