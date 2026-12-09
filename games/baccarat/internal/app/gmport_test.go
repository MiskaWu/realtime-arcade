package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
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

// GM 埠的位址只從本機網卡取、不查名稱：綁網卡上落在 MR_GM_PEER_NET 的那一個，埠是 MR_GM_PORT（protocol.md §8）。
// 容器同時在 edge 與 GM 的私有網路上，查名稱會把兩條網路的結果合在一起，edge 上的容器可以註冊同名別名；本機網卡別人改不了。
// 網段內找不到、不只一個、取不到網卡位址、綁不上：都不開 GM 埠、寫警告、不回錯誤，伺服器照常跑。
// 網卡清單由測試注入，不依賴這台機器真的網卡。
func TestGMBindsOnlyLocalPeerAddr(t *testing.T) {
	t.Parallel()
	const tok = "app-test-gm-token-0123456789abcdef"
	on := config.Config{GMPort: 9091, GMToken: []byte(tok), GMPeerNet: netip.MustParsePrefix("10.89.7.0/24")}
	errBoom := errors.New("boom")
	tests := []struct {
		name      string
		cfg       config.Config
		local     []netip.Addr
		localErr  error
		listenErr error
		bind      string // 要綁的位址；空字串表示不綁
		warn      string // 警告日誌要含的字；空字串表示不寫警告
	}{
		{name: "網卡兩個位址只有一個在網段內：綁那一個", cfg: on, local: addrs("10.88.0.12", "10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "順序反過來也綁同一個", cfg: on, local: addrs("10.89.7.5", "10.88.0.12"), bind: "10.89.7.5:9091"},
		{name: "迴路與 IPv6 不在網段內的照略過", cfg: on, local: addrs("127.0.0.1", "::1", "10.88.0.12", "10.89.7.5", "fe80::1"), bind: "10.89.7.5:9091"},
		{name: "IPv4 對映的 IPv6 照常比對", cfg: on, local: addrs("::ffff:10.89.7.5"), bind: "10.89.7.5:9091"},
		{name: "重複的網卡位址算一個", cfg: on, local: addrs("10.89.7.5", "10.89.7.5"), bind: "10.89.7.5:9091"},
		{
			name: "IPv6 網段", cfg: config.Config{GMPort: 9091, GMToken: []byte(tok), GMPeerNet: netip.MustParsePrefix("fd00:89:7::/64")},
			local: addrs("10.89.7.5", "fd00:89:7::5"), bind: "[fd00:89:7::5]:9091",
		},
		{name: "都不在網段內：不開", cfg: on, local: addrs("127.0.0.1", "10.88.0.12"), warn: "沒有"},
		{name: "網段內不只一個：不猜", cfg: on, local: addrs("10.89.7.5", "10.89.7.6"), warn: "不只一個"},
		{name: "取不到網卡位址：不開", cfg: on, localErr: errBoom, warn: "網卡"},
		{name: "綁不上：不開、不結束", cfg: on, local: addrs("10.89.7.5"), listenErr: errBoom, bind: "10.89.7.5:9091", warn: "綁不上"},
		{name: "沒給網段：不開、不列網卡", cfg: config.Config{GMPort: 9091, GMToken: []byte(tok)}, warn: "MR_GM_PEER_NET"},
		{name: "沒給權杖：不開", cfg: config.Config{GMPort: 9091, GMPeerNet: on.GMPeerNet}, warn: "MR_GM_TOKEN"},
		{name: "三個都沒給：不開、不寫警告", cfg: config.Config{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			listed := 0
			var listened []string
			n := GMNet{
				LocalAddrs: func() ([]netip.Addr, error) { listed++; return tt.local, tt.localErr },
				Listen: func(_ context.Context, addr string) (net.Listener, error) {
					listened = append(listened, addr)
					if tt.listenErr != nil {
						return nil, tt.listenErr
					}
					return stubListener{addr}, nil
				},
			}
			var logs bytes.Buffer
			got := ListenGM(t.Context(), tt.cfg, slog.New(slog.NewJSONHandler(&logs, nil)), n)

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
			if !tt.cfg.GMEnabled() && listed > 0 {
				t.Errorf("設定不全時不該列網卡，卻列了 %d 次", listed)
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

// 正式用的網路操作：真的網卡位址含 127.0.0.1；整條正式路徑在網段 127.0.0.0/8 綁到 127.0.0.1。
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
	// 先借一個空的埠再放掉，給 ListenGM 用（MR_GM_PORT 不收 0）。
	var lc net.ListenConfig
	probe, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(strings.TrimPrefix(probe.Addr().String(), "127.0.0.1:"))
	if cerr := probe.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	var logs bytes.Buffer
	ln := ListenGM(t.Context(), config.Config{
		GMPort: port, GMToken: []byte("app-test-gm-token-0123456789abcdef"), GMPeerNet: netip.MustParsePrefix("127.0.0.0/8"),
	}, slog.New(slog.NewJSONHandler(&logs, nil)), n)
	if ln == nil {
		t.Fatalf("網段 127.0.0.0/8 應該綁得上 127.0.0.1；日誌：%s", logs.String())
	}
	defer func() { _ = ln.Close() }()
	if want := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)).String(); ln.Addr().String() != want {
		t.Errorf("綁在 %s，要 %s", ln.Addr(), want)
	}
}
