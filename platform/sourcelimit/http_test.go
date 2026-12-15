package sourcelimit_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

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
		_ = tk.Established() // 測試的設定不會被拒
	}
	h.got <- tk
	<-h.release
	w.WriteHeader(http.StatusNoContent)
}

func TestMiddleware(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(2, 10, 10))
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
	stats(t, c, sourcelimit.ConnStats{Blocks: 1, Conns: 1, Pending: 1}) // 還沒完成握手：不算進來源數
	r := request("[::ffff:192.0.2.1]:1001")
	r.URL.RawQuery = "hello"
	go serve(r)
	<-h.got
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 2, Pending: 1})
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
		hello     bool     // 先占著的連線有沒有完成握手
		try       string
		want      int
		wantStats sourcelimit.ConnStats
	}{
		{
			"同一來源超量回 429",
			flat(1, 10, 10),
			[]string{"[2001:db8::1]:1"},
			false,
			"[2001:db8::2]:2", http.StatusTooManyRequests,
			sourcelimit.ConnStats{Blocks: 1, Conns: 1, Pending: 1, RejectedPerSource: 1},
		},
		{
			"同一區塊的來源數滿了回 429",
			sourcelimit.ConnConfig{PerSource: 10, Pending: 10, MaxSources: 10, BlockPending: 10, BlockSources: 1},
			[]string{"[2001:db8::1]:1"},
			true,
			"[2001:db8:0:1::1]:2", http.StatusTooManyRequests,
			sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 1, RejectedBlockSources: 1},
		},
		{
			"全站的來源數滿了回 503",
			flat(10, 10, 1),
			[]string{"192.0.2.1:1"},
			true,
			"198.51.100.1:2", http.StatusServiceUnavailable,
			sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 1, RejectedSources: 1},
		},
		{
			// 處理者沒有接管連線、也沒看到被擠掉（例如卡在別的地方）：被擠掉的那條一直占著，到了連線總數的上界就拒絕。
			"連線總數滿了回 503",
			flat(1, 1, 1),
			[]string{"192.0.2.1:1", "[2001:db8::1]:2"},
			false,
			"198.51.100.1:3", http.StatusServiceUnavailable,
			sourcelimit.ConnStats{Blocks: 2, Conns: 2, Pending: 1, RejectedConns: 1, EvictedPending: 1},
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
				r := request(remote)
				if tc.hello {
					r.URL.RawQuery = "hello"
				}
				go func() {
					srv.ServeHTTP(httptest.NewRecorder(), r)
					done <- struct{}{}
				}()
				select {
				case <-h.got:
				case <-done: // 處理者沒被呼叫就結束：先占著的這條被拒了
					t.Fatalf("先占著的 %s 被拒", remote)
				}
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

// hijackable 是可以接管的 ResponseWriter（httptest.ResponseRecorder 不行）：接管拿到管線的伺服器端。
type hijackable struct {
	*httptest.ResponseRecorder
	server net.Conn
}

func (h *hijackable) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return h.server, bufio.NewReadWriter(bufio.NewReader(h.server), bufio.NewWriter(h.server)), nil
}

// closedSoon 確認管線的另一端在時限內被關掉（讀到錯誤）。
func closedSoon(t *testing.T, client net.Conn) {
	t.Helper()
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("伺服器端應已關掉連線，讀到 %v", err)
	}
}

// 未完成握手滿了：中介層把最舊那條接管走的連線關掉，處理者讀 Hello 時馬上失敗，不用等到逾時。
func TestMiddlewareClosesEvicted(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(10, 1, 10))
	hijacked := make(chan net.Conn, 1)
	srv := c.Middleware(peer, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack() // WebSocket 函式庫接管連線的方式
		if err != nil {
			t.Errorf("接管失敗：%v", err)
			return
		}
		hijacked <- conn
		_, _ = conn.Read(make([]byte, 1)) // 等 Hello
		if err := sourcelimit.FromContext(r.Context()).Established(); !errors.Is(err, sourcelimit.ErrEvicted) {
			t.Errorf("被擠掉的連線完成握手應回 ErrEvicted，得到 %v", err)
		}
	}))
	server, client := net.Pipe()
	done := make(chan struct{})
	go func() {
		srv.ServeHTTP(&hijackable{httptest.NewRecorder(), server}, request("192.0.2.1:1"))
		close(done)
	}()
	<-hijacked
	tk := acquire(t, c, v6a) // 擠掉上面那條
	closedSoon(t, client)
	<-done
	established(t, tk, nil)
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 1, EvictedPending: 1})
}

// 還沒接管就被擠掉：之後接管時馬上關掉，回錯誤。
func TestMiddlewareEvictedBeforeHijack(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(10, 1, 10))
	entered, evicted := make(chan struct{}), make(chan struct{})
	srv := c.Middleware(peer, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-evicted
		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			t.Errorf("被擠掉之後接管應失敗，卻拿到 %v", conn)
		}
	}))
	server, client := net.Pipe()
	done := make(chan struct{})
	go func() {
		srv.ServeHTTP(&hijackable{httptest.NewRecorder(), server}, request("192.0.2.1:1"))
		close(done)
	}()
	<-entered
	acquire(t, c, v6a)
	close(evicted)
	closedSoon(t, client)
	<-done
	stats(t, c, sourcelimit.ConnStats{Blocks: 1, Conns: 1, Pending: 1, EvictedPending: 1})
}

// 握手完成時來源數已滿：這條被拒，中介層把接管走的連線關掉。處理者沒看回傳值也一樣（審查建議：Go 不會提醒呼叫端沒看）。
func TestMiddlewareClosesRejected(t *testing.T) {
	t.Parallel()
	c := newConns(t, flat(10, 10, 1))
	hijacked, proceed, got := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	srv := c.Middleware(peer, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("接管失敗：%v", err)
			return
		}
		close(hijacked)
		<-proceed
		got <- sourcelimit.FromContext(r.Context()).Established() // 只記下來，不照回傳值關線
		_, _ = conn.Read(make([]byte, 1))                         // 中介層關掉之後才會回來
	}))
	server, client := net.Pipe()
	done := make(chan struct{})
	go func() {
		srv.ServeHTTP(&hijackable{httptest.NewRecorder(), server}, request("192.0.2.1:1"))
		close(done)
	}()
	<-hijacked
	joined(t, c, v6a) // 別的來源先完成握手，全站的來源數滿了
	close(proceed)
	closedSoon(t, client)
	<-done
	if err := <-got; !errors.Is(err, sourcelimit.ErrSources) {
		t.Fatalf("握手完成時來源數已滿應回 ErrSources，得到 %v", err)
	}
	stats(t, c, sourcelimit.ConnStats{Sources: 1, Blocks: 1, Conns: 1, RejectedSources: 1})
}

// 和三款遊戲同一個 WebSocket 函式庫走真的連線：沒送 Hello 的最舊連線被關掉，送了 Hello 的照常完成握手。
// 被擠掉的那條有兩種先後，兩種都要收得乾淨：
//   - 接管完才被擠掉：中介層關掉接管走的連線，處理者讀到斷線；
//   - 被擠掉時還在接管：函式庫先寫 101、net/http 在接管時就把它送到用戶端，用戶端的 Dial 已經回來，
//     中介層卻還沒記下這條連線；這時被擠掉，接管回 ErrEvicted、Accept 失敗（CI 偶發的就是這個順序，L-1303）。
func TestMiddlewareWebSocket(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		slow bool  // 第一條的接管停在「101 已送出」與「交回中介層」之間，第二條完成握手才放行
		want error // 被擠掉的那條，處理者拿到的結果；nil 表示要在讀取時斷線（不是接管失敗）
	}{
		{name: "接管完才被擠掉"},
		{name: "被擠掉時還在接管", slow: true, want: sourcelimit.ErrEvicted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			websocketEvicted(t, tc.slow, tc.want)
		})
	}
}

// slowHijack 讓接管停在「底層已接管、101 已送到用戶端」之後、交回中介層之前，直到 gate 關上。
type slowHijack struct {
	http.ResponseWriter
	gate <-chan struct{}
}

func (w slowHijack) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w slowHijack) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		<-w.gate
	}
	return conn, rw, err
}

func websocketEvicted(t *testing.T, slow bool, want error) {
	t.Helper()
	c := newConns(t, flat(10, 1, 10))
	results, accepted := make(chan error, 2), make(chan struct{}, 2)
	mw := c.Middleware(peer, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			results <- err // 被擠掉時還在接管：接管失敗、Accept 回錯誤（三款都直接 return），一樣交回結果，不吞掉
			return
		}
		accepted <- struct{}{}
		defer func() { _ = ws.CloseNow() }()
		ctx := context.WithoutCancel(r.Context()) // 三款都這樣延長連線的 context
		if _, _, err := ws.Read(ctx); err != nil {
			results <- err
			return
		}
		results <- sourcelimit.FromContext(ctx).Established()
	}))
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	var first atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow && first.CompareAndSwap(false, true) {
			w = slowHijack{ResponseWriter: w, gate: gate}
		}
		mw.ServeHTTP(w, r)
	}))
	defer srv.Close()
	defer release() // 先放行卡住的接管，srv.Close 才不會等它
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	wait := func(what string, ch <-chan struct{}) { // 改壞時不要卡到整包測試逾時
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal(what)
		}
	}
	result := func() error {
		select {
		case got := <-results:
			return got
		case <-ctx.Done():
			t.Fatal("等不到處理者的結果：被擠掉的連線沒有關掉，或處理者沒交回結果？")
			return nil
		}
	}
	idle, _, err := websocket.Dial(ctx, url, nil) //nolint:bodyclose // 函式庫說明：升級成功時不必關 body
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idle.CloseNow() }()
	if !slow {
		wait("第一條的 Accept 沒回來", accepted) // 中介層已記下接管走的連線，第二條才擠它
	}
	hello, _, err := websocket.Dial(ctx, url, nil) //nolint:bodyclose // 同上
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hello.CloseNow() }()
	release()
	switch got := result(); {
	case want != nil && !errors.Is(got, want):
		t.Fatalf("被擠掉的那條應得到 %v，得到 %v", want, got)
	case want == nil && (got == nil || errors.Is(got, sourcelimit.ErrEvicted)):
		t.Fatalf("接管完才被擠掉的那條應在讀取時斷線，得到 %v", got)
	}
	if _, _, err := idle.Read(ctx); err == nil {
		t.Fatal("被擠掉的那條在用戶端應讀到連線關閉")
	}
	if err := hello.Write(ctx, websocket.MessageBinary, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := result(); err != nil {
		t.Fatalf("送了 Hello 的那條應完成握手：%v", err)
	}
}
