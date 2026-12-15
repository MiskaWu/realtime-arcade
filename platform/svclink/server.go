package svclink

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// 伺服器的固定值。
const (
	maxPerSource            = 16
	defaultHandshakeTimeout = 5 * time.Second
	readHeaderTimeout       = 5 * time.Second
	readTimeout             = 10 * time.Second
	writeTimeout            = 30 * time.Second
	idleTimeout             = 60 * time.Second
	maxHeaderBytes          = 8 << 10
	edgeMinBits             = 24
)

// ServerConfig 是一個內部監聽的設定。一個監聽只收一類呼叫端（Caller）、帶一個資料範圍（Scope）。
type ServerConfig struct {
	Bundle *Bundle        // 這個遊戲的伺服器憑據（RoleServer）
	Addr   netip.AddrPort // 綁的位址：edge 網段裡自己的位址（EdgeAddr）；不收未指定位址。埠 0 只給測試
	Edge   netip.Prefix   // 只收這個網段的 IPv4 來源；要是 /24 或更窄
	Caller Identity       // 這個監聽只收的呼叫端身分：範圍決定名稱（營運後台、internal、GM），專案和自己的相同
	Scope  Scope          // 資料範圍；零值是最窄（路由一律 404）
	Slot   string         // 位子（a、b）：寫入前置條件比對用
	// PerSource 是同一個來源同時幾條連線（1 到 16）。未完成握手的上限由模組照「網段位址數 × PerSource」算出，
	// 所以同網段的鄰居再怎麼灌未完成握手，也擠不掉合法呼叫端的握手（ADR-0006 決策 8）。
	PerSource        int
	HandshakeTimeout time.Duration // 零值 = 5 秒
	Logger           *slog.Logger
	Now              func() time.Time // 時鐘（驗憑證有效期用）；一定要給，測試換成假時鐘
}

// Server 是一個內部監聽。NewServer 檢查完設定；Start 才開始收連線（就緒之後才呼叫）；Shutdown 立刻關監聽、等進行中的請求做完。
type Server struct {
	cfg    ServerConfig
	tls    *tls.Config
	conns  *sourcelimit.Conns
	target Target
	http   *http.Server
	listen func(ctx context.Context, network, address string) (net.Listener, error) // 開埠；測試換成回報別的位址的替身
	stats  struct{ notEdge, limited, handshake atomic.Uint64 }

	mu      sync.Mutex
	ln      net.Listener
	started bool
}

// Stats 是累計次數，給指標用：不在 edge 網段被關掉的、超過每來源上限的、握手失敗或身分不對的。
type Stats struct {
	NotEdge, Limited, HandshakeFailed uint64
}

// NewServer 檢查設定並組好監聽，還沒開始收連線。設定不合規則回 ErrConfig。
func NewServer(cfg ServerConfig, routes ...Route) (*Server, error) {
	if cfg.HandshakeTimeout == 0 {
		cfg.HandshakeTimeout = defaultHandshakeTimeout
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	cfg.Addr = netip.AddrPortFrom(cfg.Addr.Addr().Unmap(), cfg.Addr.Port())
	switch {
	case cfg.Bundle == nil || cfg.Bundle.role != RoleServer:
		return nil, fmt.Errorf("%w：伺服器要用伺服器憑據", ErrConfig)
	case cfg.Now == nil:
		return nil, fmt.Errorf("%w：要注入時鐘（Now）", ErrConfig)
	case !cfg.Addr.IsValid() || !cfg.Addr.Addr().Is4() || cfg.Addr.Addr().IsUnspecified():
		return nil, fmt.Errorf("%w：要綁 edge 網段裡自己的 IPv4 位址，不收未指定位址（%s）", ErrConfig, cfg.Addr)
	case !cfg.Edge.IsValid() || !cfg.Edge.Addr().Is4() || cfg.Edge.Bits() < edgeMinBits || cfg.Edge.Masked() != cfg.Edge:
		return nil, fmt.Errorf("%w：edge 網段要是 IPv4 /24 或更窄（%s）", ErrConfig, cfg.Edge)
	case !internal(cfg.Edge.Addr()):
		return nil, fmt.Errorf("%w：edge 網段要是本機或私有網段（%s）", ErrConfig, cfg.Edge)
	case !cfg.Edge.Contains(cfg.Addr.Addr()):
		return nil, fmt.Errorf("%w：%s 不在 edge 網段 %s 裡", ErrConfig, cfg.Addr, cfg.Edge)
	case cfg.PerSource < 1 || cfg.PerSource > maxPerSource:
		return nil, fmt.Errorf("%w：每來源上限要在 1 到 %d", ErrConfig, maxPerSource)
	case cfg.Slot == "" || len(cfg.Slot) > 16:
		return nil, fmt.Errorf("%w：要有位子名稱", ErrConfig)
	case cfg.HandshakeTimeout < 0:
		return nil, fmt.Errorf("%w：握手逾時不能是負的", ErrConfig)
	}
	if _, err := ParseIdentity(string(cfg.Caller)); err != nil {
		return nil, err
	}
	if cfg.Scope != (Scope{}) {
		name, proj := cfg.Caller.parts()
		_, selfProj := cfg.Bundle.self.parts()
		if name != cfg.Scope.caller() || proj != selfProj {
			return nil, fmt.Errorf("%w：%s 範圍只收 %s.%s.internal，設定的是 %s", ErrConfig, cfg.Scope, cfg.Scope.caller(), selfProj, cfg.Caller)
		}
	}
	conns, err := sourcelimit.NewConns(limitsFor(cfg.Edge, cfg.PerSource))
	if err != nil {
		return nil, fmt.Errorf("%w：%w", ErrConfig, err)
	}
	s := &Server{cfg: cfg, conns: conns, target: Target{Slot: cfg.Slot, Boot: newBoot()}}
	s.listen = (&net.ListenConfig{}).Listen
	s.tls = cfg.Bundle.tlsConfig(cfg.Caller, cfg.Now)
	mux, err := newMux(cfg.Scope, s.target, routes)
	if err != nil {
		return nil, err
	}
	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(cfg.Logger.Handler(), slog.LevelDebug),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if lc, ok := c.(*limitedConn); ok {
				return withPeer(ctx, lc.peer)
			}
			return ctx
		},
	}
	return s, nil
}

// limitsFor：網段裡每個位址都可能是合法的呼叫端，未完成握手的上限（區塊與全站）都給到「位址數 × 每來源上限」，
// 擠掉在結構上不會發生；真正的防線是每來源上限與握手逾時（ADR-0006 決策 8）。網段最寬 /24，所以全部落在同一個區塊。
func limitsFor(edge netip.Prefix, perSource int) sourcelimit.ConnConfig {
	n := 1 << (32 - edge.Bits())
	return sourcelimit.ConnConfig{PerSource: perSource, Pending: n * perSource, BlockPending: n * perSource, MaxSources: n, BlockSources: n}
}

// newBoot 是開機編號：128 位元的隨機值。不用從 0 起算的計數器，重開後不會撞回同一個值（ADR-0006 決策 7）。
func newBoot() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read 不會回傳錯誤（Go 1.24 起失敗即當機）
	return hex.EncodeToString(b)
}

// Target 是這個監聽的位子與開機編號。
func (s *Server) Target() Target { return Target{Slot: s.target.Slot, Boot: s.target.Boot} }

// Stats 是累計次數。
func (s *Server) Stats() Stats {
	return Stats{NotEdge: s.stats.notEdge.Load(), Limited: s.stats.limited.Load(), HandshakeFailed: s.stats.handshake.Load()}
}

// Start 開始收連線，回傳實際綁到的位址。只能呼叫一次。
func (s *Server) Start() (net.Addr, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil, fmt.Errorf("%w：Start 只能呼叫一次", ErrConfig)
	}
	raw, err := s.listen(context.Background(), "tcp4", s.cfg.Addr.String())
	if err != nil {
		return nil, fmt.Errorf("監聽 %s：%w", s.cfg.Addr, err)
	}
	if err := s.checkBound(raw.Addr()); err != nil {
		_ = raw.Close()
		return nil, err
	}
	s.started = true
	s.ln = newListener(s, raw)
	go func() {
		if err := s.http.Serve(s.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.cfg.Logger.ErrorContext(context.Background(), "內部監聽停止", "addr", raw.Addr().String(), "err", err)
		}
	}()
	return raw.Addr(), nil
}

// Shutdown 立刻關監聽（不再收新連線、進行中的握手放棄），等進行中的請求做完或 ctx 到期。
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx) //nolint:wrapcheck // 原樣交還 net/http 的錯誤（例如 ctx 到期）
}

// checkBound 驗開埠之後實際綁到的位址：要是 edge 網段裡的 IPv4（網段在 NewServer 已驗過是本機或私有網段）。
// 設定只收 IP 字面值，這裡是雙保險，和各遊戲管理埠「開埠之後再驗」同一個做法（L-103）。
func (s *Server) checkBound(a net.Addr) error {
	tcp, ok := a.(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("%w：實際綁到的不是 TCP 位址（%s）", ErrConfig, a)
	}
	ip, ok := netip.AddrFromSlice(tcp.IP)
	if ip = ip.Unmap(); !ok || !ip.Is4() || !s.cfg.Edge.Contains(ip) {
		return fmt.Errorf("%w：實際綁到 %s，不在 edge 網段 %s 裡", ErrConfig, a, s.cfg.Edge)
	}
	return nil
}
