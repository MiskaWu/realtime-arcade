package svclink

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// 呼叫端內部的錯誤：只包在 ErrNotDelivered、ErrMaybeDelivered 裡面。
var (
	errNoAddress = errors.New("位子別名都解析不到位址")
	errOneShot   = errors.New("一次性的傳輸只撥一次")
	errTooLarge  = errors.New("回應超過上限")
)

const (
	defaultClientTimeout    = 10 * time.Second
	defaultMaxResponseBytes = 8 << 20
)

// ClientConfig 是呼叫一款遊戲的設定（GM、營運後台用）。
type ClientConfig struct {
	Bundle *Bundle  // 呼叫端的用戶端憑據（RoleClient）
	Server Identity // 要找的那一款的固定身分；跟名稱查到哪個位址無關
	Hosts  []string // 位子別名，依序試（例如 <專案>-<遊戲>-a、-b）；名稱只用來找人
	Port   uint16
	// Resolve 把位子別名解析成位址；零值用 net.DefaultResolver 查 IPv4、接上 Port。測試換成固定的位址。
	Resolve          func(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error)
	Timeout          time.Duration    // 一次請求從撥號到讀完回應的上限；零值 = 10 秒。讀取有多個位址時，每個位址的撥號與握手各分到 Timeout／位址數
	MaxResponseBytes int64            // 零值 = 8 MiB
	Now              func() time.Time // 時鐘（驗憑證有效期用）；一定要給
}

// Request 是送給遊戲的請求。Path 是路徑（含查詢字串）；本文整段給，重送時才能原樣再送。
type Request struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// Response 是讀完的回應（本文有上限）。
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Client 呼叫一款遊戲的內部監聽。每個請求都重新撥號、握手（不重用連線），每次都驗一次對方的憑證。可以同時使用。
type Client struct {
	cfg ClientConfig
	tls *tls.Config

	mu   sync.Mutex
	peer time.Time // 最近一次握手時對方葉憑證的到期時刻
}

// NewClient 檢查設定。設定不合規則回 ErrConfig。
func NewClient(cfg ClientConfig) (*Client, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = defaultClientTimeout
	}
	if cfg.MaxResponseBytes == 0 {
		cfg.MaxResponseBytes = defaultMaxResponseBytes
	}
	if cfg.Resolve == nil {
		cfg.Resolve = lookup
	}
	switch {
	case cfg.Bundle == nil || cfg.Bundle.role != RoleClient:
		return nil, fmt.Errorf("%w：呼叫端要用用戶端憑據", ErrConfig)
	case cfg.Now == nil:
		return nil, fmt.Errorf("%w：要注入時鐘（Now）", ErrConfig)
	case len(cfg.Hosts) == 0 || cfg.Port == 0:
		return nil, fmt.Errorf("%w：要有位子別名與埠", ErrConfig)
	case cfg.Timeout < 0 || cfg.MaxResponseBytes < 0:
		return nil, fmt.Errorf("%w：逾時與回應上限不能是負的", ErrConfig)
	}
	if _, err := ParseIdentity(string(cfg.Server)); err != nil {
		return nil, err
	}
	c := &Client{cfg: cfg}
	c.tls = cfg.Bundle.tlsConfig(cfg.Server, cfg.Now)
	return c, nil
}

// Do 送一個讀取請求：依序試每個位子別名解析出的每個位址，直到有一個握手成功；
// 全部沒送到回 ErrNotDelivered（可以稍後再試）；握手成功之後才失敗回 ErrMaybeDelivered，不再換位址。
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	res, _, err := c.do(ctx, req, "")
	return res, err
}

// Target 取得目前回應的那個位子與開機編號；之後的 Write 只打這個位子（ADR-0006 決策 7）。
func (c *Client) Target(ctx context.Context) (Target, error) {
	res, addr, err := c.do(ctx, Request{Method: http.MethodGet, Path: TargetPath}, "")
	if err != nil {
		return Target{}, err
	}
	var t Target
	if res.Status != http.StatusOK || json.Unmarshal(res.Body, &t) != nil || t.Slot == "" || t.Boot == "" {
		return Target{}, fmt.Errorf("%w：查位子得 %d", ErrMaybeDelivered, res.Status)
	}
	t.addr = addr
	return t, nil
}

// Write 送一個寫入請求到 t 的那個位址，帶上預期的位子與開機編號。req 一定要帶 Idempotency-Key。
// 撥號或握手失敗回 ErrNotDelivered；握手之後才失敗回 ErrMaybeDelivered（用同一個 Idempotency-Key 再打同一個 Target）；
// 遊戲回 412 回 ErrTargetChanged。任何情況都不換位址。
func (c *Client) Write(ctx context.Context, t Target, req Request) (*Response, error) {
	if t.addr == "" {
		return nil, fmt.Errorf("%w：Target 要從 Client.Target 取得", ErrConfig)
	}
	if !validKey(req.Header.Get(HeaderIdempotencyKey)) {
		return nil, fmt.Errorf("%w：寫入要帶 1 到 %d 個可見字元的 Idempotency-Key", ErrConfig, maxIdempotencyKey)
	}
	h := req.Header.Clone()
	h.Set(HeaderExpectSlot, t.Slot)
	h.Set(HeaderExpectBoot, t.Boot)
	req.Header = h
	res, _, err := c.do(ctx, req, t.addr)
	if err != nil {
		return nil, err
	}
	if res.Status == http.StatusPreconditionFailed && res.Header.Get(HeaderError) == errorTargetChanged {
		return nil, fmt.Errorf("%w：預期 %s／%s", ErrTargetChanged, t.Slot, t.Boot)
	}
	return res, nil
}

// Expiry 是自己憑據的到期時刻（葉憑證與 CA 較早的那個，Bundle.Expiry），與最近一次握手時對方葉憑證的到期時刻（還沒握手過是零值），給到期提醒用。
func (c *Client) Expiry() (self, peer time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg.Bundle.Expiry(), c.peer
}

// lookup 查名稱的 IPv4 位址、接上埠。
func lookup(ctx context.Context, host string, port uint16) ([]netip.AddrPort, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, fmt.Errorf("解析 %s：%w", host, err)
	}
	out := make([]netip.AddrPort, 0, len(ips))
	for _, ip := range ips {
		out = append(out, netip.AddrPortFrom(ip, port))
	}
	return out, nil
}

// checkRequest：方法與路徑不合規則時什麼都不送。路徑要以 / 開頭、只有可見的 ASCII（不帶換行或空白，不能把請求行拆開）。
func checkRequest(req Request) error {
	if !visibleASCII(req.Method, maxMethod) || len(req.Path) == 0 || req.Path[0] != '/' || !visibleASCII(req.Path, maxPath) {
		return fmt.Errorf("%w：請求的方法或路徑不合規則（%q %q）", ErrConfig, req.Method, req.Path)
	}
	return nil
}

// do 撥號、握手、送請求。only 不是空字串時只試這個位址（寫入）。回傳實際送到的位址。
func (c *Client) do(ctx context.Context, req Request, only string) (*Response, string, error) {
	if err := checkRequest(req); err != nil {
		return nil, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	addrs := []string{only}
	var errs []error
	if only == "" {
		addrs, errs = c.resolve(ctx)
	}
	// 讀取時每個位址分到一樣長的撥號與握手時間：一個卡住不回應的位址不會吃掉整趟的逾時，下一個位址還輪得到。
	per := c.cfg.Timeout
	if len(addrs) > 1 {
		per /= time.Duration(len(addrs))
	}
	for _, addr := range addrs {
		dctx, dcancel := context.WithTimeout(ctx, per)
		conn, err := c.dial(dctx, addr)
		dcancel()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		res, err := c.send(ctx, conn, req)
		if err != nil {
			return nil, "", fmt.Errorf("%w：%s：%w", ErrMaybeDelivered, addr, err)
		}
		return res, addr, nil
	}
	return nil, "", fmt.Errorf("%w：%w", ErrNotDelivered, errors.Join(errs...))
}

func (c *Client) resolve(ctx context.Context) ([]string, []error) {
	var (
		out  []string
		errs []error
	)
	for _, h := range c.cfg.Hosts {
		aps, err := c.cfg.Resolve(ctx, h, c.cfg.Port)
		if err != nil {
			errs = append(errs, fmt.Errorf("解析 %s：%w", h, err))
			continue
		}
		for _, ap := range aps {
			if ip := ap.Addr().Unmap(); ip.Is4() {
				out = append(out, netip.AddrPortFrom(ip, ap.Port()).String())
			}
		}
	}
	if len(out) == 0 && len(errs) == 0 {
		errs = append(errs, errNoAddress)
	}
	return out, errs
}

// dial 撥號並握手。這一步失敗，請求一定沒送出去。
func (c *Client) dial(ctx context.Context, addr string) (*tls.Conn, error) {
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("撥號 %s：%w", addr, err)
	}
	tc := tls.Client(raw, c.tls)
	if err = tc.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("握手 %s：%w", addr, err)
	}
	if pc := tc.ConnectionState().PeerCertificates; len(pc) > 0 {
		c.mu.Lock()
		c.peer = pc[0].NotAfter
		c.mu.Unlock()
	}
	return tc, nil
}

// send 在已經握手的連線上送一個請求、讀完回應。用一次性的傳輸：不重用連線、不跟轉址、不吃代理環境變數。
func (c *Client) send(ctx context.Context, conn *tls.Conn, req Request) (*Response, error) {
	var once sync.Once
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialTLSContext: func(context.Context, string, string) (net.Conn, error) {
			var out net.Conn
			once.Do(func() { out = conn })
			if out == nil {
				return nil, errOneShot
			}
			return out, nil
		},
		ForceAttemptHTTP2: false,
	}
	defer tr.CloseIdleConnections()
	hc := &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, "https://"+string(c.cfg.Server)+":"+strconv.Itoa(int(c.cfg.Port))+req.Path, bytes.NewReader(req.Body))
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("組請求：%w", err)
	}
	for k, v := range req.Header {
		hr.Header[k] = v
	}
	resp, err := hc.Do(hr)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("送請求：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("讀回應：%w", err)
	}
	if int64(len(body)) > c.cfg.MaxResponseBytes {
		return nil, fmt.Errorf("%w（%d 位元組）", errTooLarge, c.cfg.MaxResponseBytes)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}
