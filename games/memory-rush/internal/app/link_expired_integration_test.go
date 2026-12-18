//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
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

// bothLinks 是統計與 GM 都開的設定（預備站接上兩個後台時），共用同一份憑據。
func bothLinks(t *testing.T, ca *svclinktest.CA, stats, gm uint16) config.Config {
	t.Helper()
	cfg := linkConfig(t, ca, stats)
	cfg.Stage, cfg.GMPort, cfg.GMLookupsPerHour = config.StageNext, gm, config.DefaultGMLookupsPerHour
	return cfg
}

// 驗收 m-link-expired LE1、LE2：憑據過期後重啟，伺服器照常啟動、公開埠收得到玩家；統計與 GM 的監聽都不開，記一筆 Error。
func TestExpiredLinkStillServesPlayers(t *testing.T) {
	for name, tt := range map[string]struct {
		after time.Duration
		mod   func(*config.Config)
	}{
		"預備站兩個都開，葉憑證過期":       {leafExpired, func(*config.Config) {}},
		"預備站兩個都開，葉憑證與 CA 都過期": {bothExpired, func(*config.Config) {}},
		"正式站只開統計":             {bothExpired, func(c *config.Config) { c.Stage, c.GMPort, c.GMLookupsPerHour = config.StageProd, 0, 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			var lc net.ListenConfig
			listen := func() net.Listener {
				ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				return ln
			}
			// 統計與 GM 的埠由測試占到結束（lessons L-916）：伺服器要開哪一個，Start 都綁不上、Serve 回錯誤（同
			// TestServeClosesWhenStatsLinkCannotStart），所以 Serve 起得來就是兩個都沒開。不能拿了號碼就放掉再連過去驗：
			// 放掉的號碼會被下面的公開埠、管理埠或同時在跑的別的測試拿去，連得上的就不是內部監聽。
			s, g := listen(), listen()
			defer func() { _, _ = s.Close(), g.Close() }()
			cfg := bothLinks(t, svclinktest.NewCA(t), uint16(s.Addr().(*net.TCPAddr).Port), uint16(g.Addr().(*net.TCPAddr).Port))
			tt.mod(&cfg)

			started := make(chan struct{})
			logs := &logRecords{}
			a, err := New(t.Context(), cfg, slog.New(onMessage{logs, "伺服器啟動", started}), clockAt{after: tt.after}, "l3", WithEdgeLookup(loopbackEdge))
			if err != nil {
				t.Fatalf("憑據過期時伺服器要照常啟動：%v", err)
			}
			if a.StatsBackend() != nil || a.GMHandler() != nil {
				t.Error("憑據過期時統計與 GM 都不開")
			}
			ctx, stop := context.WithCancel(t.Context())
			done := make(chan error, 1)
			pub := listen()
			go func() { done <- a.Serve(ctx, pub, listen()) }()
			select {
			case <-started:
			case serveErr := <-done:
				t.Fatalf("Serve 沒有啟動：%v", serveErr)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+pub.Addr().String()+"/v1/auth/guest", http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("公開埠要照常服務：%v", err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Errorf("玩家要登入得了（200），得 %d", res.StatusCode)
			}
			for _, k := range []string{"stats", "gm"} {
				if v, ok := logs.attr("伺服器啟動", k); ok {
					t.Errorf("內部監聽不得開：啟動日誌記了 %s=%v", k, v)
				}
			}
			if got := logs.errors(); len(got) != 1 || !strings.Contains(got[0], "過期") || strings.Contains(got[0], "PRIVATE KEY") {
				t.Errorf("要恰好記一筆 Error、寫明過期、不帶憑據內容，得 %q", got)
			}
			stop()
			if err := <-done; err != nil {
				t.Fatalf("關機：%v", err)
			}
		})
	}
}

// 驗收 m-link-expired LE3：只放寬過期這一種。還沒生效的、過期而且另有一處不對的，照舊起不來。
func TestExpiredLinkOnlyExcusesExpiry(t *testing.T) {
	ca := svclinktest.NewCA(t)
	tests := map[string]struct {
		pem   func(*testing.T) []byte
		after time.Duration
	}{
		"還沒生效":        {func(t *testing.T) []byte { return ca.PEM(t, linkSelf, svclink.RoleServer) }, -2 * time.Hour},
		"過期，而且是別款的":   {func(t *testing.T) []byte { return ca.PEM(t, "slots."+linkProject+".internal", svclink.RoleServer) }, leafExpired},
		"過期，而且是用戶端憑證": {func(t *testing.T) []byte { return ca.PEM(t, linkSelf, svclink.RoleClient) }, leafExpired},
		"過期，而且私鑰對不上": {func(t *testing.T) []byte {
			return swapKey(t, ca.PEM(t, linkSelf, svclink.RoleServer), ca.PEM(t, linkSelf, svclink.RoleServer))
		}, leafExpired},
		"過期，而且 CA 沒簽它": {func(t *testing.T) []byte {
			return swapCA(t, ca.PEM(t, linkSelf, svclink.RoleServer), svclinktest.NewCA(t).PEM(t, linkSelf, svclink.RoleServer))
		}, leafExpired},
		"過期，而且檔案後面壞掉": {func(t *testing.T) []byte { return append(ca.PEM(t, linkSelf, svclink.RoleServer), "garbage"...) }, leafExpired},
	}
	for name, tt := range tests {
		for link, mod := range map[string]func(*config.Config){
			"統計": func(c *config.Config) { c.GMPort = 0 },
			"GM": func(c *config.Config) { c.StatsPort = 0 },
		} {
			t.Run(name+"／"+link, func(t *testing.T) {
				cfg := bothLinks(t, ca, 9100, 9200)
				mod(&cfg)
				if err := os.WriteFile(cfg.SvcBundle, tt.pem(t), 0o600); err != nil {
					t.Fatal(err)
				}
				if a, err := New(t.Context(), cfg, discardLogger(), clockAt{after: tt.after}, "l3", WithEdgeLookup(loopbackEdge)); err == nil {
					a.Close()
					t.Fatal("應該啟動失敗")
				}
			})
		}
	}
	cfg := bothLinks(t, ca, 9100, 9200)
	noEdge := func(netip.Prefix) (netip.Addr, error) { return netip.Addr{}, svclink.ErrConfig }
	if a, err := New(t.Context(), cfg, discardLogger(), clockAt{after: leafExpired}, "l3", WithEdgeLookup(noEdge)); err == nil {
		a.Close()
		t.Error("憑據過期、又找不到 edge 位址：應該啟動失敗")
	}
}

// blocks 把憑據拆成 PEM 區塊（私鑰、葉憑證、CA）。
func blocks(t *testing.T, b []byte) [][]byte {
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

// swapKey 是 a 的憑證配 b 的私鑰；swapCA 是 a 的私鑰與葉憑證配 b 的 CA。
func swapKey(t *testing.T, a, b []byte) []byte {
	t.Helper()
	x, y := blocks(t, a), blocks(t, b)
	return bytes.Join([][]byte{y[0], x[1], x[2]}, nil)
}

func swapCA(t *testing.T, a, b []byte) []byte {
	t.Helper()
	x, y := blocks(t, a), blocks(t, b)
	return bytes.Join([][]byte{x[0], x[1], y[2]}, nil)
}

// errors 是 Error 等級的日誌，每筆是訊息加全部欄位。
func (l *logRecords) errors() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.recs {
		if r.Level < slog.LevelError {
			continue
		}
		line := r.Message
		r.Attrs(func(a slog.Attr) bool {
			line += " " + a.String()
			return true
		})
		out = append(out, line)
	}
	return out
}
