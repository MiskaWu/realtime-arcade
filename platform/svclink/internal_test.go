package svclink

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

// 驗收 SL16：edge 網段要是本機或私有網段。各遊戲改走 svclink 時拆掉了自己「統計埠只綁本機或私有網段」的檢查，
// 這道保險改由模組統一做（L-103）。每一列的位址都在網段裡、其他設定都合規，被拒只會是因為網段本身。
func TestEdgeMustBeInternal(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	cfg := func(edge, addr string) ServerConfig {
		return ServerConfig{
			Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort(addr),
			Edge: netip.MustParsePrefix(edge), Slot: "a", PerSource: 4, Now: fixedNow,
		}
	}
	for _, c := range []struct{ edge, addr string }{
		{"10.89.0.0/24", "10.89.0.2:9000"},
		{"172.30.0.0/24", "172.30.0.2:9000"},
		{"172.31.255.0/28", "172.31.255.2:9000"},
		{"172.16.0.0/24", "172.16.0.2:9000"}, // 172.16/12 的下緣，在範圍裡面
		{"192.168.5.0/24", "192.168.5.2:9000"},
		{"127.0.0.0/24", "127.0.0.1:0"},
	} {
		if _, err := NewServer(cfg(c.edge, c.addr)); err != nil {
			t.Errorf("%s：本機或私有網段應該收，得 %v", c.edge, err)
		}
	}
	for name, c := range map[string]struct{ edge, addr string }{
		"公網":              {"8.8.8.0/24", "8.8.8.2:9000"},
		"文件保留位址":          {"203.0.113.0/24", "203.0.113.2:9000"},
		"鏈路本地":            {"169.254.7.0/24", "169.254.7.2:9000"},
		"共用位址空間（CGNAT）":   {"100.64.0.0/24", "100.64.0.2:9000"},
		"172.16/12 外面一格":  {"172.32.0.0/24", "172.32.0.2:9000"},
		"群播":              {"224.0.0.0/24", "224.0.0.2:9000"},
		"0.0.0.0/8 裡的網段":  {"0.0.0.0/24", "0.0.0.1:9000"},
		"IPv4 對映的寫法":      {"::ffff:10.89.0.0/120", "10.89.0.2:9000"}, // 對映的私有網段也不收：網段要寫成 IPv4
		"172.16/12 外面下一格": {"172.15.255.0/24", "172.15.255.2:9000"},
	} {
		if _, err := NewServer(cfg(c.edge, c.addr)); !errors.Is(err, ErrConfig) {
			t.Errorf("%s（%s）：應該回 ErrConfig，得 %v", name, c.edge, err)
		}
	}
}

// boundListener 是真的監聽，但回報的位址換成 addr：模擬作業系統實際綁到的位址和設定的不同。
type boundListener struct {
	net.Listener
	addr   net.Addr
	closed atomic.Bool
}

func (l *boundListener) Addr() net.Addr { return l.addr }

func (l *boundListener) Close() error {
	l.closed.Store(true)
	return l.Listener.Close()
}

// 驗收 SL16：開埠之後再驗實際綁到的位址：要在 edge 網段裡、是本機或私有網段的 IPv4，否則關掉監聽、Start 回 ErrConfig，
// 不開始收連線。設定只收 IP 字面值，這是雙保險（和各遊戲原本的管理埠檢查同一個做法）。
func TestStartChecksBoundAddress(t *testing.T) {
	t.Parallel()
	ca := newCA(t)
	b := ca.bundleFor(t, gameID, RoleServer)
	for _, addr := range []net.Addr{
		&net.TCPAddr{IP: net.IPv4zero, Port: 9000},
		&net.TCPAddr{IP: net.IPv6unspecified, Port: 9000},
		&net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 9000},
		&net.TCPAddr{IP: net.ParseIP("10.89.0.2"), Port: 9000}, // 私有，但不在 edge 網段（127.0.0.0/24）
		&net.TCPAddr{IP: net.ParseIP("127.0.1.1"), Port: 9000}, // 本機，但不在 edge 網段
		&net.UnixAddr{Name: "svc.sock", Net: "unix"},
	} {
		t.Run(addr.String(), func(t *testing.T) {
			t.Parallel()
			h := &counter{}
			s, err := NewServer(ServerConfig{
				Bundle: b, Caller: backoffice, Scope: ScopeBackoffice(), Addr: netip.MustParseAddrPort("127.0.0.1:0"),
				Edge: loopEdge, Slot: "a", PerSource: 4, Now: fixedNow,
			}, Read("GET /x", h))
			if err != nil {
				t.Fatal(err)
			}
			var got *boundListener
			var actual net.Addr // 真的監聽位址（替身回報的是 addr）
			s.listen = func(ctx context.Context, network, address string) (net.Listener, error) {
				var lc net.ListenConfig
				ln, err := lc.Listen(ctx, network, address)
				if err != nil {
					return nil, err
				}
				actual = ln.Addr()
				got = &boundListener{Listener: ln, addr: addr}
				return got, nil
			}
			if _, err := s.Start(); !errors.Is(err, ErrConfig) {
				t.Fatalf("實際綁到 %s：Start 應該回 ErrConfig，得 %v", addr, err)
			}
			if got == nil || !got.closed.Load() {
				t.Fatal("監聽沒有被關掉")
			}
			// 撥一次真的位址：監聽已經關掉，連線被拒，處理程式沒被呼叫
			d := net.Dialer{Timeout: time.Second}
			if c, err := d.DialContext(t.Context(), "tcp4", actual.String()); err == nil {
				_ = c.Close()
				t.Errorf("檢查失敗之後 %s 還連得上", actual)
			}
			if n := h.n.Load(); n != 0 {
				t.Errorf("處理程式被呼叫了 %d 次", n)
			}
		})
	}
}
