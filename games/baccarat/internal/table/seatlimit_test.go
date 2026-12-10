package table

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"testing/synctest"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/prf"
)

// seatTable 起一張同一來源最多 perSource 席的牌桌。
func seatTable(t *testing.T, perSource int) (*Table, ledger.Ledger, context.Context) {
	t.Helper()
	led := ledger.NewMemory()
	tb := New(Config{
		ID: "t1", Ledger: led, NewSeed: func() prf.Seed { return prf.Seed{} }, Clock: clock.Real{},
		Metrics: NewMetrics(nil), Logger: slog.New(slog.DiscardHandler), SeatsPerSource: perSource,
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = tb.Run(ctx) }()
	return tb, led, ctx
}

// from 是從某個來源連進來的一條連線（來源由平台的每來源上限給，這裡直接填）。
func from(p ledger.PlayerID, src string) *conn {
	c := newConn(nil, p, string(p))
	c.source = netip.MustParsePrefix(src)
	return c
}

// counterValue 讀計數器目前的值。
func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(c)
	mfs, err := reg.Gather()
	if err != nil || len(mfs) != 1 {
		t.Fatalf("讀指標：%v（%d 個）", err, len(mfs))
	}
	return mfs[0].GetMetric()[0].GetCounter().GetValue()
}

// kicked 回這條連線被關的原因；沒被關回 0。
func kicked(c *conn) closeReason {
	select {
	case why := <-c.stop:
		return why
	default:
		return 0
	}
}

// 同一來源的座位上限（table.md §1）：同一來源在同一桌坐滿 SEATS_PER_SOURCE 位之後，再來的人在入座與帳本之前被擋，
// 不發積分、不記在座；別的來源照常入座；有人離座就空出名額。被擋的次數有自己的指標，和桌滿分開。
func TestSeatsPerSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, led, ctx := seatTable(t, 2)
		a1, a2 := from("a1", "198.51.100.7/32"), from("a2", "198.51.100.7/32")
		for _, c := range []*conn{a1, a2, from("b", "203.0.113.9/32")} {
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("%s 入座：%v", c.player, err)
			}
		}
		if err := tb.Join(ctx, from("a3", "198.51.100.7/32")); !errors.Is(err, ErrSourceFull) {
			t.Fatalf("同一來源的第 3 位：%v，要 ErrSourceFull", err)
		}
		if bal, err := led.Balance(ctx, "a3"); err != nil || bal != 0 {
			t.Fatalf("被擋的人帳本有帳戶：餘額 %d、%v（要在帳本之前擋，不發積分）", bal, err)
		}
		if got := counterValue(t, tb.cfg.Metrics.SourceFull); got != 1 {
			t.Fatalf("同一來源滿額的指標是 %v，要 1", got)
		}
		if err := tb.Join(ctx, from("c", "203.0.113.10/32")); err != nil {
			t.Fatalf("別的來源照常入座：%v", err)
		}
		tb.Leave(a1)
		if err := tb.Join(ctx, from("a3", "198.51.100.7/32")); err != nil {
			t.Fatalf("同一來源有人離座之後應該坐得進來：%v", err)
		}
		if why := kicked(a2); why != 0 {
			t.Fatalf("在座的 a2 被關了：%d", closes[why].status)
		}
	})
}

// 以玩家計，不以連線計（table.md §1）：同一位玩家從坐滿的來源開新連線照常取代舊連線（舊的 4009）；
// 換到一個已經坐了 SEATS_PER_SOURCE 位其他玩家的來源時新連線被擋，舊連線照常在座。
func TestSeatsPerSourceCountsPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, _, ctx := seatTable(t, 2)
		a1, a2, b := from("a1", "198.51.100.7/32"), from("a2", "198.51.100.7/32"), from("b", "203.0.113.9/32")
		for _, c := range []*conn{a1, a2, b} {
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("%s 入座：%v", c.player, err)
			}
		}
		again := from("a2", "198.51.100.7/32")
		if err := tb.Join(ctx, again); err != nil {
			t.Fatalf("同一位玩家從坐滿的來源重連應該照常取代：%v", err)
		}
		if why := kicked(a2); why != closeReplaced {
			t.Fatalf("被取代的舊連線關線原因 %d，要 4009", closes[why].status)
		}
		moved := from("b", "198.51.100.7/32")
		if err := tb.Join(ctx, moved); !errors.Is(err, ErrSourceFull) {
			t.Fatalf("b 換到已經坐了 2 位其他玩家的來源：%v，要 ErrSourceFull", err)
		}
		if why := kicked(b); why != 0 {
			t.Fatalf("b 的舊連線不受影響，卻被關了：%d", closes[why].status)
		}
		// 舊連線照常在座：同一位玩家從原本的來源再連一次是取代（4009），不是新入座
		if err := tb.Join(ctx, from("b", "203.0.113.9/32")); err != nil {
			t.Fatalf("b 從原本的來源重連：%v", err)
		}
		if why := kicked(b); why != closeReplaced {
			t.Fatalf("b 的舊連線應該還在座、這次才被取代（4009）：%d", closes[why].status)
		}
	})
}

// 來源以平台模組給的鍵為準：同一個 IPv6 /64 是同一個來源（鍵相同），不同 /64 各自算；
// 沒經過每來源上限的連線（沒有票、來源是零值）不在這條規則的範圍內，正式環境的 /v1/ws 一定經過它（L3 釘住）。
func TestSeatsPerSourceKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, _, ctx := seatTable(t, 1)
		if err := tb.Join(ctx, from("x", "2001:db8:1:2::/64")); err != nil {
			t.Fatal(err)
		}
		if err := tb.Join(ctx, from("y", "2001:db8:1:2::/64")); !errors.Is(err, ErrSourceFull) {
			t.Fatalf("同一個 /64：%v，要 ErrSourceFull", err)
		}
		if err := tb.Join(ctx, from("z", "2001:db8:1:3::/64")); err != nil {
			t.Fatalf("不同的 /64：%v", err)
		}
		for _, p := range []ledger.PlayerID{"n1", "n2"} {
			if err := tb.Join(ctx, newConn(nil, p, string(p))); err != nil {
				t.Fatalf("沒有來源的連線 %s：%v", p, err)
			}
		}
	})
}
