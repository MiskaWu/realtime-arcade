//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const linkGM = svclink.Identity("gm." + linkProject + ".internal")

// gmPost 直接打 GM 監聽背後的處理程式（synctest 裡不能開真的監聽；svclink 的身分與前置條件由 TestServeOpensGMLink 驗）。
func gmPost(t *testing.T, h http.Handler, key, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, gmapi.AdjustPath, strings.NewReader(body))
	req.Header.Set(svclink.HeaderIdempotencyKey, key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// 驗收 G6：GM 監聽和牌桌用同一本帳。玩家入座之後 GM 補 500，回應是補完的餘額，玩家重連看到的也是；
// 上限照設定（單筆 1,000）。沒給 MR_GM_PORT 時沒有 GM 監聽。
func TestGMAdjustReachesTable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := rigConfig()
		cfg.GMPort, cfg.GMCapPerAdjust, cfg.GMCapPerWindow = 9200, 1_000, 10_000
		r := newRigWith(t, cfg, nil)
		h := r.app.GMHandler()
		if h == nil {
			t.Fatal("給了 MR_GM_PORT，GM 監聽應該開")
		}
		l := r.login("阿明")
		first := r.dial(l)
		if s := wait(first, (*pb.ServerMessage).GetTableSnapshot); s.GetBalance() != ledger.NewPlayerGrant {
			t.Fatalf("入座的餘額 %d", s.GetBalance())
		}
		_ = first.ws.Close(websocket.StatusNormalClosure, "")
		first.closed()

		body := `{"player":"` + l.GetPlayerId() + `","amount":500,"note":"補償"}`
		if code, res := gmPost(t, h, "req-1", body); code != http.StatusOK || res != `{"result":"applied","balance":10500}` {
			t.Fatalf("GM 補發：%d %s", code, res)
		}
		if s := wait(r.dial(l), (*pb.ServerMessage).GetTableSnapshot); s.GetBalance() != ledger.NewPlayerGrant+500 {
			t.Fatalf("GM 補發之後重連的餘額 %d，應為 %d", s.GetBalance(), ledger.NewPlayerGrant+500)
		}
		over := `{"player":"` + l.GetPlayerId() + `","amount":1001,"note":"超過單筆上限"}`
		if code, res := gmPost(t, h, "req-2", over); code != http.StatusConflict || res != `{"result":"cap"}` {
			t.Fatalf("超過設定的單筆上限：%d %s", code, res)
		}
		if newRig(t).app.GMHandler() != nil {
			t.Fatal("沒給 MR_GM_PORT，GM 監聽不該開")
		}
	})
}

// gmLinkConfig 是預備站開 GM 監聽（不開統計）的設定：憑據寫進暫存檔，edge 網段換成本機。
func gmLinkConfig(t *testing.T, ca *svclinktest.CA, port uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, ca.PEM(t, linkSelf, svclink.RoleServer), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := rigConfig()
	cfg.GMPort, cfg.GMCapPerAdjust, cfg.GMCapPerWindow = port, gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow
	cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = netip.MustParsePrefix("127.0.0.0/24"), linkProject, "b", path
	return cfg
}

// gmLinkClient 是 caller 的用戶端（ca 簽的憑據），連 ap 上的監聽。
func gmLinkClient(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort) *svclink.Client {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-baccarat-b"}, Port: ap.Port(),
		Now: svclinktest.Now, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

// 驗收 G4（ADR-0006 決策 2、7、8）：設定給了 MR_GM_PORT，Serve 開起 GM 監聽（綁在 edge 網段裡自己的位址）。
// GM 的憑證查得到餘額、寫入要先問位子與開機編號再帶冪等鍵送；沒帶預期位子的寫入在處理程式之前就被擋；
// 營運後台的憑證握手就被拒；公開埠與管理埠沒有這兩個路徑；關機時一起關。
func TestServeOpensGMLink(t *testing.T) {
	ca := svclinktest.NewCA(t)
	var lc net.ListenConfig
	listen := func() net.Listener {
		ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln
	}
	free := listen() // 先占一個空的埠拿號碼再放掉：svclink 只收設定的埠
	port := uint16(free.Addr().(*net.TCPAddr).Port)
	_ = free.Close()

	started := make(chan struct{})
	logger := slog.New(onMessage{slog.DiscardHandler, "伺服器啟動", started})
	a, err := New(t.Context(), gmLinkConfig(t, ca, port), logger, fixedClock{}, "l3", WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	l := Listeners{Public: listen(), Admin: listen()}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, l) }()
	select {
	case <-started:
	case serveErr := <-done:
		t.Fatalf("Serve 沒有啟動：%v", serveErr)
	}
	ap := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port)
	gm := gmLinkClient(t, ca, linkGM, ap)
	res, err := gm.Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath + "?player=p1"})
	if err != nil || res.Status != http.StatusOK || strings.TrimSpace(string(res.Body)) != `{"balance":0}` {
		t.Fatalf("GM 查沒來過的玩家：%v %v", res, err)
	}
	target, err := gm.Target(t.Context())
	if err != nil || target.Slot != "b" {
		t.Fatalf("GM 問位子：%+v %v", target, err)
	}
	body := []byte(`{"player":"p1","amount":500,"note":"補償"}`)
	header := http.Header{svclink.HeaderIdempotencyKey: {"req-1"}, "Content-Type": {"application/json"}}
	res, err = gm.Write(t.Context(), target, svclink.Request{Method: http.MethodPost, Path: gmapi.AdjustPath, Header: header, Body: body})
	if err != nil || res.Status != http.StatusConflict || strings.TrimSpace(string(res.Body)) != `{"result":"no_account"}` {
		t.Fatalf("GM 補發給沒來過的玩家：%v %v", res, err)
	}
	res, err = gm.Do(t.Context(), svclink.Request{Method: http.MethodPost, Path: gmapi.AdjustPath, Header: header, Body: body})
	if err != nil || res.Status != http.StatusPreconditionRequired {
		t.Fatalf("沒帶預期位子的寫入應該在處理程式之前擋下（428）：%v %v", res, err)
	}
	if _, err := gmLinkClient(t, ca, linkBackoffice, ap).Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath + "?player=p1"}); err == nil {
		t.Fatal("營運後台的憑證不該連得上 GM 監聽")
	}
	c := &http.Client{Timeout: 5 * time.Second}
	for _, ln := range []net.Listener{l.Public, l.Admin} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+ln.Addr().String()+gmapi.AdjustPath, bytes.NewReader(body))
		req.Header = header
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s 打 GM 調整得 %d，應為 404", ln.Addr(), resp.StatusCode)
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
	if _, err := gm.Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath + "?player=p1"}); !errors.Is(err, svclink.ErrNotDelivered) {
		t.Errorf("關機之後 GM 監聽應該關了，得 %v", err)
	}
}

// 驗收 G5（決策 5）：正式環境給了 MR_GM_PORT 也不開，啟動時記一筆警告。
func TestNoGMLinkInProd(t *testing.T) {
	cfg := rigConfig()
	cfg.Stage, cfg.GMSkipped = config.StageProd, "MR_STAGE=prod：正式環境不開 GM 監聽"
	warned := make(chan struct{})
	a, err := New(t.Context(), cfg, slog.New(onMessage{slog.DiscardHandler, "給了 MR_GM_PORT 但不開 GM 監聽", warned}), fixedClock{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	if a.GMHandler() != nil {
		t.Fatal("正式環境不開 GM 監聽")
	}
	select {
	case <-warned:
	default:
		t.Fatal("正式環境給了 MR_GM_PORT，要記一筆警告")
	}
}
