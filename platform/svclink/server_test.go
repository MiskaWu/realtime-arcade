package svclink

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var loopEdge = netip.MustParsePrefix("127.0.0.0/24")

// counter 是會記下被呼叫幾次的處理程式。
type counter struct {
	n     atomic.Int32
	scope atomic.Value
}

func (c *counter) ServeScoped(w http.ResponseWriter, r *http.Request, s Scope) {
	c.n.Add(1)
	c.scope.Store(s)
	_, _ = io.WriteString(w, "ok:"+string(Peer(r)))
}

// startServer 在 127.0.0.1 開一個監聽，測試結束時關掉。回傳伺服器與位址。
func startServer(t *testing.T, cfg ServerConfig, routes ...Route) (*Server, netip.AddrPort) {
	t.Helper()
	if !cfg.Addr.IsValid() {
		cfg.Addr = netip.MustParseAddrPort("127.0.0.1:0")
	}
	if !cfg.Edge.IsValid() {
		cfg.Edge = loopEdge
	}
	if cfg.Slot == "" {
		cfg.Slot = "a"
	}
	if cfg.PerSource == 0 {
		cfg.PerSource = 4
	}
	if cfg.Now == nil {
		cfg.Now = fixedNow
	}
	s, err := NewServer(cfg, routes...)
	if err != nil {
		t.Fatalf("NewServer：%v", err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatalf("Start：%v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return s, netip.MustParseAddrPort(addr.String())
}

// rawGet 用自己組的 TLS 設定打一次 GET：給「不合規則的呼叫端」用（svclink 的 Client 不會載入不合規則的憑證）。
// 回傳狀態碼；握手或讀回應失敗回錯誤。
func rawGet(t *testing.T, addr netip.AddrPort, cfg *tls.Config, path string) (int, error) {
	t.Helper()
	d := tls.Dialer{Config: cfg}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "tcp", addr.String())
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+string(gameID)+path, nil)
	if err = req.Write(c); err != nil {
		return 0, err
	}
	res, err := http.ReadResponse(bufio.NewReader(c), req)
	if err != nil {
		return 0, err
	}
	_ = res.Body.Close()
	return res.StatusCode, nil
}

// clientTLS 組一個呼叫端的 TLS 設定：出示 cert（可以是 nil），信 roots，核對伺服器身分。
func clientTLS(roots *x509.CertPool, certs ...tls.Certificate) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: string(gameID), Certificates: certs, Time: fixedNow}
}

func pool(cas ...*testCA) *x509.CertPool {
	p := x509.NewCertPool()
	for _, ca := range cas {
		p.AddCert(ca.cert)
	}
	return p
}

func pair(t *testing.T, keyPEM, certPEM []byte) tls.Certificate {
	t.Helper()
	c, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 驗收 SL3：握手時認人。各種不合規則的呼叫端都拿不到回應，處理程式沒被呼叫；對的呼叫端拿得到，處理程式看得到它的身分。
func TestServerRejects(t *testing.T) {
	t.Parallel()
	ca, stranger := newCA(t), newCA(t)
	h := &counter{}
	_, addr := startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", h))

	good := ca.tlsCert(t, backoffice, RoleClient)
	if code, err := rawGet(t, addr, clientTLS(pool(ca), good), "/x"); err != nil || code != http.StatusOK || h.n.Load() != 1 {
		t.Fatalf("對的呼叫端：%d %v，處理程式 %d 次", code, err, h.n.Load())
	}
	if s, _ := h.scope.Load().(Scope); s != ScopeBackoffice() {
		t.Fatalf("處理程式拿到的範圍：%v", s)
	}

	issue := func(c *testCA, id Identity, role Role, mutate ...func(*x509.Certificate)) tls.Certificate {
		return c.tlsCert(t, id, role, mutate...)
	}
	bad := map[string][]tls.Certificate{
		"沒有用戶端憑證":      nil,
		"別的 CA 簽的同名憑證": {issue(stranger, backoffice, RoleClient)},
		"同一個 CA 的別的身分": {issue(ca, gm, RoleClient)},
		"出示伺服器用途的憑證":   {issue(ca, backoffice, RoleServer)},
		"CN 對但 SAN 不對": {issue(ca, gm, RoleClient, withCN(string(backoffice)))},
		"兩個 DNS SAN":   {issue(ca, backoffice, RoleClient, withDNS(string(backoffice), string(gm)))},
		"沒有 EKU":       {issue(ca, backoffice, RoleClient, withEKU())},
		"任意用途的 EKU":    {issue(ca, backoffice, RoleClient, withEKU(x509.ExtKeyUsageAny))},
		"過期":           {issue(ca, backoffice, RoleClient, expiredAt(t0.Add(-time.Minute)))},
		"拿 CA 當葉憑證":    {issue(ca, backoffice, RoleClient, asCA())},
		"帶 IP SAN":     {issue(ca, backoffice, RoleClient, withIP("127.0.0.1"))},
	}
	for name, certs := range bad {
		if code, err := rawGet(t, addr, clientTLS(pool(ca), certs...), "/x"); err == nil {
			t.Errorf("%s：拿到回應 %d", name, code)
		}
	}
	if n := h.n.Load(); n != 1 {
		t.Fatalf("不合規則的呼叫端呼叫到處理程式 %d 次", n-1)
	}
}

// 驗收 SL3：TLS 1.3 以外的版本握手失敗。
func TestTLS13Only(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	h := &counter{}
	_, addr := startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", h))
	cfg := clientTLS(pool(ca), ca.tlsCert(t, backoffice, RoleClient))
	cfg.MinVersion, cfg.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
	if _, err := rawGet(t, addr, cfg, "/x"); err == nil || h.n.Load() != 0 {
		t.Fatalf("TLS 1.2 應該握手失敗：%v", err)
	}
}

// 驗收 SL4：換 CA 時新舊兩組混在一起（D-2026-12-10-P-01），驗目標不驗機制：同一把 CA 的兩格通；
// 跨 CA 的兩格都在呼叫端握手就失敗、歸「沒送到」、處理程式沒被呼叫；讀取換到同一把 CA 的位子；
// 寫入在對方換了 CA 之後回「沒送到」，不是「可能已送到」。
func TestRotationMatrix(t *testing.T) {
	t.Parallel()
	oldCA, caNew := newCA(t), newCA(t)
	ctx := context.Background()
	get := Request{Method: http.MethodGet, Path: "/x"}
	servers := map[string]*testCA{"舊伺服器": oldCA, "新伺服器": caNew}
	clients := map[string]*testCA{"舊呼叫端": oldCA, "新呼叫端": caNew}
	addrs := map[string]netip.AddrPort{}
	handlers := map[string]*counter{}
	for name, ca := range servers {
		handlers[name] = &counter{}
		_, addrs[name] = startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /x", handlers[name]))
	}
	for cn, cca := range clients {
		cli := cca.bundleFor(t, backoffice, RoleClient)
		for sn, sca := range servers {
			before := handlers[sn].n.Load()
			res, err := newTestClient(t, ClientConfig{Bundle: cli, Server: gameID}, addrs[sn]).Do(ctx, get)
			switch {
			case cca == sca && (err != nil || res.Status != http.StatusOK):
				t.Errorf("%s → %s（同一把 CA）：%v %v", cn, sn, res, err)
			case cca != sca && !errors.Is(err, ErrNotDelivered):
				t.Errorf("%s → %s（跨 CA）：應該是 ErrNotDelivered，得 %v", cn, sn, err)
			case cca != sca && handlers[sn].n.Load() != before:
				t.Errorf("%s → %s（跨 CA）：處理程式被呼叫了", cn, sn)
			}
		}
		// 讀取：第一個位子跨 CA、第二個同一把，換到第二個拿到 200。
		other := map[*testCA]string{oldCA: "新伺服器", caNew: "舊伺服器"}[cca]
		same := map[*testCA]string{oldCA: "舊伺服器", caNew: "新伺服器"}[cca]
		if res, err := newTestClient(t, ClientConfig{Bundle: cli, Server: gameID}, addrs[other], addrs[same]).Do(ctx, get); err != nil || res.Status != http.StatusOK {
			t.Errorf("%s 讀取要換到同一把 CA 的位子：%v %v", cn, res, err)
		}
	}

	// 寫入：取得目標之後，對方在同一個位址換成新 CA 重開；寫入回「沒送到」，可以安全重來。
	h := &counter{}
	s, addr := startServer(t, ServerConfig{Bundle: oldCA.bundleFor(t, gameID, RoleServer), Caller: gm, Scope: ScopeControl()}, Write("POST /w", h))
	c := newTestClient(t, ClientConfig{Bundle: oldCA.bundleFor(t, gm, RoleClient), Server: gameID}, addr)
	tg, err := c.Target(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = s.Shutdown(sctx); err != nil {
		t.Fatal(err)
	}
	startServer(t, ServerConfig{Bundle: caNew.bundleFor(t, gameID, RoleServer), Caller: gm, Scope: ScopeControl(), Addr: addr}, Write("POST /w", h))
	w := Request{Method: http.MethodPost, Path: "/w", Header: http.Header{HeaderIdempotencyKey: {"k-1"}}}
	if _, err = c.Write(ctx, tg, w); !errors.Is(err, ErrNotDelivered) {
		t.Fatalf("對方換了 CA 之後的寫入：應該是 ErrNotDelivered，得 %v", err)
	}
	if h.n.Load() != 0 {
		t.Fatal("寫入不該送到換了 CA 的伺服器")
	}
}

// 驗收 SL5：沒宣告的路徑 404；保留路徑、重複路徑、寫入路由的方法不對，建立就失敗。
func TestRoutes(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	h := &counter{}
	base := ServerConfig{Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow}
	for name, routes := range map[string][]Route{
		"保留給 svclink 的路徑": {Read("GET /svclink/v1/x", h)},
		"重複的路徑":           {Read("GET /x", h), Read("GET /x", h)},
		"寫入用 GET":         {Write("GET /x", h)},
		"寫入沒寫方法":          {Write("/x", h)},
		"路徑不是 / 開頭":       {Read("GET x", h)},
		"沒有處理程式":          {Read("GET /x", nil)},
		"不合法的樣式":          {Read("GET /{", h)},
	} {
		if _, err := NewServer(base, routes...); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", name, err)
		}
	}
	s, err := NewServer(base, Read("GET /x", h))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/x": http.StatusOK, "/y": http.StatusNotFound, "/": http.StatusNotFound, TargetPath: http.StatusOK} {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("%s：得 %d，應該是 %d", path, w.Code, want)
		}
	}
}

// 每個回應（讀取、寫入被前置條件擋下、查位子、找不到）都帶這個監聽的位子與開機編號：
// 讀取端靠它分出回應來自哪一次啟動（SPEC §4 記憶體儲存的遊戲，裁決 D-2026-12-11-D-02）。
func TestResponsesCarryTarget(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	s, err := NewServer(ServerConfig{Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "b", PerSource: 4, Now: fixedNow},
		Read("GET /x", &counter{}), Write("POST /w", &counter{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, rq := range []struct{ method, path string }{{http.MethodGet, "/x"}, {http.MethodPost, "/w"}, {http.MethodGet, TargetPath}, {http.MethodGet, "/nope"}} {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), rq.method, rq.path, nil))
		if got := w.Header().Get(HeaderSlot); got != "b" {
			t.Errorf("%s %s（%d）：%s 是 %q，應該是 b", rq.method, rq.path, w.Code, HeaderSlot, got)
		}
		if got := w.Header().Get(HeaderBoot); got == "" || got != s.Target().Boot {
			t.Errorf("%s %s（%d）：%s 是 %q，應該是這個監聽的開機編號", rq.method, rq.path, w.Code, HeaderBoot, got)
		}
	}
}

// 驗收 SL5：零值範圍是最窄，所有路由（含查位子）一律 404，處理程式沒被呼叫。
func TestZeroScopeDeniesAll(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	h := &counter{}
	s, err := NewServer(ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow},
		Read("GET /x", h), Write("POST /w", h))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*http.Request{
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil),
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/w", nil),
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, TargetPath, nil),
	} {
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s：得 %d，應該是 404", r.Method, r.URL.Path, w.Code)
		}
	}
	if h.n.Load() != 0 {
		t.Fatal("零值範圍呼叫到處理程式")
	}
}

// 驗收 SL5：不看範圍的處理程式只能掛在控制範圍。
func TestPlainOnlyOnControl(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	plainH := Plain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for s, caller := range map[Scope]Identity{ScopeBackoffice(): backoffice, ScopeInternal(): internalID, {}: backoffice} {
		cfg := ServerConfig{Bundle: b, Caller: caller, Scope: s, Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow}
		if _, err := NewServer(cfg, Read("GET /x", plainH)); !errors.Is(err, ErrConfig) {
			t.Errorf("%s 範圍掛 Plain：應該回 ErrConfig，得 %v", s, err)
		}
	}
	cfg := ServerConfig{Bundle: b, Caller: gm, Scope: ScopeControl(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow}
	if _, err := NewServer(cfg, Read("GET /x", plainH), Write("POST /w", plainH)); err != nil {
		t.Fatalf("控制範圍要能掛 Plain：%v", err)
	}
}

// 驗收 SL5：控制範圍的讀取路由只收 GET 與 HEAD。寫入用的方法或不寫方法的讀取路由會繞過寫入的前置條件，建立就失敗；
// 其他範圍的讀取照舊可以用 POST（統計端點）。
func TestControlReadsAreGetOnly(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	h := &counter{}
	base := ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: gm, Scope: ScopeControl(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow}
	for _, p := range []string{"/x", "POST /x", "PUT /x", "PATCH /x", "DELETE /x", "OPTIONS /x"} {
		if _, err := NewServer(base, Read(p, h)); !errors.Is(err, ErrConfig) {
			t.Errorf("控制範圍的讀取路由 %q：應該回 ErrConfig，得 %v", p, err)
		}
	}
	if _, err := NewServer(base, Read("GET /x", h), Read("HEAD /y", h)); err != nil {
		t.Fatalf("控制範圍的 GET、HEAD 讀取：%v", err)
	}
	bo := base
	bo.Caller, bo.Scope = backoffice, ScopeBackoffice()
	if _, err := NewServer(bo, Read("POST /x", h), Read("/y", h)); err != nil {
		t.Fatalf("營運後台範圍的 POST 讀取：%v", err)
	}
}

// 驗收 SL6：寫入的前置條件。
func TestWritePreconditions(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	h := &counter{}
	s, err := NewServer(ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: gm, Scope: ScopeControl(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "b", PerSource: 4, Now: fixedNow},
		Write("POST /w", h), Read("GET /r", h))
	if err != nil {
		t.Fatal(err)
	}
	tg := s.Target()
	if tg.Slot != "b" || len(tg.Boot) != 32 {
		t.Fatalf("位子與開機編號：%+v", tg)
	}
	send := func(path string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		return w
	}
	full := map[string]string{HeaderIdempotencyKey: "k-1", HeaderExpectSlot: tg.Slot, HeaderExpectBoot: tg.Boot}
	without := func(k string) map[string]string {
		m := map[string]string{}
		for kk, v := range full {
			if kk != k {
				m[kk] = v
			}
		}
		return m
	}
	with := func(k, v string) map[string]string {
		m := without(k)
		m[k] = v
		return m
	}
	for name, hdr := range map[string]map[string]string{
		"沒有 Idempotency-Key":   without(HeaderIdempotencyKey),
		"沒有預期的位子":              without(HeaderExpectSlot),
		"沒有預期的開機編號":            without(HeaderExpectBoot),
		"Idempotency-Key 有空白":  with(HeaderIdempotencyKey, "a b"),
		"Idempotency-Key 超過上限": with(HeaderIdempotencyKey, string(make([]byte, maxIdempotencyKey+1))),
	} {
		w := send("/w", hdr)
		if w.Code != http.StatusPreconditionRequired || w.Header().Get(HeaderError) != errorPreconditionRequired {
			t.Errorf("%s：得 %d %q，應該是 428", name, w.Code, w.Header().Get(HeaderError))
		}
	}
	for name, hdr := range map[string]map[string]string{
		"位子不同":   with(HeaderExpectSlot, "a"),
		"開機編號不同": with(HeaderExpectBoot, newBoot()),
	} {
		w := send("/w", hdr)
		if w.Code != http.StatusPreconditionFailed || w.Header().Get(HeaderError) != errorTargetChanged {
			t.Errorf("%s：得 %d %q，應該是 412", name, w.Code, w.Header().Get(HeaderError))
		}
	}
	if h.n.Load() != 0 {
		t.Fatal("前置條件不合時呼叫到處理程式")
	}
	if w := send("/w", full); w.Code != http.StatusOK || h.n.Load() != 1 {
		t.Fatalf("前置條件都對：得 %d", w.Code)
	}
	rw := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rw, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/r", nil))
	if rw.Code != http.StatusOK || h.n.Load() != 2 {
		t.Fatalf("讀取路由不看前置條件：得 %d", rw.Code)
	}
}

// 驗收 SL6：開機編號每個伺服器不同（重開後舊的被拒）。
func TestBootIDDiffersPerServer(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	seen := map[string]bool{}
	for range 64 {
		s, err := NewServer(ServerConfig{Bundle: b, Caller: gm, Scope: ScopeControl(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow})
		if err != nil {
			t.Fatal(err)
		}
		if seen[s.Target().Boot] {
			t.Fatal("開機編號重複")
		}
		seen[s.Target().Boot] = true
	}
}

// 驗收 SL9：設定只給每來源上限，未完成握手的上限照網段算；網段要是 IPv4 /24 或更窄。
func TestLimitsFromEdge(t *testing.T) {
	t.Parallel()
	got := limitsFor(netip.MustParsePrefix("10.89.0.0/24"), 4)
	if got.PerSource != 4 || got.Pending != 1024 || got.BlockPending != 1024 || got.MaxSources != 256 || got.BlockSources != 256 {
		t.Fatalf("/24：%+v", got)
	}
	if got = limitsFor(netip.MustParsePrefix("10.89.0.0/30"), 2); got.Pending != 8 || got.MaxSources != 4 {
		t.Fatalf("/30：%+v", got)
	}
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	base := ServerConfig{Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow}
	for name, mutate := range map[string]func(*ServerConfig){
		"網段太寬":       func(c *ServerConfig) { c.Edge = netip.MustParsePrefix("127.0.0.0/16") },
		"IPv6 網段":    func(c *ServerConfig) { c.Edge = netip.MustParsePrefix("fd00::/120") },
		"網段沒對齊":      func(c *ServerConfig) { c.Edge = netip.MustParsePrefix("127.0.0.1/24") },
		"位址不在網段裡":    func(c *ServerConfig) { c.Edge = netip.MustParsePrefix("10.89.0.0/24") },
		"每來源上限 0":    func(c *ServerConfig) { c.PerSource = 0 },
		"每來源上限太大":    func(c *ServerConfig) { c.PerSource = maxPerSource + 1 },
		"沒有位子":       func(c *ServerConfig) { c.Slot = "" },
		"呼叫端身分寫法不對":  func(c *ServerConfig) { c.Caller = "backoffice" },
		"用用戶端憑據開伺服器": func(c *ServerConfig) { c.Bundle = ca.bundleFor(t, backoffice, RoleClient) },
		"沒有憑據":       func(c *ServerConfig) { c.Bundle = nil },
		"握手逾時是負的":    func(c *ServerConfig) { c.HandshakeTimeout = -time.Second },
		"沒有時鐘":       func(c *ServerConfig) { c.Now = nil },
		// 範圍和呼叫端是一張表：營運後台、internal、GM 各對一個範圍，專案要同一個（ADR-0006 決策 3）。
		"營運後台範圍收 GM":       func(c *ServerConfig) { c.Caller = gm },
		"internal 範圍收營運後台": func(c *ServerConfig) { c.Scope = ScopeInternal() },
		"控制範圍收營運後台":        func(c *ServerConfig) { c.Scope = ScopeControl() },
		"呼叫端是別的專案":         func(c *ServerConfig) { c.Caller = "backoffice.arcade.internal" },
	} {
		cfg := base
		mutate(&cfg)
		if _, err := NewServer(cfg); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", name, err)
		}
	}
}

// 驗收 SL10：不收未指定位址。
func TestRejectUnspecified(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	for _, a := range []string{"0.0.0.0:9000", "[::]:9000", "[::ffff:0.0.0.0]:9000"} {
		cfg := ServerConfig{Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort(a), Edge: netip.MustParsePrefix("0.0.0.0/24"), Slot: "a", PerSource: 4, Now: fixedNow}
		if _, err := NewServer(cfg); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", a, err)
		}
	}
}

// 驗收 SL10：從網路介面找 edge 網段裡自己的位址，恰好一個才算。
func TestEdgeAddrFrom(t *testing.T) {
	t.Parallel()
	edge := netip.MustParsePrefix("10.89.0.0/24")
	ipnet := func(s string) net.Addr {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		return n
	}
	got, err := edgeAddrFrom(edge, []net.Addr{ipnet("127.0.0.1/8"), ipnet("10.89.0.7/24"), ipnet("fe80::1/64")})
	if err != nil || got != netip.MustParseAddr("10.89.0.7") {
		t.Fatalf("得 %v %v", got, err)
	}
	for name, addrs := range map[string][]net.Addr{
		"沒有": {ipnet("127.0.0.1/8")},
		"兩個": {ipnet("10.89.0.7/24"), ipnet("10.89.0.8/24")},
		"空的": nil,
	} {
		if _, err := edgeAddrFrom(edge, addrs); !errors.Is(err, ErrConfig) {
			t.Errorf("%s：應該回 ErrConfig，得 %v", name, err)
		}
	}
}

// 驗收 SL9：不在 edge 網段的來源（含 IPv6）一進來就關，不占名額、不握手。
func TestEdgeOnly(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	s, err := NewServer(ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort("10.89.0.2:9000"), Edge: netip.MustParsePrefix("10.89.0.0/24"), Slot: "a", PerSource: 1, Now: fixedNow})
	if err != nil {
		t.Fatal(err)
	}
	l := &listener{s: s, ready: make(chan net.Conn)}
	l.ctx, l.stop = context.WithCancel(context.Background())
	defer l.stop()
	for _, from := range []string{"10.89.1.5:1234", "192.168.0.1:1234", "[fd00::5]:1234", "[::ffff:10.89.1.5]:1234"} {
		c := newFakeConn(from)
		l.admit(c)
		if !c.closed.Load() {
			t.Errorf("%s：應該一進來就關", from)
		}
	}
	if st := s.Stats(); st.NotEdge != 4 || st.Limited != 0 {
		t.Fatalf("計數：%+v", st)
	}
	if st := s.conns.Stats(); st.Conns != 0 {
		t.Fatalf("網段外的來源占了名額：%+v", st)
	}
	// 網段裡的來源（含 IPv4 映射的寫法）占名額、進入握手。PerSource 1，同一個來源的第二條直接關。
	first := newFakeConn("[::ffff:10.89.0.9]:1234")
	l.admit(first)
	second := newFakeConn("10.89.0.9:1235")
	l.admit(second)
	if first.closed.Load() || !second.closed.Load() || s.Stats().Limited != 1 {
		t.Fatalf("同一個來源的第二條要被每來源上限擋下：first %v second %v %+v", first.closed.Load(), second.closed.Load(), s.Stats())
	}
	_ = first.Close()
}

// fakeConn 是只有對端位址的連線：讀會一直等到關閉。
type fakeConn struct {
	net.Conn
	remote net.Addr
	closed atomic.Bool
	done   chan struct{}
	once   sync.Once
}

func newFakeConn(remote string) *fakeConn {
	return &fakeConn{remote: net.TCPAddrFromAddrPort(netip.MustParseAddrPort(remote)), done: make(chan struct{})}
}

func (c *fakeConn) RemoteAddr() net.Addr { return c.remote }
func (c *fakeConn) LocalAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort("10.89.0.2:9000"))
}

func (c *fakeConn) Read([]byte) (int, error) {
	<-c.done
	return 0, net.ErrClosed
}
func (c *fakeConn) Write(b []byte) (int, error)      { return len(b), nil }
func (c *fakeConn) SetDeadline(time.Time) error      { return nil }
func (c *fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (c *fakeConn) SetWriteDeadline(time.Time) error { return nil }
func (c *fakeConn) Close() error {
	c.closed.Store(true)
	c.once.Do(func() { close(c.done) })
	return nil
}

// 驗收 SL9：每來源上限。同一個來源開到上限，多出來的一條在握手前就被關；釋放之後名額回來。
func TestPerSourceLimit(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	h := &counter{}
	s, addr := startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice(), PerSource: 1, HandshakeTimeout: 10 * time.Second}, Read("GET /x", h))
	var d net.Dialer
	idle, err := d.DialContext(t.Context(), "tcp", addr.String()) // 不送 ClientHello：占著一個名額
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return s.conns.Stats().Conns == 1 })
	cfg := clientTLS(pool(ca), ca.tlsCert(t, backoffice, RoleClient))
	if _, err = rawGet(t, addr, cfg, "/x"); err == nil {
		t.Fatal("同一個來源超過上限，應該在握手前就被關")
	}
	if s.Stats().Limited == 0 || h.n.Load() != 0 {
		t.Fatalf("計數 %+v，處理程式 %d 次", s.Stats(), h.n.Load())
	}
	_ = idle.Close()
	waitFor(t, func() bool { return s.conns.Stats().Conns == 0 })
	if code, err := rawGet(t, addr, cfg, "/x"); err != nil || code != http.StatusOK {
		t.Fatalf("釋放之後要照常：%d %v", code, err)
	}
}

// 驗收 SL9：握手逾時生效：不送 ClientHello 的連線在逾時後被關、名額歸還。
func TestHandshakeTimeout(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	s, addr := startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice(), HandshakeTimeout: 200 * time.Millisecond})
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	start := time.Now()
	if _, err = c.Read(make([]byte, 1)); err == nil {
		t.Fatal("應該讀到連線被關")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("過了 %v 才關", d)
	}
	waitFor(t, func() bool { return s.conns.Stats().Conns == 0 })
	if s.Stats().HandshakeFailed == 0 {
		t.Fatalf("計數：%+v", s.Stats())
	}
}

// 驗收 SL10：Shutdown 立刻關監聽（新連線被拒），進行中的請求照常做完。
func TestShutdownClosesListenerFirst(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	gate, entered := make(chan struct{}), make(chan struct{})
	slow := HandlerFunc(func(w http.ResponseWriter, _ *http.Request, _ Scope) {
		close(entered)
		<-gate
		_, _ = io.WriteString(w, "done")
	})
	s, addr := startServer(t, ServerConfig{Bundle: ca.bundleFor(t, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice()}, Read("GET /slow", slow))
	cli := newTestClient(t, ClientConfig{Bundle: ca.bundleFor(t, backoffice, RoleClient), Server: gameID}, addr)
	got := make(chan error, 1)
	go func() {
		res, err := cli.Do(context.Background(), Request{Method: http.MethodGet, Path: "/slow"})
		if err == nil && (res.Status != http.StatusOK || string(res.Body) != "done") {
			err = errors.New("回應不對：" + string(res.Body))
		}
		got <- err
	}()
	<-entered
	shut := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shut <- s.Shutdown(ctx)
	}()
	waitFor(t, func() bool {
		d := net.Dialer{Timeout: 200 * time.Millisecond}
		c, err := d.DialContext(context.Background(), "tcp", addr.String())
		if err == nil {
			_ = c.Close()
		}
		return err != nil
	})
	close(gate)
	if err := <-got; err != nil {
		t.Fatalf("進行中的請求要做完：%v", err)
	}
	if err := <-shut; err != nil {
		t.Fatalf("Shutdown：%v", err)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("等不到條件成立")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
