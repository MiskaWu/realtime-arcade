package svclink

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// listener 把原始的 TCP 監聽包成「只吐出握手完成、身分對的連線」的監聽，給 http.Server 用。
// 接受連線的迴圈只做不會卡住的事（看來源網段、占名額），握手在各自的 goroutine 裡做、有逾時，
// 慢慢握手的人卡不住別人（ADR-0006 決策 8）。
type listener struct {
	s     *Server
	raw   net.Listener
	ready chan net.Conn
	ctx   context.Context //nolint:containedctx // 監聽的生命週期：關閉時取消進行中的握手
	stop  context.CancelFunc
	once  sync.Once
}

func newListener(s *Server, raw net.Listener) *listener {
	ctx, stop := context.WithCancel(context.Background())
	l := &listener{s: s, raw: raw, ready: make(chan net.Conn), ctx: ctx, stop: stop}
	go l.loop()
	return l
}

func (l *listener) loop() {
	var backoff time.Duration
	for {
		c, err := l.raw.Accept()
		if err != nil {
			if l.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			// 暫時性的錯誤（例如檔案描述元用完）：退避之後再試，和 net/http 的做法一樣。
			backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
			l.s.cfg.Logger.WarnContext(l.ctx, "內部監聽接受連線失敗", "err", err, "retry_in", backoff)
			select {
			case <-time.After(backoff):
			case <-l.ctx.Done():
				return
			}
			continue
		}
		backoff = 0
		l.admit(c)
	}
}

// admit：不在 edge 網段的 IPv4 來源直接關；占不到名額（每來源上限）直接關；其餘另開 goroutine 握手。
func (l *listener) admit(c net.Conn) {
	ap, err := netip.ParseAddrPort(c.RemoteAddr().String())
	addr := ap.Addr().Unmap()
	if err != nil || !addr.Is4() || !l.s.cfg.Edge.Contains(addr) {
		l.s.stats.notEdge.Add(1)
		_ = c.Close()
		return
	}
	t, err := l.s.conns.Acquire(addr)
	if err != nil {
		l.s.stats.limited.Add(1)
		_ = c.Close()
		return
	}
	go l.handshake(c, t)
}

func (l *listener) handshake(c net.Conn, t *sourcelimit.Ticket) {
	tc := tls.Server(c, l.s.tls)
	ctx, cancel := context.WithTimeout(l.ctx, l.s.cfg.HandshakeTimeout)
	err := tc.HandshakeContext(ctx)
	cancel()
	if err == nil {
		err = t.Established()
	}
	if err != nil {
		l.s.stats.handshake.Add(1)
		l.s.cfg.Logger.DebugContext(l.ctx, "內部監聽握手失敗", "source", t.Source().String(), "err", err)
		_ = tc.Close()
		t.Release()
		return
	}
	lc := &limitedConn{Conn: tc, t: t, peer: l.s.cfg.Caller}
	select {
	case l.ready <- lc:
	case <-l.ctx.Done():
		_ = lc.Close()
	}
}

func (l *listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ready:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

// Close 立刻關掉原始監聽、放棄進行中的握手。可以重複呼叫。
func (l *listener) Close() error {
	var err error
	l.once.Do(func() {
		l.stop()
		err = l.raw.Close()
	})
	return err //nolint:wrapcheck // 原樣交還 net 的錯誤
}

func (l *listener) Addr() net.Addr { return l.raw.Addr() }

// limitedConn 是握手完成、身分已驗過的連線；關閉時歸還名額（只算一次）。
type limitedConn struct {
	*tls.Conn
	t    *sourcelimit.Ticket
	peer Identity
	once sync.Once
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.t.Release)
	return err //nolint:wrapcheck // 原樣交還 tls 的錯誤
}
