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
	v4b      = netip.MustParseAddr("192.0.2.2")
	v4c      = netip.MustParseAddr("192.0.2.3")
	v6a      = netip.MustParseAddr("2001:db8::1")
	v6aSame  = netip.MustParseAddr("2001:db8::ffff:1") // 和 v6a 同一個 /64
	v6b      = netip.MustParseAddr("2001:db8:0:1::1")  // 相鄰的 /64
	invalid  = netip.Addr{}
	loose    = sourcelimit.ConnConfig{PerSource: 100, Pending: 100, MaxSources: 100}
	errNoErr = errors.New("沒有錯誤")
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

func TestNewConnsRejectsBadConfig(t *testing.T) {
	t.Parallel()
	for _, cfg := range []sourcelimit.ConnConfig{
		{},
		{PerSource: 0, Pending: 1, MaxSources: 1},
		{PerSource: 1, Pending: 0, MaxSources: 1},
		{PerSource: 1, Pending: 1, MaxSources: 0},
		{PerSource: -1, Pending: 1, MaxSources: 1},
		{PerSource: 1, Pending: -1, MaxSources: 1},
		{PerSource: 1, Pending: 1, MaxSources: -1},
	} {
		if c, err := sourcelimit.NewConns(cfg); !errors.Is(err, sourcelimit.ErrConfig) || c != nil {
			t.Errorf("NewConns(%+v) = %v, %v，應為 nil, ErrConfig", cfg, c, err)
		}
	}
}

// #114 P-01 的測試：同一來源開到上限加一，多出的那條被拒，別的來源照常。
func TestPerSourceLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 2, Pending: 100, MaxSources: 100})
	first := acquire(t, c, v4a)
	acquire(t, c, v4a)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	acquire(t, c, v4b)
	acquire(t, c, v6a)
	stats(t, c, sourcelimit.ConnStats{Sources: 3, Conns: 4, Pending: 4, RejectedPerSource: 1})
	first.Release()
	acquire(t, c, v4a) // 釋放後名額回來
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	stats(t, c, sourcelimit.ConnStats{Sources: 3, Conns: 4, Pending: 4, RejectedPerSource: 2})
}

func TestSameSourceSharesLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 1, Pending: 100, MaxSources: 100})
	acquire(t, c, v4a)
	refused(t, c, v4aMap, sourcelimit.ErrPerSource) // IPv4 映射的 IPv6 算同一個來源
	acquire(t, c, v6a)
	refused(t, c, v6aSame, sourcelimit.ErrPerSource) // 同一個 /64 換位址
	acquire(t, c, v6b)                               // 相鄰的 /64 是別的來源
	acquire(t, c, invalid)
	refused(t, c, netip.Addr{}, sourcelimit.ErrPerSource) // 不合法的位址全部算同一個來源
	stats(t, c, sourcelimit.ConnStats{Sources: 4, Conns: 4, Pending: 4, RejectedPerSource: 3})
}

func TestReleaseIsIdempotent(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 2, Pending: 100, MaxSources: 100})
	a := acquire(t, c, v4a)
	acquire(t, c, v4a)
	a.Release()
	a.Release() // 第二次不算：同來源的另一條仍佔著名額
	a.Established()
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1})
	acquire(t, c, v4a)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
}

func TestReleasedSourceIsRemoved(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	addrs := []netip.Addr{v4a, v4a, v4b, v6a, v6aSame, v6b, invalid}
	all := make([]*sourcelimit.Ticket, 0, len(addrs))
	for _, a := range addrs {
		all = append(all, acquire(t, c, a))
	}
	all[0].Established()
	stats(t, c, sourcelimit.ConnStats{Sources: 5, Conns: 7, Pending: 6})
	for _, tk := range all {
		tk.Release()
	}
	stats(t, c, sourcelimit.ConnStats{})
}

func TestPendingLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 10, Pending: 2, MaxSources: 10})
	a := acquire(t, c, v4a)
	b := acquire(t, c, v4b)
	refused(t, c, v6a, sourcelimit.ErrPending) // 全部來源合計，別的來源也進不來
	a.Established()
	a.Established() // 第二次不算
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Conns: 2, Pending: 1, RejectedPending: 1})
	d := acquire(t, c, v6a)
	refused(t, c, v6b, sourcelimit.ErrPending)
	b.Release() // 沒完成握手就結束，也要歸還
	e := acquire(t, c, v6b)
	stats(t, c, sourcelimit.ConnStats{Sources: 3, Conns: 3, Pending: 2, RejectedPending: 2})
	a.Release() // 已完成握手的釋放不動未完成握手的計數
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Conns: 2, Pending: 2, RejectedPending: 2})
	d.Release()
	e.Release()
	stats(t, c, sourcelimit.ConnStats{RejectedPending: 2})
}

func TestEstablishedAfterReleaseIsNoop(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	a := acquire(t, c, v4a)
	acquire(t, c, v4b)
	a.Release()
	a.Established()
	a.Release()
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1})
}

func TestSourcesLimit(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 4, Pending: 100, MaxSources: 2})
	acquire(t, c, v4a)
	b := acquire(t, c, v4b)
	refused(t, c, v4c, sourcelimit.ErrSources)
	refused(t, c, v6a, sourcelimit.ErrSources)
	acquire(t, c, v4aMap) // 已在表裡的來源照常
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Conns: 3, Pending: 3, RejectedSources: 2})
	b.Release()
	acquire(t, c, v4c) // 空出來之後新來源進得來
	stats(t, c, sourcelimit.ConnStats{Sources: 2, Conns: 3, Pending: 3, RejectedSources: 2})
}

// 三個上限同時滿時回哪一個：先看這個來源自己，再看表，最後看全域的未完成握手。
func TestErrorPrecedence(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 1, Pending: 2, MaxSources: 2})
	acquire(t, c, v4a)
	acquire(t, c, v4b)
	refused(t, c, v4a, sourcelimit.ErrPerSource)
	refused(t, c, v4c, sourcelimit.ErrSources)
	c2 := newConns(t, sourcelimit.ConnConfig{PerSource: 2, Pending: 1, MaxSources: 2})
	acquire(t, c2, v4a)
	refused(t, c2, v4a, sourcelimit.ErrPending)
	refused(t, c2, v4b, sourcelimit.ErrPending)
}

func TestNilTicketIsNoop(t *testing.T) {
	t.Parallel()
	var tk *sourcelimit.Ticket
	tk.Established()
	tk.Release()
	if got := sourcelimit.FromContext(context.Background()); got != nil {
		t.Fatalf("沒放票的 context 取出 %v，應為 nil", got)
	}
	sourcelimit.FromContext(context.Background()).Established() // 沒經過 Middleware 的處理者（例如遊戲自己的單元測試）照樣能呼叫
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
	sourcelimit.FromContext(ctx).Established()
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Conns: 1})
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
