package sourcelimit_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

var (
	v4a      = netip.MustParseAddr("192.0.2.1")
	v4aMap   = netip.MustParseAddr("::ffff:192.0.2.1") // 和 v4a 同一個來源
	v4b      = netip.MustParseAddr("192.0.2.2")        // 和 v4a 同一個 /24 區塊
	v4c      = netip.MustParseAddr("192.0.2.3")
	v4d      = netip.MustParseAddr("198.51.100.1") // 別的 /24 區塊
	v6a      = netip.MustParseAddr("2001:db8::1")
	v6aSame  = netip.MustParseAddr("2001:db8::ffff:1") // 和 v6a 同一個 /64
	v6b      = netip.MustParseAddr("2001:db8:0:1::1")  // 相鄰的 /64，同一個 /48 區塊
	v6c      = netip.MustParseAddr("2001:db8:1::1")    // 別的 /48 區塊
	invalid  = netip.Addr{}
	loose    = flat(100, 100, 100)
	errNoErr = errors.New("沒有錯誤")
)

// flat 是區塊不另外限制的設定：區塊的兩個上限等於全站的。
func flat(perSource, pending, maxSources int) sourcelimit.ConnConfig {
	return sourcelimit.ConnConfig{
		PerSource: perSource, Pending: pending, MaxSources: maxSources,
		BlockPending: pending, BlockSources: maxSources,
	}
}

// recommended、recommendedMR 是 README「建議值」裡百家樂與老虎機、搶記憶體的正式值。
var (
	recommended   = sourcelimit.ConnConfig{PerSource: 4, Pending: 1024, MaxSources: 512, BlockPending: 128, BlockSources: 64}
	recommendedMR = sourcelimit.ConnConfig{PerSource: 4, Pending: 2048, MaxSources: 2048, BlockPending: 256, BlockSources: 256}
)

func newConns(t *testing.T, cfg sourcelimit.ConnConfig) *sourcelimit.Conns {
	t.Helper()
	c, err := sourcelimit.NewConns(cfg)
	if err != nil {
		t.Fatalf("NewConns(%+v) = %v", cfg, err)
	}
	return c
}

func acquire(t *testing.T, c *sourcelimit.Conns, addr netip.Addr) *sourcelimit.Ticket {
	t.Helper()
	tk, err := c.Acquire(addr)
	if err != nil {
		t.Fatalf("Acquire(%s) = %v，應放行", addr, err)
	}
	if tk == nil {
		t.Fatalf("Acquire(%s) 放行卻沒有票", addr)
	}
	return tk
}

// joined 是取得之後馬上完成握手（正常玩家）。
func joined(t *testing.T, c *sourcelimit.Conns, addr netip.Addr) *sourcelimit.Ticket {
	t.Helper()
	tk := acquire(t, c, addr)
	established(t, tk, nil)
	return tk
}

func refused(t *testing.T, c *sourcelimit.Conns, addr netip.Addr, want error) {
	t.Helper()
	tk, err := c.Acquire(addr)
	if !errors.Is(err, want) {
		if err == nil {
			err = errNoErr
		}
		t.Fatalf("Acquire(%s) = %v，應為 %v", addr, err, want)
	}
	if tk != nil {
		t.Fatalf("Acquire(%s) 被拒卻給了票", addr)
	}
}

func stats(t *testing.T, c *sourcelimit.Conns, want sourcelimit.ConnStats) {
	t.Helper()
	if got := c.Stats(); got != want {
		t.Fatalf("Stats() = %+v，應為 %+v", got, want)
	}
}

// established 呼叫握手完成，比對回傳的錯誤（want 為 nil 表示應完成握手）。
func established(t *testing.T, tk *sourcelimit.Ticket, want error) {
	t.Helper()
	if err := tk.Established(); (want == nil) != (err == nil) || !errors.Is(err, want) {
		t.Fatalf("Established() = %v，應為 %v", err, want)
	}
}

func TestNewConnsRejectsBadConfig(t *testing.T) {
	t.Parallel()
	for _, bad := range []func(*sourcelimit.ConnConfig){
		func(c *sourcelimit.ConnConfig) { *c = sourcelimit.ConnConfig{} },
		func(c *sourcelimit.ConnConfig) { c.PerSource = 0 },
		func(c *sourcelimit.ConnConfig) { c.Pending = 0 },
		func(c *sourcelimit.ConnConfig) { c.MaxSources = 0 },
		func(c *sourcelimit.ConnConfig) { c.BlockPending = 0 },
		func(c *sourcelimit.ConnConfig) { c.BlockSources = 0 },
		func(c *sourcelimit.ConnConfig) { c.PerSource = -1 },
		func(c *sourcelimit.ConnConfig) { c.Pending = -1 },
		func(c *sourcelimit.ConnConfig) { c.MaxSources = -1 },
		func(c *sourcelimit.ConnConfig) { c.BlockPending = -1 },
		func(c *sourcelimit.ConnConfig) { c.BlockSources = -1 },
		func(c *sourcelimit.ConnConfig) { c.BlockPending = c.Pending + 1 }, // 區塊的上限比全站大：寫反或打錯
		func(c *sourcelimit.ConnConfig) { c.BlockSources = c.MaxSources + 1 },
	} {
		cfg := recommended
		bad(&cfg)
		if c, err := sourcelimit.NewConns(cfg); !errors.Is(err, sourcelimit.ErrConfig) || c != nil {
			t.Errorf("NewConns(%+v) = %v, %v，應為 nil, ErrConfig", cfg, c, err)
		}
	}
	newConns(t, recommended)
	newConns(t, recommendedMR)
	newConns(t, flat(1, 1, 1)) // 區塊的上限等於全站的：等於不另外限制
}

// #114 P-01 的測試：同一來源開到上限加一，多出的那條被拒，別的來源照常。未完成握手的連線也算在來源自己的上限裡。
func TestPerSourceLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(2, 100, 100))
	first := acquire(t, c, v4a)
	joined(t, c, v4a)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	acquire(t, c, v4b)
	acquire(t, c, v6a)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 2, Conns: 4, Pending: 3, RejectedPerSource: 1})
	first.Release()
	acquire(t, c, v4a) // 釋放後名額回來
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 2, Conns: 4, Pending: 3, RejectedPerSource: 2})
}

func TestSameSourceSharesLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(1, 100, 100))
	acquire(t, c, v4a)
	refused(t, c, v4aMap, sourcelimit.ErrPerSource) // IPv4 映射的 IPv6 算同一個來源
	acquire(t, c, v6a)
	refused(t, c, v6aSame, sourcelimit.ErrPerSource) // 同一個 /64 換位址
	acquire(t, c, v6b)                               // 相鄰的 /64 是別的來源
	acquire(t, c, invalid)
	refused(t, c, netip.Addr{}, sourcelimit.ErrPerSource) // 不合法的位址全部算同一個來源
	stats(t, c, sourcelimit.ConnStats{Blocks: 3, Conns: 4, Pending: 4, RejectedPerSource: 3})
}

func TestReleaseIsIdempotent(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(2, 100, 100))
	a := acquire(t, c, v4a)
	acquire(t, c, v4a)
	a.Release()
	a.Release() // 第二次不算：同來源的另一條仍佔著名額
	established(t, a, sourcelimit.ErrReleased)
	stats(t, c, sourcelimit.ConnStats{Blocks: 1, Conns: 1, Pending: 1})
	acquire(t, c, v4a)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
}

func TestReleasedSourceIsRemoved(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	addrs := []netip.Addr{v4a, v4a, v4b, v4d, v6a, v6aSame, v6b, v6c, invalid}
	all := make([]*sourcelimit.Ticket, 0, len(addrs))
	for _, a := range addrs {
		all = append(all, acquire(t, c, a))
	}
	established(t, all[0], nil)
	established(t, all[4], nil)
	established(t, all[5], nil) // 和 all[4] 同一個 /64：來源只算一個
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 5, Conns: 9, Pending: 6})
	for _, tk := range all {
		tk.Release()
	}
	stats(t, c, sourcelimit.ConnStats{}) // 來源與區塊都從表裡移除
	if n := c.SourceEntries(); n != 0 {
		t.Fatalf("全部釋放之後連線表還有 %d 筆", n)
	}
}

// 全站的未完成握手滿了：不拒絕新的，擠掉未完成握手最多的區塊裡最舊的那條；一樣多時擠最舊的那條所在的區塊。
// 被擠掉的連線在釋放之前仍占著來源自己的名額。
func TestPendingEvictsOldest(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(10, 2, 10))
	a := acquire(t, c, v4a)
	b := acquire(t, c, v6a)
	d := acquire(t, c, v4d) // 兩個區塊各一條，一樣多：擠掉最舊的 a
	stats(t, c, sourcelimit.ConnStats{Blocks: 3, Conns: 3, Pending: 2, EvictedPending: 1})
	established(t, a, sourcelimit.ErrEvicted) // 被擠掉的不能再完成握手
	established(t, b, nil)
	established(t, b, nil)  // 第二次不算
	e := acquire(t, c, v6c) // 還有空位，不擠
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 4, Conns: 4, Pending: 2, EvictedPending: 1})
	acquire(t, c, v4b) // 擠掉 d（b 已完成握手，不在佇列裡）
	established(t, d, sourcelimit.ErrEvicted)
	established(t, e, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 4, Conns: 5, Pending: 1, EvictedPending: 2})
	a.Release() // 被擠掉的釋放時歸還來源的名額，未完成握手的計數已經還過了
	d.Release()
	a.Release()
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 3, Conns: 3, Pending: 1, EvictedPending: 2})
}

// 全站滿了擠的是未完成握手最多的區塊，不是全站最舊的：很多區塊一起灌，也擠不到只有一兩條的區塊。
func TestGlobalEvictsFromBiggestBlock(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 10, Pending: 4, MaxSources: 10, BlockPending: 3, BlockSources: 10})
	mine := acquire(t, c, v4d) // 全站最舊的一條，自己一個區塊
	big := acquire(t, c, v6a)
	acquire(t, c, v6b)
	acquire(t, c, v6aSame) // 2001:db8::/48 三條
	acquire(t, c, v6c)     // 全站滿：擠 2001:db8::/48 最舊的 big，不擠最舊的 mine
	established(t, big, sourcelimit.ErrEvicted)
	established(t, mine, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 3, Conns: 5, Pending: 3, EvictedPending: 1})
}

// 被擠掉但還沒釋放的連線仍算在來源的名額裡：關線失敗時，這個來源也不會超過上限。
func TestEvictedStillCountsUntilRelease(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(2, 1, 10))
	a := acquire(t, c, v4a)
	b := acquire(t, c, v4a) // 擠掉 a
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	a.Release()
	acquire(t, c, v4a) // 擠掉 b
	established(t, b, sourcelimit.ErrEvicted)
	stats(t, c, sourcelimit.ConnStats{Blocks: 1, Conns: 2, Pending: 1, RejectedPerSource: 1, EvictedBlockPending: 2})
}

// 區塊（IPv4 /24、IPv6 /48）的未完成握手滿了：只擠掉這個區塊最舊的，別的區塊不受影響。
func TestBlockPendingEvictsWithinBlock(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 10, Pending: 100, MaxSources: 100, BlockPending: 2, BlockSources: 100})
	other := acquire(t, c, v4d) // 全站最舊的一條，在別的區塊
	a := acquire(t, c, v6a)
	b := acquire(t, c, v6b)
	d := acquire(t, c, v6aSame) // v6a、v6b、v6aSame 同一個 /48：擠掉這個區塊最舊的 a
	established(t, a, sourcelimit.ErrEvicted)
	established(t, other, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 2, Conns: 4, Pending: 2, EvictedBlockPending: 1})
	acquire(t, c, v6c) // 別的 /48，不擠
	acquire(t, c, v4a)
	acquire(t, c, v4b) // 192.0.2.0/24 只有兩條，不擠
	established(t, b, nil)
	established(t, d, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 3, Blocks: 4, Conns: 7, Pending: 3, EvictedBlockPending: 1})
	acquire(t, c, v4c) // 192.0.2.0/24 第三條：擠掉 v4a 那條
	stats(t, c, sourcelimit.ConnStats{Sources: 3, Blocks: 4, Conns: 8, Pending: 3, EvictedBlockPending: 2})
}

// 區塊滿了先擠區塊的；擠完全站一定少一條，所以一次最多擠一條。區塊沒滿、全站滿才擠全站的。
func TestBlockThenGlobalEviction(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 10, Pending: 3, MaxSources: 10, BlockPending: 2, BlockSources: 10})
	a := acquire(t, c, v4d)
	b := acquire(t, c, v6a)
	d := acquire(t, c, v6b)
	acquire(t, c, v6aSame) // 區塊滿（b、d）擠掉 b；之後全站是 a、d 加新的這條，沒有超過
	established(t, b, sourcelimit.ErrEvicted)
	established(t, a, nil)
	established(t, d, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 2, Conns: 4, Pending: 1, EvictedBlockPending: 1})

	c2 := newConns(t, sourcelimit.ConnConfig{PerSource: 10, Pending: 2, MaxSources: 10, BlockPending: 2, BlockSources: 10})
	e := acquire(t, c2, v4d)
	f := acquire(t, c2, v6a)
	acquire(t, c2, v6c) // 區塊沒滿，全站滿：各區塊一樣多，擠最舊的 e
	established(t, e, sourcelimit.ErrEvicted)
	established(t, f, nil)
	g := acquire(t, c2, v6b)
	h := acquire(t, c2, v6aSame) // v6a 的區塊：f 已完成握手，佇列只有 g；全站滿（v6c、g）一樣多，擠較舊的 v6c 那條
	established(t, g, nil)
	established(t, h, nil)
	stats(t, c2, sourcelimit.ConnStats{Sources: 2, Blocks: 3, Conns: 5, EvictedPending: 2})
}

// 區塊裡完成握手的來源數有上限：滿了拒絕這個區塊的新來源，區塊裡已有的來源與別的區塊照常；
// 還沒完成握手的連線不占這個名額，握手完成時才算，那時滿了就拒絕這一條。
func TestBlockSourcesLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 4, Pending: 100, MaxSources: 100, BlockPending: 100, BlockSources: 2})
	joined(t, c, netip.MustParseAddr("2001:db8::1"))
	last := joined(t, c, netip.MustParseAddr("2001:db8:0:ffff::1")) // /48 裡的最後一個 /64
	refused(t, c, netip.MustParseAddr("2001:db8:0:1::1"), sourcelimit.ErrBlockSources)
	joined(t, c, netip.MustParseAddr("2001:db8::2"))      // 區塊裡已有的來源照常
	joined(t, c, netip.MustParseAddr("2001:db8:1::1"))    // 下一個 /48
	joined(t, c, netip.MustParseAddr("2001:db7:ffff::1")) // 前一個 /48
	joined(t, c, v4a)
	joined(t, c, netip.MustParseAddr("::ffff:192.0.2.255")) // 映射的 IPv4 與 IPv4 同一個 /24
	refused(t, c, v4b, sourcelimit.ErrBlockSources)
	joined(t, c, netip.MustParseAddr("192.0.3.1")) // 下一個 /24
	joined(t, c, invalid)                          // 不合法的位址自成一個區塊
	stats(t, c, sourcelimit.ConnStats{Sources: 8, Blocks: 6, Conns: 9, RejectedBlockSources: 2})

	p1 := acquire(t, c, netip.MustParseAddr("2001:db8:5::1")) // 還沒完成握手的不占區塊的來源數：三個 /64 都進得來
	p2 := acquire(t, c, netip.MustParseAddr("2001:db8:5:1::1"))
	p3 := acquire(t, c, netip.MustParseAddr("2001:db8:5:2::1"))
	established(t, p1, nil)
	established(t, p2, nil)
	established(t, p3, sourcelimit.ErrBlockSources) // 握手完成時才算：第三個超過
	established(t, p3, sourcelimit.ErrBlockSources) // 再呼叫一次結果一樣
	stats(t, c, sourcelimit.ConnStats{Sources: 10, Blocks: 7, Conns: 12, RejectedBlockSources: 3})
	p3.Release()
	last.Release()
	joined(t, c, netip.MustParseAddr("2001:db8:0:1::1")) // 空出來之後進得來
}

func TestSourcesLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(4, 100, 2))
	joined(t, c, v4a)
	b := joined(t, c, v6a)
	refused(t, c, v4d, sourcelimit.ErrSources)
	refused(t, c, v6c, sourcelimit.ErrSources)
	joined(t, c, v4aMap) // 已在表裡的來源照常
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 2, Conns: 3, RejectedSources: 2})
	b.Release()
	joined(t, c, v4d) // 空出來之後新來源進得來
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Blocks: 2, Conns: 3, RejectedSources: 2})
}

// 還沒完成握手的連線不占全站的來源數：取得時都放行，握手完成時才算，滿了就拒絕那一條，已完成握手的不受影響。
func TestSourcesCheckedAtEstablish(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(4, 100, 1))
	p := acquire(t, c, v4a)
	q := acquire(t, c, v6a)
	established(t, p, nil)
	established(t, q, sourcelimit.ErrSources)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 2, Conns: 2, RejectedSources: 1})
	q.Release()
	joined(t, c, v4aMap) // 已完成握手的來源再開一條照常
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 2, RejectedSources: 1})
}

// 連線總數有上界 Pending + MaxSources × PerSource：被擠掉的連線一直沒釋放（關線失敗）時，表與記憶體也不會無限長大。
func TestConnsCapWhenEvictedNotReleased(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(1, 1, 1)) // 上界 1 + 1 × 1 = 2
	p := acquire(t, c, v4a)
	acquire(t, c, v6a) // 擠掉 p，p 沒釋放
	refused(t, c, v4d, sourcelimit.ErrConns)
	stats(t, c, sourcelimit.ConnStats{Blocks: 2, Conns: 2, Pending: 1, RejectedConns: 1, EvictedPending: 1})
	p.Release()
	acquire(t, c, v4d)
}

// 同時符合多種拒絕時回哪一個：先看這個來源自己，再看它的區塊，再看全站的來源數，最後看連線總數。未完成握手滿了不拒絕。
func TestErrorPrecedence(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 1, Pending: 1, MaxSources: 2, BlockPending: 1, BlockSources: 1})
	joined(t, c, v4a)
	joined(t, c, v6a)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	refused(t, c, v4b, sourcelimit.ErrBlockSources) // 區塊與全站的來源數都滿
	refused(t, c, v6c, sourcelimit.ErrSources)
	stats(t, c, sourcelimit.ConnStats{
		Sources: 2, Blocks: 2, Conns: 2,
		RejectedPerSource: 1, RejectedBlockSources: 1, RejectedSources: 1,
	})
}

// 資安快審的情境（數值用 README 的建議值）：一個人拿一整段 IPv6（一個 /48 裡有 65,536 個 /64），
// 或很多段 /48，開滿不送 Hello 的連線、或每個 /64 各掛一條完成握手的連線；別的區塊與 IPv4 的人仍然連得上、握手不會被擠掉。
// 不送 Hello 的連線被擠掉時由伺服器關掉（Middleware 的做法），這裡用 AcquireClosing 模擬。
func TestOneBlockCannotLockOutOthers(t *testing.T) {
	t.Parallel()
	attacker := func(blk, i int) netip.Addr { // 2001:db8:XX:YYYY::1，第 blk 個 /48 裡第 i 個 /64
		return netip.AddrFrom16([16]byte{0x20, 0x01, 0x0d, 0xb8, 0, byte(blk + 16), byte(i >> 8), byte(i), 15: 1})
	}
	others := []netip.Addr{netip.MustParseAddr("2001:db8:1::1"), netip.MustParseAddr("198.51.100.7")}
	// open 開一條不送 Hello 的連線；被擠掉時伺服器把它關了、處理者釋放。全站滿了的拒絕算在攻擊者頭上，不算錯。
	open := func(t *testing.T, c *sourcelimit.Conns, a netip.Addr) {
		t.Helper()
		var tk *sourcelimit.Ticket
		tk, err := c.AcquireClosing(a, func() { tk.Release() })
		if err != nil && !errors.Is(err, sourcelimit.ErrBlockSources) && !errors.Is(err, sourcelimit.ErrSources) &&
			!errors.Is(err, sourcelimit.ErrPerSource) {
			t.Fatalf("攻擊者 %s：%v", a, err)
		}
	}

	t.Run("一個區塊開滿不送 Hello 的連線", func(t *testing.T) {
		t.Parallel()
		c := newConns(t, recommended)
		for i := range 4096 * recommended.PerSource {
			open(t, c, attacker(0, i%4096))
		}
		if s := c.Stats(); s.Pending != recommended.BlockPending {
			t.Fatalf("一個區塊占了 %d 條未完成握手，應剛好 %d：%+v", s.Pending, recommended.BlockPending, s)
		}
		mine := make([]*sourcelimit.Ticket, 0, len(others))
		for _, a := range others {
			mine = append(mine, acquire(t, c, a))
		}
		for i := range 20_000 { // 攻擊者繼續灌：只擠得掉自己的
			open(t, c, attacker(0, i%4096))
		}
		for _, tk := range mine {
			established(t, tk, nil)
		}
	})

	// 審查的灌法：8 個 /48、每個 /64 一條不送 Hello 的連線，不需要 token。這裡多灌到 64 個 /48，兩組建議值都試。
	for _, tc := range []struct {
		name string
		cfg  sourcelimit.ConnConfig
	}{{"百家樂、老虎機", recommended}, {"搶記憶體", recommendedMR}} {
		t.Run("很多區塊各掛不送 Hello 的連線（"+tc.name+"）", func(t *testing.T) {
			t.Parallel()
			c := newConns(t, tc.cfg)
			flood := func() {
				for blk := range 64 {
					for i := range tc.cfg.BlockSources {
						open(t, c, attacker(blk, i))
					}
				}
			}
			flood()
			if s := c.Stats(); s.Pending > tc.cfg.Pending || s.Sources != 0 {
				t.Fatalf("灌完之後 %+v：未完成握手不得超過 %d、不得占來源數", s, tc.cfg.Pending)
			}
			for _, a := range others { // 新來源進得來、握手完成
				joined(t, c, a)
			}
			waiting := acquire(t, c, others[1]) // 正在握手的那條：攻擊者再灌一輪也擠不到它
			flood()
			established(t, waiting, nil)
		})
	}

	t.Run("每個 /64 各一條完成握手的連線", func(t *testing.T) {
		t.Parallel()
		c := newConns(t, recommended)
		for i := range 4096 { // 握手完成時被拒的由伺服器關掉（Middleware 的做法）
			var tk *sourcelimit.Ticket
			if tk, _ = c.AcquireClosing(attacker(0, i), func() { tk.Release() }); tk != nil {
				_ = tk.Established()
			}
		}
		if s := c.Stats(); s.Sources != recommended.BlockSources {
			t.Fatalf("一個區塊占了 %d 個來源，應最多 %d：%+v", s.Sources, recommended.BlockSources, s)
		}
		for _, a := range others {
			joined(t, c, a)
		}
	})

	// 剩下的成本：要占滿全站的來源數，得有 MaxSources / BlockSources 個區塊（建議值是 8 個 /48），每個 /64 都要完成握手（要 token），少一個區塊就占不滿。
	t.Run("占滿全站要的區塊數", func(t *testing.T) {
		t.Parallel()
		blocks := recommended.MaxSources / recommended.BlockSources
		c := newConns(t, recommended)
		for blk := range blocks {
			for i := range recommended.BlockSources {
				joined(t, c, attacker(blk, i))
			}
			if blk < blocks-1 {
				for _, a := range others {
					joined(t, c, a).Release()
				}
			}
		}
		for _, a := range others {
			refused(t, c, a, sourcelimit.ErrSources)
		}
	})
}

func TestEstablishedAfterReleaseIsNoop(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	a := acquire(t, c, v4a)
	acquire(t, c, v4b)
	a.Release()
	established(t, a, sourcelimit.ErrReleased)
	a.Release()
	stats(t, c, sourcelimit.ConnStats{Blocks: 1, Conns: 1, Pending: 1})
}

func TestNilTicketIsNoop(t *testing.T) {
	t.Parallel()
	var tk *sourcelimit.Ticket
	established(t, tk, nil) // 沒經過 Middleware 等於沒有上限，握手照常完成
	tk.Release()
	if got := sourcelimit.FromContext(context.Background()); got != nil {
		t.Fatalf("沒放票的 context 取出 %v，應為 nil", got)
	}
	established(t, sourcelimit.FromContext(context.Background()), nil) // 沒經過 Middleware 的處理者（例如遊戲自己的單元測試）照樣能呼叫
}

func TestTicketContext(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	tk := acquire(t, c, v4a)
	ctx := sourcelimit.WithTicket(context.Background(), tk)
	if got := sourcelimit.FromContext(ctx); got != tk {
		t.Fatalf("FromContext = %v，應為放進去的票 %v", got, tk)
	}
	// 處理者常用 context.WithoutCancel 延長連線的生命週期，票要跟著過去
	if got := sourcelimit.FromContext(context.WithoutCancel(ctx)); got != tk {
		t.Fatalf("WithoutCancel 之後取不到票")
	}
	established(t, sourcelimit.FromContext(ctx), nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 1})
}

// 票記得自己的來源（百家樂「同一來源在同一桌最多幾席」用同一個鍵）；釋放之後也不變。
func TestTicketSource(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	for _, a := range []netip.Addr{v4aMap, v6aSame, invalid} {
		tk := acquire(t, c, a)
		tk.Release()
		if got := tk.Source(); got != sourcelimit.Key(a) {
			t.Errorf("Acquire(%s) 的票 Source() = %s，應為 %s", a, got, sourcelimit.Key(a))
		}
	}
	var none *sourcelimit.Ticket
	if got := none.Source(); got.IsValid() {
		t.Errorf("nil 的票 Source() = %s，應為零值", got)
	}
}
