//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/pem"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// clockAt 的 Now 是測試 CA 的固定時刻再加 after；計時器照真的走。
type clockAt struct {
	clock.Real
	after time.Duration
}

func (c clockAt) Now() time.Time { return svclinktest.Now().Add(c.after) }

// 測試 CA 發的葉憑證 30 天、CA 90 天；部署腳本發的兩張都是 90 天、同一天到期。
const (
	leafExpired = 31 * 24 * time.Hour
	bothExpired = 91 * 24 * time.Hour
)

// bothLinks 是統計與 GM 監聽都開的設定（預備站），共用同一份憑據。
func bothLinks(t *testing.T, ca *svclinktest.CA, stats, gm uint16) config.Config {
	t.Helper()
	cfg := linkConfig(t, ca, stats)
	cfg.Stage, cfg.GMPort, cfg.GMCapPerAdjust, cfg.GMCapPerWindow = engine.StageNext, gm, gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow
	return cfg
}

// errorLog 收下 Error 等級的日誌（訊息與屬性接成一行），其他丟掉。
type errorLog struct {
	slog.Handler
	mu    *sync.Mutex
	lines *[]string
}

func newErrorLog() errorLog { return errorLog{slog.DiscardHandler, &sync.Mutex{}, &[]string{}} }

func (l errorLog) Enabled(context.Context, slog.Level) bool { return true }

func (l errorLog) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelError {
		return nil
	}
	line := r.Message
	r.Attrs(func(a slog.Attr) bool { line += " " + a.String(); return true })
	l.mu.Lock()
	defer l.mu.Unlock()
	*l.lines = append(*l.lines, line)
	return nil
}

func (l errorLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), *l.lines...)
}

// 驗收 c-slots-link-expired LE1–LE3：憑據過期後重啟，伺服器照常啟動，玩家登入、進場、轉得了一局；
// 統計與 GM 的監聽都不開，恰好記一筆 Error。那兩個埠由測試占著：伺服器只要去綁，Serve 就會失敗。
func TestExpiredLinkStillServesPlayers(t *testing.T) {
	for name, tt := range map[string]struct {
		after time.Duration
		until string
	}{
		"葉憑證過期":       {leafExpired, "2027-01-09"},
		"葉憑證與 CA 都過期": {bothExpired, "2027-01-09"},
	} {
		t.Run(name, func(t *testing.T) {
			var lc net.ListenConfig
			listen := func() (net.Listener, uint16) {
				ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = ln.Close() })
				return ln, uint16(ln.Addr().(*net.TCPAddr).Port)
			}
			_, stats := listen()
			_, gm := listen()
			public, _ := listen()
			logs, started := newErrorLog(), make(chan struct{})
			a, err := New(bothLinks(t, svclinktest.NewCA(t), stats, gm), slog.New(onMessage{logs, "伺服器啟動", started}), clockAt{after: tt.after}, WithEdgeLookup(loopbackEdge))
			if err != nil {
				t.Fatalf("憑據過期時伺服器要照常啟動：%v", err)
			}
			if a.StatsLinkOpen() || a.gmLink != nil || a.gm != nil {
				t.Error("憑據過期時統計與 GM 監聽都不開")
			}
			ctx, stop := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() { done <- a.Serve(ctx, public) }()
			select {
			case <-started:
			case serveErr := <-done:
				t.Fatalf("Serve 沒有啟動：%v", serveErr)
			}
			s := &server{app: a, base: "http://" + public.Addr().String()}
			c, id := s.enter(t, s.login(t), ""), ids.UUID()
			if r := c.spin(id, 1).GetSpinResult().GetRound(); r.GetRoundId() != id {
				t.Errorf("玩家要轉得了一局，得 %v", r)
			}
			_ = c.ws.Close(websocket.StatusNormalClosure, "") // 沒有人讀的連線不會回關線，關機要等到逾時
			stop()
			if err := <-done; err != nil {
				t.Fatalf("關機：%v", err)
			}
			if got := logs.all(); len(got) != 1 || !strings.Contains(got[0], "憑據過期") || !strings.Contains(got[0], tt.until) {
				t.Errorf("要恰好一筆 Error，寫明憑據過期與到期日 %s，得 %q", tt.until, got)
			}
		})
	}
}

// 驗收 LE4：只放寬過期這一種。還沒生效的、過期而且另有一處不對的，照舊起不來；統計與 GM 單獨開各驗一次。
func TestExpiredLinkOnlyExcusesExpiry(t *testing.T) {
	ca := svclinktest.NewCA(t)
	issue := func(id svclink.Identity, role svclink.Role) [][]byte { return pemBlocks(t, ca.PEM(t, id, role)) }
	good, other := issue(linkSelf, svclink.RoleServer), issue(linkSelf, svclink.RoleServer)
	stranger := pemBlocks(t, svclinktest.NewCA(t).PEM(t, linkSelf, svclink.RoleServer))
	noEdge := func(netip.Prefix) (netip.Addr, error) { return netip.Addr{}, svclink.ErrConfig }
	tests := map[string]struct {
		pem   [][]byte
		after time.Duration
		mod   func(*config.Config)
		edge  EdgeLookup
		only  string // 空字串：統計與 GM 各驗一次
	}{
		"還沒生效":           {pem: good, after: -2 * time.Hour},
		"過期，是別款的":        {pem: issue("baccarat."+linkProject+".internal", svclink.RoleServer), after: leafExpired},
		"過期，是用戶端憑證":      {pem: issue(linkSelf, svclink.RoleClient), after: leafExpired},
		"過期，私鑰對不上":       {pem: [][]byte{other[0], good[1], good[2]}, after: leafExpired},
		"過期，CA 沒簽它":      {pem: [][]byte{good[0], good[1], stranger[2]}, after: leafExpired},
		"過期，檔案後面有雜訊":     {pem: append(good[:3:3], []byte("garbage")), after: leafExpired},
		"過期，找不到 edge 位址": {pem: good, after: leafExpired, edge: noEdge},
		"過期，專案名稱寫錯":      {pem: good, after: leafExpired, mod: func(c *config.Config) { c.Project = "Arcade Test" }},
		"過期，營運金鑰太短":      {pem: good, after: leafExpired, mod: func(c *config.Config) { c.OpsKeys = [][]byte{[]byte("short")} }, only: "統計"},
		"過期，GM 上限不合規定":   {pem: good, after: leafExpired, mod: func(c *config.Config) { c.GMCapPerAdjust = gmapi.CeilingPerAdjust + 1 }, only: "GM"},
	}
	for name, tt := range tests {
		for link, only := range map[string]func(*config.Config){
			"統計": func(c *config.Config) { c.GMPort = 0 },
			"GM": func(c *config.Config) { c.StatsPort = 0 },
		} {
			if tt.only != "" && tt.only != link {
				continue
			}
			t.Run(name+"／"+link, func(t *testing.T) {
				cfg := bothLinks(t, ca, 9100, 9200)
				only(&cfg)
				if tt.mod != nil {
					tt.mod(&cfg)
				}
				if err := os.WriteFile(cfg.SvcBundle, bytes.Join(tt.pem, nil), 0o600); err != nil {
					t.Fatal(err)
				}
				edge := tt.edge
				if edge == nil {
					edge = loopbackEdge
				}
				if a, err := New(cfg, slog.New(slog.DiscardHandler), clockAt{after: tt.after}, WithEdgeLookup(edge)); err == nil {
					_ = a.Shutdown(context.Background())
					t.Fatal("應該啟動失敗")
				}
			})
		}
	}
}

// pemBlocks 把憑據拆成三塊：私鑰、葉憑證、CA。
func pemBlocks(t *testing.T, b []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for blk, rest := pem.Decode(b); blk != nil; blk, rest = pem.Decode(rest) {
		out = append(out, pem.EncodeToMemory(blk))
	}
	if len(out) != 3 {
		t.Fatalf("憑據要有三塊，得 %d", len(out))
	}
	return out
}
