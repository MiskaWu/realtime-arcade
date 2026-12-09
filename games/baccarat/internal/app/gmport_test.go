package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
)

// stubListener 只給 ListenGM 回傳用，不接連線。
type stubListener struct{ addr string }

func (l stubListener) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (stubListener) Close() error                { return nil }
func (l stubListener) Addr() net.Addr            { return stubAddr(l.addr) }

type stubAddr string

func (stubAddr) Network() string  { return "tcp" }
func (a stubAddr) String() string { return string(a) }

func addrs(s ...string) []netip.Addr {
	out := make([]netip.Addr, len(s))
	for i, v := range s {
		out[i] = netip.MustParseAddr(v)
	}
	return out
}

// GM 埠只綁 MR_GM_ADDR 解析結果裡落在 MR_GM_PEER_NET、又是本機網卡的那一個位址（protocol.md §8）。
// 容器同時在 edge 與 GM 的私有網路上，查名稱會把兩條網路的結果合在一起，edge 上的容器可以註冊同名別名。
// 找不到、找到不只一個、解析或取本機位址失敗、綁不上：都不開 GM 埠、寫警告、不回錯誤，伺服器照常跑。
func TestGMBindsOnlyLocalPeerAddr(t *testing.T) {
	t.Parallel()
	const tok = "app-test-gm-token-0123456789abcdef"
	peer := netip.MustParsePrefix("10.89.7.0/24")
	// 本機三張網卡：迴路、edge（10.88/16）、GM 私有網路（10.89.7/24）。
	local := addrs("127.0.0.1", "10.88.0.12", "10.89.7.5", "::1")
	errBoom := errors.New("boom")
	tests := []struct {
		name      string
		cfg       config.Config
		resolved  []netip.Addr
		lookupErr error
		local     []netip.Addr
		localErr  error
		listenErr error
		bind      string // 要綁的位址；空字串表示不開 GM 埠
		warn      string // 警告日誌要含的字；空字串表示不寫警告
	}{
		{name: "兩個位址只有一個在網段內且是本機：綁那一個", resolved: addrs("10.88.0.40", "10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "順序反過來也綁同一個", resolved: addrs("10.89.7.5", "10.88.0.40"), bind: "10.89.7.5:9091"},
		{name: "edge 上本機的位址不綁", resolved: addrs("10.88.0.12", "10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "IPv4 對映的 IPv6 照常比對", resolved: addrs("::ffff:10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "重複的解析結果算一個", resolved: addrs("10.89.7.5", "10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "都不在網段內：不開", resolved: addrs("10.88.0.12", "10.88.0.40"), warn: "沒有"},
		{name: "在網段內卻不是本機：不開", resolved: addrs("10.89.7.9", "10.88.0.12"), warn: "沒有"},
		{name: "符合的超過一個：不猜", resolved: addrs("10.89.7.5", "10.89.7.6"), local: addrs("10.89.7.5", "10.89.7.6"), warn: "不只一個"},
		{name: "解析失敗：不開", lookupErr: errBoom, warn: "解析"},
		{name: "取本機位址失敗：不開", resolved: addrs("10.89.7.5"), localErr: errBoom, warn: "本機"},
		{name: "綁不上：不開、不結束", resolved: addrs("10.89.7.5"), listenErr: errBoom, bind: "10.89.7.5:9091", warn: "綁不上"},
		{name: "沒給網段：不開、不解析", cfg: config.Config{GMAddr: "gm-baccarat-a:9091", GMToken: []byte(tok)}, warn: "MR_GM_PEER_NET"},
		{name: "三個都沒給：不開、不寫警告", cfg: config.Config{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := tt.cfg
			if cfg.GMAddr == "" && cfg.GMToken == nil && tt.name != "三個都沒給：不開、不寫警告" {
				cfg = config.Config{GMAddr: "gm-baccarat-a:9091", GMToken: []byte(tok), GMPeerNet: peer}
			}
			lc := local
			if tt.local != nil {
				lc = tt.local
			}
			var looked, listened []string
			n := GMNet{
				Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
					looked = append(looked, host)
					return tt.resolved, tt.lookupErr
				},
				LocalAddrs: func() ([]netip.Addr, error) { return lc, tt.localErr },
				Listen: func(_ context.Context, addr string) (net.Listener, error) {
					listened = append(listened, addr)
					if tt.listenErr != nil {
						return nil, tt.listenErr
					}
					return stubListener{addr}, nil
				},
			}
			var logs bytes.Buffer
			got := ListenGM(t.Context(), cfg, slog.New(slog.NewJSONHandler(&logs, nil)), n)

			if wantOpen := tt.bind != "" && tt.listenErr == nil; (got != nil) != wantOpen {
				t.Fatalf("開了 GM 埠 = %v，要 %v；日誌：%s", got != nil, wantOpen, logs.String())
			}
			if tt.bind == "" && len(listened) > 0 {
				t.Errorf("不該綁任何位址，卻綁了 %v", listened)
			}
			if tt.bind != "" && !slices.Equal(listened, []string{tt.bind}) {
				t.Errorf("綁了 %v，要只綁 %s", listened, tt.bind)
			}
			if got != nil && got.Addr().String() != tt.bind {
				t.Errorf("回傳的 listener 在 %s，要 %s", got.Addr(), tt.bind)
			}
			if !cfg.GMEnabled() && len(looked) > 0 {
				t.Errorf("設定不全時不該解析名稱，卻查了 %v", looked)
			}
			if cfg.GMEnabled() && !slices.Equal(looked, []string{"gm-baccarat-a"}) {
				t.Errorf("查了 %v，要查 MR_GM_ADDR 的主機名稱 gm-baccarat-a", looked)
			}
			warned := strings.Contains(logs.String(), `"level":"WARN"`)
			if tt.warn == "" && warned {
				t.Errorf("不該寫警告，日誌：%s", logs.String())
			}
			if tt.warn != "" && (!warned || !strings.Contains(logs.String(), tt.warn)) {
				t.Errorf("要寫含 %q 的警告，日誌：%s", tt.warn, logs.String())
			}
			if strings.Contains(logs.String(), tok) {
				t.Errorf("日誌不得含權杖：%s", logs.String())
			}
		})
	}
}

// 正式用的網路操作：取得的本機位址含迴路；IP 直接寫在 MR_GM_ADDR 時解析結果就是它自己，不查 DNS。
func TestSystemGMNet(t *testing.T) {
	t.Parallel()
	n := SystemGMNet()
	local, err := n.LocalAddrs()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(local, netip.MustParseAddr("127.0.0.1")) {
		t.Errorf("本機位址 %v 應含 127.0.0.1", local)
	}
	got, err := n.Lookup(t.Context(), "10.89.7.5")
	if err != nil || len(got) != 1 || got[0].Unmap() != netip.MustParseAddr("10.89.7.5") {
		t.Errorf("Lookup(10.89.7.5) = %v, %v，要它自己", got, err)
	}
	// 整條正式路徑：localhost 解析出 127.0.0.1（通常還有 ::1），網段只含 127.0.0.0/8，綁到的是 127.0.0.1。
	var logs bytes.Buffer
	ln := ListenGM(t.Context(), config.Config{
		GMAddr: "localhost:0", GMToken: []byte("app-test-gm-token-0123456789abcdef"), GMPeerNet: netip.MustParsePrefix("127.0.0.0/8"),
	}, slog.New(slog.NewJSONHandler(&logs, nil)), n)
	if ln == nil {
		t.Fatalf("localhost:0 應該綁得上 127.0.0.1；日誌：%s", logs.String())
	}
	defer func() { _ = ln.Close() }()
	if ap, err := netip.ParseAddrPort(ln.Addr().String()); err != nil || ap.Addr() != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("綁在 %s，要 127.0.0.1", ln.Addr())
	}
}
