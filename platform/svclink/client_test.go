package svclink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// newTestClient 建一個呼叫端，位子別名依序解析成 addrs（每個別名一個位址；"" 表示解析失敗）。
func newTestClient(t *testing.T, cfg ClientConfig, addrs ...netip.AddrPort) *Client {
	t.Helper()
	if len(cfg.Hosts) == 0 {
		for i := range addrs {
			cfg.Hosts = append(cfg.Hosts, fmt.Sprintf("slot-%d", i))
		}
	}
	if cfg.Port == 0 {
		cfg.Port = 1
	}
	if cfg.Now == nil {
		cfg.Now = fixedNow
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 3 * time.Second
	}
	if cfg.Resolve == nil {
		byHost := map[string]netip.AddrPort{}
		for i, h := range cfg.Hosts {
			if i < len(addrs) {
				byHost[h] = addrs[i]
			}
		}
		cfg.Resolve = func(_ context.Context, host string, _ uint16) ([]netip.AddrPort, error) {
			a, ok := byHost[host]
			if !ok || !a.IsValid() {
				return nil, errors.New("查無此名")
			}
			return []netip.AddrPort{a}, nil
		}
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient：%v", err)
	}
	return c
}

// deadAddr 是一個沒有人在聽的位址：連線會被拒。
func deadAddr(t *testing.T) netip.AddrPort {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := netip.MustParseAddrPort(l.Addr().String())
	_ = l.Close()
	return a
}

type env struct {
	ca  *testCA
	srv *Bundle
	cli *Bundle
}

func newEnv(t *testing.T) env {
	t.Helper()
	ca := newCA(t)
	return env{ca: ca, srv: ca.bundleFor(t, gameID, RoleServer), cli: ca.bundleFor(t, backoffice, RoleClient)}
}

// 驗收 SL3：呼叫端核對伺服器的身分；冒名的伺服器握手失敗，請求沒送出去。
func TestClientRejectsImpostorServer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	stranger := newCA(t)
	for name, b := range map[string]*Bundle{
		"別的 CA 簽的同名伺服器": stranger.bundleFor(t, gameID, RoleServer),
		"同一個 CA 的別款遊戲":  e.ca.bundleFor(t, otherGame, RoleServer),
	} {
		h := &counter{}
		// 冒名者接受任何呼叫端（它自己的 CA），所以處理程式有沒有被呼叫，只取決於呼叫端有沒有把請求送出去。
		cfg := ServerConfig{Bundle: b, Caller: backoffice, Scope: ScopeBackoffice()}
		_, addr := startServer(t, cfg, Read("GET /x", h))
		c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, addr)
		if _, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}); !errors.Is(err, ErrNotDelivered) {
			t.Errorf("%s：應該是 ErrNotDelivered，得 %v", name, err)
		}
		if h.n.Load() != 0 {
			t.Errorf("%s：請求送到了冒名者", name)
		}
	}
}

// 驗收 SL7：呼叫端的分類。
func TestClientClassifiesErrors(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	get := Request{Method: http.MethodGet, Path: "/x"}

	// 解析不到、連線被拒：沒送到。
	if _, err := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, netip.AddrPort{}).Do(ctx, get); !errors.Is(err, ErrNotDelivered) {
		t.Errorf("解析不到：%v", err)
	}
	if _, err := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, deadAddr(t)).Do(ctx, get); !errors.Is(err, ErrNotDelivered) {
		t.Errorf("連線被拒：%v", err)
	}

	// 伺服器拒絕用戶端憑證（這個監聽只收 gm）：TLS 1.3 下呼叫端握手成功、第一次讀才知道，歸在可能已送到。
	h := &counter{}
	_, gmOnly := startServer(t, ServerConfig{Bundle: e.srv, Caller: gm, Scope: ScopeControl()}, Read("GET /x", h))
	if _, err := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, gmOnly).Do(ctx, get); !errors.Is(err, ErrMaybeDelivered) {
		t.Errorf("伺服器拒絕用戶端憑證：%v", err)
	}
	if h.n.Load() != 0 {
		t.Error("伺服器拒絕用戶端憑證時，處理程式不該被呼叫")
	}

	// 逾時：處理程式一直不回。等待上限用整秒：同一個上限也要涵蓋撥號與握手，太短時負載一高就先在握手用完，變成沒送到（lessons L-1312）。
	block := make(chan struct{})
	defer close(block)
	slow := HandlerFunc(func(http.ResponseWriter, *http.Request, Scope) { <-block })
	_, slowAddr := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", slow))
	c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, Timeout: 2 * time.Second}, slowAddr)
	if _, err := c.Do(ctx, get); !errors.Is(err, ErrMaybeDelivered) {
		t.Errorf("逾時：%v", err)
	}

	// 412：目標改變。
	s, addr := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice(), Slot: "a"}, Write("POST /w", &counter{}))
	c = newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, addr)
	tg, err := c.Target(ctx)
	if err != nil || tg.Slot != s.Target().Slot || tg.Boot != s.Target().Boot {
		t.Fatalf("Target：%+v %v，伺服器是 %+v", tg, err, s.Target())
	}
	stale := tg
	stale.Boot = newBoot()
	w := Request{Method: http.MethodPost, Path: "/w", Header: http.Header{HeaderIdempotencyKey: {"k-1"}}}
	if _, err = c.Write(ctx, stale, w); !errors.Is(err, ErrTargetChanged) {
		t.Errorf("開機編號不同：%v", err)
	}
	if res, werr := c.Write(ctx, tg, w); werr != nil || res.Status != http.StatusOK {
		t.Errorf("對的目標：%v %v", res, werr)
	}
	// 寫入沒帶 Idempotency-Key、或 Target 不是從 Client.Target 來的：不送。
	if _, err = c.Write(ctx, tg, Request{Method: http.MethodPost, Path: "/w"}); !errors.Is(err, ErrConfig) {
		t.Errorf("沒帶 Idempotency-Key：%v", err)
	}
	if _, err = c.Write(ctx, s.Target(), w); !errors.Is(err, ErrConfig) {
		t.Errorf("自己組的 Target：%v", err)
	}
}

// 驗收 SL7、SL8：讀取依序試每個位址，第一個連不上就試下一個。
func TestReadTriesEachAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := &counter{}
	_, good := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", h))
	c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, netip.AddrPort{}, deadAddr(t), good)
	res, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"})
	if err != nil || res.Status != http.StatusOK || string(res.Body) != "ok:"+string(backoffice) {
		t.Fatalf("得 %v %v", res, err)
	}
	// 同一個名稱解析出多個位址時也逐一試。
	dead := deadAddr(t)
	c2 := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, Hosts: []string{"both"}, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) {
		return []netip.AddrPort{dead, good}, nil
	}})
	if res, err = c2.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}); err != nil || res.Status != http.StatusOK {
		t.Fatalf("同名多位址：%v %v", res, err)
	}
	if self, peer := c2.Expiry(); !self.Equal(e.cli.Expiry()) || !peer.Equal(e.srv.Expiry()) {
		t.Fatalf("到期時刻：%v %v", self, peer)
	}
}

// hangingAddr 是一個收下連線之後什麼都不回的位址：握手會一直等。
func hangingAddr(t *testing.T) netip.AddrPort {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	go func() {
		for {
			c, aerr := l.Accept()
			if aerr != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
	return netip.MustParseAddrPort(l.Addr().String())
}

// 驗收 SL7：讀取時每個位址分到一樣長的撥號與握手時間，第一個位址卡住不回應，也輪得到下一個。
func TestReadSkipsHangingAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, good := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", &counter{}))
	// 等待上限要有限，第一個位址才會放棄；兩個位址各分一半，第二個位址的握手分到 1 秒，比負載造成的延遲大得多（lessons L-1312）。
	c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, Timeout: 2 * time.Second}, hangingAddr(t), good)
	if res, err := c.Do(t.Context(), Request{Method: http.MethodGet, Path: "/x"}); err != nil || res.Status != http.StatusOK {
		t.Fatalf("第一個位址卡住時要換到第二個：%v %v", res, err)
	}
}

// 驗收 SL7：寫入不換位址。位子 a 停了（沒送到）或卡住（可能已送到），位子 b 都不會收到寫入。
func TestWriteNeverSwitchesAddress(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := context.Background()
	release, arrived := make(chan struct{}), make(chan struct{})
	defer close(release)
	var (
		stuck  atomic.Bool
		arrive sync.Once
	)
	aH := HandlerFunc(func(w http.ResponseWriter, _ *http.Request, _ Scope) {
		if stuck.Load() {
			arrive.Do(func() { close(arrived) })
			<-release
		}
		_, _ = io.WriteString(w, "a")
	})
	bH := &counter{}
	a, aAddr := startServer(t, ServerConfig{Bundle: e.srv, Caller: gm, Scope: ScopeControl(), Slot: "a"}, Write("POST /w", aH))
	_, bAddr := startServer(t, ServerConfig{Bundle: e.srv, Caller: gm, Scope: ScopeControl(), Slot: "b"}, Write("POST /w", bH))
	gmB := e.ca.bundleFor(t, gm, RoleClient)
	c := newTestClient(t, ClientConfig{Bundle: gmB, Server: gameID}, aAddr, bAddr)
	tg, err := c.Target(ctx)
	if err != nil || tg.Slot != "a" {
		t.Fatalf("Target 應該是第一個位子：%+v %v", tg, err)
	}
	w := Request{Method: http.MethodPost, Path: "/w", Header: http.Header{HeaderIdempotencyKey: {"k-1"}}}
	// 卡住：位子 a 收到寫入之後呼叫端才放棄等待，一定是可能已送到；不靠短的等待上限（lessons L-1312）。
	stuck.Store(true)
	sctx, giveUp := context.WithCancel(ctx)
	go func() {
		<-arrived
		giveUp()
	}()
	_, err = c.Write(sctx, tg, w)
	giveUp()
	if !errors.Is(err, ErrMaybeDelivered) {
		t.Fatalf("位子 a 卡住：%v", err)
	}
	shutCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	_ = a.Shutdown(shutCtx) // 卡住的請求還在，等不完也沒關係：監聽已經關了
	cancel()
	if _, err = c.Write(ctx, tg, w); !errors.Is(err, ErrNotDelivered) {
		t.Fatalf("位子 a 停了：%v", err)
	}
	if bH.n.Load() != 0 {
		t.Fatal("寫入換到了位子 b")
	}
	// 讀取照常換位子。
	if tg2, err := c.Target(ctx); err != nil || tg2.Slot != "b" {
		t.Fatalf("讀取要換到位子 b：%+v %v", tg2, err)
	}
}

// 驗收 SL8：不跟轉址。
func TestClientNoRedirect(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	there := &counter{}
	redirect := HandlerFunc(func(w http.ResponseWriter, r *http.Request, _ Scope) {
		http.Redirect(w, r, "/there", http.StatusFound)
	})
	_, addr := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /here", redirect), Read("GET /there", there))
	res, err := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, addr).Do(context.Background(), Request{Method: http.MethodGet, Path: "/here"})
	if err != nil || res.Status != http.StatusFound || there.n.Load() != 0 {
		t.Fatalf("得 %v %v，轉址目標被呼叫 %d 次", res, err, there.n.Load())
	}
}

// 驗收 SL8：不吃代理環境變數。代理設成連不上的位址，照樣直連成功。
func TestClientIgnoresProxyEnv(t *testing.T) {
	dead := deadAddr(t)
	t.Setenv("HTTPS_PROXY", "http://"+dead.String())
	t.Setenv("https_proxy", "http://"+dead.String())
	t.Setenv("ALL_PROXY", "http://"+dead.String())
	t.Setenv("NO_PROXY", "")
	e := newEnv(t)
	h := &counter{}
	_, addr := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", h))
	if res, err := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID}, addr).Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}); err != nil || res.Status != http.StatusOK {
		t.Fatalf("設了代理也要直連：%v %v", res, err)
	}
}

// 驗收 SL8：回應本文有上限；超過算讀回應失敗（可能已送到）。
func TestClientResponseLimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	big := HandlerFunc(func(w http.ResponseWriter, _ *http.Request, _ Scope) {
		_, _ = io.WriteString(w, strings.Repeat("x", 11))
	})
	_, addr := startServer(t, ServerConfig{Bundle: e.srv, Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", big))
	c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, MaxResponseBytes: 10}, addr)
	if _, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}); !errors.Is(err, ErrMaybeDelivered) {
		t.Fatalf("超過上限：%v", err)
	}
	c = newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, MaxResponseBytes: 11}, addr)
	if res, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"}); err != nil || len(res.Body) != 11 {
		t.Fatalf("剛好上限：%v %v", res, err)
	}
}

// 呼叫端的設定與請求形狀不合規則時，什麼都不送。
func TestClientConfig(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for name, cfg := range map[string]ClientConfig{
		"沒有憑據":      {Server: gameID, Hosts: []string{"a"}, Port: 1, Now: fixedNow},
		"用伺服器憑據":    {Bundle: e.srv, Server: gameID, Hosts: []string{"a"}, Port: 1, Now: fixedNow},
		"沒有位子別名":    {Bundle: e.cli, Server: gameID, Port: 1, Now: fixedNow},
		"沒有埠":       {Bundle: e.cli, Server: gameID, Hosts: []string{"a"}, Now: fixedNow},
		"伺服器身分寫法不對": {Bundle: e.cli, Server: "baccarat", Hosts: []string{"a"}, Port: 1, Now: fixedNow},
		"逾時是負的":     {Bundle: e.cli, Server: gameID, Hosts: []string{"a"}, Port: 1, Timeout: -1, Now: fixedNow},
		"沒有時鐘":      {Bundle: e.cli, Server: gameID, Hosts: []string{"a"}, Port: 1},
	} {
		if _, err := NewClient(cfg); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", name, err)
		}
	}
	var dialed atomic.Int32
	c := newTestClient(t, ClientConfig{Bundle: e.cli, Server: gameID, Hosts: []string{"a"}, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) {
		dialed.Add(1)
		return nil, nil
	}})
	for _, req := range []Request{{Method: http.MethodGet, Path: "x"}, {Method: "", Path: "/x"}, {Method: http.MethodGet, Path: "/x\n"}, {Method: http.MethodGet, Path: "/" + strings.Repeat("x", 2048)}} {
		if _, err := c.Do(context.Background(), req); !errors.Is(err, ErrConfig) {
			t.Errorf("%q %q：應該回 ErrConfig，得 %v", req.Method, req.Path, err)
		}
	}
	if dialed.Load() != 0 {
		t.Fatal("請求形狀不對時不該去解析位址")
	}
	// 帶查詢字串的長路徑（超過冪等鍵的 128 字元）照樣送：這裡解析不到位址，所以是沒送到。
	if _, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/x?q=" + strings.Repeat("y", 300)}); !errors.Is(err, ErrNotDelivered) {
		t.Errorf("長路徑：%v", err)
	}
}
