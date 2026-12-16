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
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// capTable 起一張同一區塊最多 perBlock 席的牌桌（0 表示不限）。
func capTable(t *testing.T, perBlock int) (*Table, ledger.Ledger, context.Context) {
	t.Helper()
	led := ledger.NewMemory()
	tb := New(Config{
		ID: "t1", Ledger: led, NewSeed: func() fairness.Seed { return fairness.Seed{} }, Clock: clock.Real{},
		Metrics: NewMetrics(nil), Logger: slog.New(slog.DiscardHandler), SeatsPerBlock: perBlock,
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = tb.Run(ctx) }()
	return tb, led, ctx
}

// from 是從 addr 連進來、經過每來源上限的一條連線（來源照平台模組的鍵取，和正式的 /v1/ws 相同）。
func from(p ledger.PlayerID, addr string) *conn {
	c := newConn(nil, p, string(p))
	c.cappedBy(sourcelimit.Key(netip.MustParseAddr(addr)))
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

// 同一區塊的座位上限（table.md §1，#222）：同一個 IPv4 /24 的不同位址在同一桌坐滿 SEATS_PER_BLOCK 位之後，
// 再來的人在入座與帳本之前被擋，不發積分、不記在座；別的區塊照常入座；有人離座就空出名額。被擋的次數有自己的指標，和桌滿分開。
func TestSeatsPerBlock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, led, ctx := capTable(t, 2)
		a1, a2 := from("a1", "198.51.100.7"), from("a2", "198.51.100.8")
		for _, c := range []*conn{a1, a2, from("b", "203.0.113.9")} {
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("%s 入座：%v", c.player, err)
			}
		}
		if err := tb.Join(ctx, from("a3", "198.51.100.200")); !errors.Is(err, ErrBlockFull) {
			t.Fatalf("同一個 /24 的第 3 位（位址不同）：%v，要 ErrBlockFull", err)
		}
		if bal, err := led.Balance(ctx, "a3"); err != nil || bal != 0 {
			t.Fatalf("被擋的人帳本有帳戶：餘額 %d、%v（要在帳本之前擋，不發積分）", bal, err)
		}
		if got := counterValue(t, tb.cfg.Metrics.BlockFull); got != 1 {
			t.Fatalf("同一區塊滿額的指標是 %v，要 1", got)
		}
		if err := tb.Join(ctx, from("c", "203.0.113.10")); err != nil {
			t.Fatalf("別的區塊照常入座：%v", err)
		}
		tb.Leave(a1)
		if err := tb.Join(ctx, from("a3", "198.51.100.200")); err != nil {
			t.Fatalf("同一區塊有人離座之後應該坐得進來：%v", err)
		}
		if why := kicked(a2); why != 0 {
			t.Fatalf("在座的 a2 被關了：%d", closes[why].status)
		}
	})
}

// 以玩家計，不以連線計（table.md §1）：同一位玩家從坐滿的區塊開新連線照常取代舊連線（舊的 4009）；
// 換到一個已經坐了 SEATS_PER_BLOCK 位其他玩家的區塊時新連線被擋，舊連線照常在座。
func TestSeatsPerBlockCountsPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, _, ctx := capTable(t, 2)
		a1, a2, b := from("a1", "198.51.100.7"), from("a2", "198.51.100.8"), from("b", "203.0.113.9")
		for _, c := range []*conn{a1, a2, b} {
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("%s 入座：%v", c.player, err)
			}
		}
		again := from("a2", "198.51.100.9")
		if err := tb.Join(ctx, again); err != nil {
			t.Fatalf("同一位玩家從坐滿的區塊重連應該照常取代：%v", err)
		}
		if why := kicked(a2); why != closeReplaced {
			t.Fatalf("被取代的舊連線關線原因 %d，要 4009", closes[why].status)
		}
		moved := from("b", "198.51.100.10")
		if err := tb.Join(ctx, moved); !errors.Is(err, ErrBlockFull) {
			t.Fatalf("b 換到已經坐了 2 位其他玩家的區塊：%v，要 ErrBlockFull", err)
		}
		if why := kicked(b); why != 0 {
			t.Fatalf("b 的舊連線不受影響，卻被關了：%d", closes[why].status)
		}
		// 舊連線照常在座：同一位玩家從原本的區塊再連一次是取代（4009），不是新入座
		if err := tb.Join(ctx, from("b", "203.0.113.9")); err != nil {
			t.Fatalf("b 從原本的區塊重連：%v", err)
		}
		if why := kicked(b); why != closeReplaced {
			t.Fatalf("b 的舊連線應該還在座、這次才被取代（4009）：%d", closes[why].status)
		}
	})
}

// 區塊照平台模組的來源鍵往外一層：IPv6 同一個 /48 的不同 /64 是同一個區塊，不同 /48 各自算；IPv4 映射的位址當成裡面的 IPv4；
// 對端位址解不開的連線（來源是零值）全部算同一個區塊（寧可一起擋）。沒經過每來源上限的連線（單元測試直接建的）不在範圍內，
// 正式的 /v1/ws 一定經過它（L3 釘住）。
func TestSeatsPerBlockKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, _, ctx := capTable(t, 1)
		mustSit := func(c *conn) {
			t.Helper()
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("%s 應該坐得進來：%v", c.player, err)
			}
		}
		mustBlock := func(c *conn) {
			t.Helper()
			if err := tb.Join(ctx, c); !errors.Is(err, ErrBlockFull) {
				t.Fatalf("%s：%v，要 ErrBlockFull", c.player, err)
			}
		}
		mustSit(from("x", "2001:db8:1:2::1"))
		mustBlock(from("y", "2001:db8:1:ffff::1")) // 同一個 /48、不同的 /64
		mustSit(from("z", "2001:db8:2::1"))
		mustSit(from("v4", "192.0.2.1"))
		mustBlock(from("mapped", "::ffff:192.0.2.77"))
		bad1, bad2 := newConn(nil, "bad1", "bad1"), newConn(nil, "bad2", "bad2")
		bad1.cappedBy(sourcelimit.Key(netip.Addr{}))
		bad2.cappedBy(sourcelimit.Key(netip.Addr{}))
		mustSit(bad1)
		mustBlock(bad2)
		for _, p := range []ledger.PlayerID{"n1", "n2"} {
			mustSit(newConn(nil, p, string(p)))
		}
	})
}

// 上限是 0 的牌桌不限（演練桌：只收演練憑證，演練 bot 都從同一台機器連）。
func TestSeatsPerBlockZeroMeansNoCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb, _, ctx := capTable(t, 0)
		for i := range SeatsPerBlock + 1 {
			c := from(ledger.PlayerID("bot"+string(rune('a'+i))), "198.51.100.7")
			if err := tb.Join(ctx, c); err != nil {
				t.Fatalf("第 %d 位：%v", i+1, err)
			}
		}
	})
}

// 百家樂的區塊和平台每來源上限的區塊是同一件事：平台的區塊沒有對外，這裡照它的行為比對。區塊的來源數上限設成 1，
// 兩個位址完成握手時第二個被拒（ErrBlockSources），若且唯若 blockOf 說它們在同一個區塊。平台改了區塊的範圍，這裡就紅。
func TestBlockMatchesSourceLimit(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{
		{"198.51.100.7", "198.51.100.200"},
		{"198.51.100.7", "198.51.101.7"},
		{"2001:db8:1:2::1", "2001:db8:1:ffff::1"},
		{"2001:db8:1:2::1", "2001:db8:2:2::1"},
		{"::ffff:192.0.2.1", "192.0.2.9"},
		{"64:ff9b::c000:201", "192.0.2.9"},
		{"64:ff9b::c000:201", "192.0.3.9"},
		{"2001:db8::1", "192.0.2.1"},
	}
	for _, p := range pairs {
		a, b := netip.MustParseAddr(p[0]), netip.MustParseAddr(p[1])
		conns, err := sourcelimit.NewConns(sourcelimit.ConnConfig{PerSource: 1, Pending: 8, MaxSources: 8, BlockPending: 8, BlockSources: 1})
		if err != nil {
			t.Fatal(err)
		}
		ta, err := conns.Acquire(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := ta.Established(); err != nil {
			t.Fatal(err)
		}
		platformSame := false
		if tb, err := conns.Acquire(b); err != nil {
			platformSame = errors.Is(err, sourcelimit.ErrBlockSources)
		} else {
			platformSame = errors.Is(tb.Established(), sourcelimit.ErrBlockSources)
		}
		if ours := blockOf(sourcelimit.Key(a)) == blockOf(sourcelimit.Key(b)); ours != platformSame {
			t.Errorf("%s 與 %s：平台算同一個區塊 %v，blockOf 算 %v", a, b, platformSame, ours)
		}
	}
}
