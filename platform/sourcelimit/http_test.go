package sourcelimit_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// peer 是測試用的取來源函式：直接用 TCP 對端（遊戲用自己的 clientIP，見 README「怎麼接」）。
func peer(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr()
}

func request(remote string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/ws", nil)
	r.RemoteAddr = remote
	return r
}

// holding 是會一直占著連線的處理者：先回報收到的票，等 release 關掉才結束（WebSocket 處理者在連線結束前不會回來）。
type holding struct {
	got     chan *sourcelimit.Ticket
	release chan struct{}
}

func newHolding() *holding {
	return &holding{got: make(chan *sourcelimit.Ticket, 16), release: make(chan struct{})}
}

func (h *holding) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tk := sourcelimit.FromContext(r.Context())
	if r.URL.Query().Has("hello") {
		tk.Established()
	}
	h.got <- tk
	<-h.release
	w.WriteHeader(http.StatusNoContent)
}

func TestMiddleware(t *testing.T) {
	t.Parallel()
	c := newConns(t, sourcelimit.ConnConfig{PerSource: 2, Pending: 10, MaxSources: 10})
	h := newHolding()
	srv := c.Middleware(peer, h)
	done := make(chan int, 2)
	serve := func(r *http.Request) {
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		done <- w.Code
	}
	go serve(request("192.0.2.1:1000"))
	if tk := <-h.got; tk == nil {
		t.Fatal("處理者在 context 裡取不到票")
	}
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1})
	r := request("[::ffff:192.0.2.1]:1001")
	r.URL.RawQuery = "hello"
	go serve(r)
	<-h.got
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Conns: 2, Pending: 1})
	close(h.release)
	for range 2 {
		if code := <-done; code != http.StatusNoContent {
			t.Fatalf("放行的請求回 %d，應是處理者寫的 204", code)
		}
	}
	stats(t, c, sourcelimit.ConnStats{}) // 處理者結束就釋放
}

func TestMiddlewareRejects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		cfg       sourcelimit.ConnConfig
		hold      []string // 先占著的連線
		try       string
		want      int
		wantStats sourcelimit.ConnStats
	}{
		{
			"同一來源超量回 429",
			sourcelimit.ConnConfig{PerSource: 1, Pending: 10, MaxSources: 10},
			[]string{"[2001:db8::1]:1"},
			"[2001:db8::2]:2", http.StatusTooManyRequests,
			sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1, RejectedPerSource: 1},
		},
		{
			"未完成握手滿了回 503",
			sourcelimit.ConnConfig{PerSource: 10, Pending: 1, MaxSources: 10},
			[]string{"192.0.2.1:1"},
			"192.0.2.2:2", http.StatusServiceUnavailable,
			sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1, RejectedPending: 1},
		},
		{
			"來源數滿了回 503",
			sourcelimit.ConnConfig{PerSource: 10, Pending: 10, MaxSources: 1},
			[]string{"192.0.2.1:1"},
			"192.0.2.2:2", http.StatusServiceUnavailable,
			sourcelimit.ConnStats{Sources: 1, Conns: 1, Pending: 1, RejectedSources: 1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newConns(t, tc.cfg)
			h := newHolding()
			srv := c.Middleware(peer, h)
			done := make(chan struct{})
			for _, remote := range tc.hold {
				go func() {
					srv.ServeHTTP(httptest.NewRecorder(), request(remote))
					done <- struct{}{}
				}()
				<-h.got
			}
			called := false
			w := httptest.NewRecorder()
			c.Middleware(peer, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })).
				ServeHTTP(w, request(tc.try))
			if w.Code != tc.want || called {
				t.Fatalf("回 %d、處理者被呼叫 %v；應回 %d 且不呼叫處理者", w.Code, called, tc.want)
			}
			stats(t, c, tc.wantStats)
			close(h.release)
			for range tc.hold {
				<-done
			}
		})
	}
}

func TestMiddlewareReleasesOnPanic(t *testing.T) {
	t.Parallel()
	c := newConns(t, loose)
	srv := c.Middleware(peer, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("處理者的 panic 應往上傳")
			}
		}()
		srv.ServeHTTP(httptest.NewRecorder(), request("192.0.2.1:1"))
	}()
	stats(t, c, sourcelimit.ConnStats{})
}
