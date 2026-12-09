package table

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
)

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
