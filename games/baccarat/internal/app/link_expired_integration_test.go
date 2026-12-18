//go:build integration

package app

import (
	"context"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// 測試 CA 發的憑據從 svclinktest.Now() 起：葉憑證 30 天、CA 90 天。
const (
	leafExpired = 31 * 24 * time.Hour // 只有葉憑證過期
	allExpired  = 91 * 24 * time.Hour // 葉憑證與 CA 都過期
	notYetValid = -2 * time.Hour      // 還沒生效
)

// shiftedClock 從測試 CA 的固定時刻加 by 的地方開始走：牌桌照常前進，憑據看到的是那個時候。
type shiftedClock struct {
	clock.Real
	offset time.Duration
}

func clockAt(by time.Duration) shiftedClock {
	return shiftedClock{offset: svclinktest.Now().Add(by).Sub(clock.Real{}.Now())}
}

func (c shiftedClock) Now() time.Time { return c.Real.Now().Add(c.offset) }

// errorLog 收下 Error 以上的日誌，一筆一行（訊息加屬性）。
type errorLog struct {
	mu    sync.Mutex
	lines []string
}

func (*errorLog) Enabled(context.Context, slog.Level) bool { return true }
func (l *errorLog) WithAttrs([]slog.Attr) slog.Handler     { return l }
func (l *errorLog) WithGroup(string) slog.Handler          { return l }

func (l *errorLog) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelError {
		return nil
	}
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		b.WriteString(" " + a.String())
		return true
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, b.String())
	return nil
}

func (l *errorLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// takenPort 是一個被占住的埠：誰真的去開它，就會失敗。
func takenPort(t *testing.T) uint16 {
	t.Helper()
	return uint16(listenLocal(t).Addr().(*net.TCPAddr).Port)
}

// freePort 是一個沒有人用的埠：開得起來。
func freePort(t *testing.T) uint16 {
	t.Helper()
	ln := listenLocal(t)
	_ = ln.Close()
	return uint16(ln.Addr().(*net.TCPAddr).Port)
}

// bothLinksConfig 是統計與 GM 的監聽都開的設定，憑據是 bundle，埠向 port 要。
func bothLinksConfig(t *testing.T, bundle []byte, port func(*testing.T) uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := rigConfig()
	cfg.StatsPort, cfg.OpsKeys = port(t), [][]byte{[]byte(opsKey)}
	cfg.GMPort, cfg.GMCapPerAdjust, cfg.GMCapPerWindow = port(t), gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow
	cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = netip.MustParsePrefix("127.0.0.0/24"), linkProject, "a", path
	return cfg
}

func statsOnly(c *config.Config) { c.GMPort = 0 }
func gmOnly(c *config.Config)    { c.StatsPort, c.OpsKeys = 0, nil }
func bothLinks(*config.Config)   {}

// sitDown 用訪客身分登入 addr 上的公開埠、進桌，等到牌桌快照。
func sitDown(t *testing.T, addr net.Addr) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	c := &botclient.Client{Base: "http://" + addr.String()}
	base, err := c.BaseURL()
	if err != nil {
		t.Fatal(err)
	}
	l, err := c.Login(ctx, base, "阿明")
	if err != nil {
		t.Fatalf("玩家登入：%v", err)
	}
	ws, err := c.Dial(ctx, base, l.GetWsUrl())
	if err != nil {
		t.Fatalf("玩家連線：%v", err)
	}
	defer func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	hello, err := proto.Marshal(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: l.GetAccessToken()}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.Write(ctx, websocket.MessageBinary, hello); err != nil {
		t.Fatal(err)
	}
	for {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("玩家等不到牌桌快照：%v", err)
		}
		var m pb.ServerMessage
		if err := proto.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.GetTableSnapshot() != nil {
			return
		}
	}
}

// 驗收 LE1：憑據過期時照常收玩家（就緒、登入、進桌），統計與 GM 的監聽都不開，只記一筆 Error、寫明幾時到期。
// 兩個監聽的埠都先占住：真的去開就會失敗，測試不靠「連不上」推論。
func TestExpiredBundleStillServesPlayers(t *testing.T) {
	ca := svclinktest.NewCA(t)
	tests := map[string]struct {
		links func(*config.Config)
		at    time.Duration
	}{
		"統計與 GM 都設定了，葉憑證過期": {bothLinks, leafExpired},
		"統計與 GM 都設定了，整組過期":  {bothLinks, allExpired},
		"只有統計":  {statsOnly, leafExpired},
		"只有 GM": {gmOnly, leafExpired},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := bothLinksConfig(t, ca.PEM(t, linkSelf, svclink.RoleServer), takenPort)
			tt.links(&cfg)
			errs, started := &errorLog{}, make(chan struct{})
			a, err := New(t.Context(), cfg, slog.New(onMessage{errs, "伺服器啟動", started}), clockAt(tt.at), "l3", WithEdgeLookup(loopbackEdge))
			if err != nil {
				t.Fatal(err)
			}
			l := Listeners{Public: listenLocal(t), Admin: listenLocal(t)}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			done := make(chan error, 1)
			go func() { done <- a.Serve(ctx, l) }()
			select {
			case <-started:
			case serveErr := <-done:
				t.Fatalf("憑據過期，遊戲應該照常啟動，得 %v", serveErr)
			}
			if a.statsLink != nil || a.gmLink != nil {
				t.Error("憑據過期，統計與 GM 的監聽都不該開")
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+l.Public.Addr().String()+"/readyz", nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Errorf("/readyz 得 %d，要 200", res.StatusCode)
			}
			sitDown(t, l.Public.Addr())
			stop()
			if err := <-done; err != nil {
				t.Errorf("關機：%v", err)
			}
			if got := errs.all(); len(got) != 1 || !strings.Contains(got[0], "過期") || !strings.Contains(got[0], "2027-01-09T00:00:00Z") {
				t.Errorf("要恰好一筆 Error，寫明過期與到期時刻，得 %q", got)
			}
		})
	}
}

// mustNotServe 確認 Serve 回錯誤、牌桌沒有開始。有期限：錯把它放過去時 Serve 會一直服務，到期就正常關機、回 nil，
// 測試紅在這裡，不會卡到整個套件的上限。回錯誤的那條路不看期限，機器慢也不會誤判。
func mustNotServe(t *testing.T, a *App, l Listeners) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := a.Serve(ctx, l); err == nil {
		t.Fatal("應該不開始服務")
	}
	if a.stopTables != nil {
		t.Fatal("牌桌不該開始")
	}
}

// bundleParts 把 svclinktest 發的憑據拆成私鑰、葉憑證、CA。
func bundleParts(t *testing.T, b []byte) (key, leaf, ca []byte) {
	t.Helper()
	parts := make([][]byte, 0, 3)
	for {
		blk, rest := pem.Decode(b)
		if blk == nil {
			break
		}
		parts, b = append(parts, pem.EncodeToMemory(blk)), rest
	}
	if len(parts) != 3 {
		t.Fatalf("憑據要有三塊，得 %d", len(parts))
	}
	return parts[0], parts[1], parts[2]
}

func joinPEM(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// 驗收 LE2：只放寬「過期」這一種。過期之外還有別的錯、或是還沒生效，照舊不開始服務，牌桌也不開：
// 這些在部署當下就要被發現，不能因為剛好也過期就放過去。只開統計、只開 GM 都一樣。
func TestOnlyExpiryIsTolerated(t *testing.T) {
	ca, stranger := svclinktest.NewCA(t), svclinktest.NewCA(t)
	good := ca.PEM(t, linkSelf, svclink.RoleServer)
	key, leaf, root := bundleParts(t, good)
	otherKey, _, _ := bundleParts(t, ca.PEM(t, linkSelf, svclink.RoleServer))
	_, _, otherRoot := bundleParts(t, stranger.PEM(t, linkSelf, svclink.RoleServer))
	noEdge := func(netip.Prefix) (netip.Addr, error) { return netip.Addr{}, svclink.ErrConfig }
	tests := map[string]struct {
		bundle []byte
		at     time.Duration
		edge   EdgeLookup
	}{
		"還沒生效":              {good, notYetValid, loopbackEdge},
		"過期，又是別款的":          {ca.PEM(t, "slots."+linkProject+".internal", svclink.RoleServer), leafExpired, loopbackEdge},
		"過期，又是用戶端的憑據":       {ca.PEM(t, linkSelf, svclink.RoleClient), leafExpired, loopbackEdge},
		"過期，私鑰又對不上":         {joinPEM(otherKey, leaf, root), leafExpired, loopbackEdge},
		"過期，又不是包裡的 CA 簽的":   {joinPEM(key, leaf, otherRoot), leafExpired, loopbackEdge},
		"整組過期，私鑰又對不上":       {joinPEM(otherKey, leaf, root), allExpired, loopbackEdge},
		"過期，又少了 CA":         {joinPEM(key, leaf), leafExpired, loopbackEdge},
		"過期，檔案又有雜訊":         {joinPEM(good, []byte("garbage")), leafExpired, loopbackEdge},
		"過期，又找不到 edge 位址":   {good, leafExpired, noEdge},
		"整組過期，又找不到 edge 位址": {good, allExpired, noEdge},
	}
	for name, tt := range tests {
		for which, links := range map[string]func(*config.Config){"統計": statsOnly, "GM": gmOnly} {
			t.Run(name+"／"+which, func(t *testing.T) {
				cfg := bothLinksConfig(t, tt.bundle, freePort)
				links(&cfg)
				a, err := New(t.Context(), cfg, slog.New(slog.DiscardHandler), clockAt(tt.at), "l3", WithEdgeLookup(tt.edge))
				if err != nil {
					t.Fatal(err)
				}
				mustNotServe(t, a, Listeners{Public: listenLocal(t), Admin: listenLocal(t)})
			})
		}
	}
}
