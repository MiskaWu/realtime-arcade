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
	"time"

	"github.com/coder/websocket"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const linkGM = svclink.Identity("gm." + linkProject + ".internal")

// otherTitle 是第二款：GM 調整只動玩家欄寫的那一款。
const otherTitle = "neon-quarry"

// gmPost 直接打 GM 監聽背後的處理程式（svclink 的身分與前置條件由 TestServeOpensGMLink 驗）。
func gmPost(t *testing.T, h http.Handler, key, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, gmapi.AdjustPath(title), strings.NewReader(body))
	req.Header.Set(svclink.HeaderIdempotencyKey, key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// welcomeOf 以 tok 進 titleID 這一款，回傳 Welcome 後關線。
func (s *server) welcomeOf(t *testing.T, tok, titleID string) *pb.Welcome {
	t.Helper()
	c := s.dial(t)
	c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: tok, TitleId: titleID}}})
	w := c.recv().GetWelcome()
	if w == nil {
		t.Fatalf("進 %s 沒有收到 Welcome", titleID)
	}
	_ = c.ws.Close(websocket.StatusNormalClosure, "")
	return w
}

// 驗收 c-slots-gm-link G6：GM 監聽和轉輪用同一本帳。玩家進了第一款之後 GM 補 500，回應是補完的餘額；
// 玩家重連的 Welcome、下一局的結算前餘額都是它；第二款的餘額不動。上限照設定（單筆 1,000）。沒給 MR_GM_PORT 時沒有 GM 監聽。
func TestGMAdjustReachesPlay(t *testing.T) {
	cfg := gmLinkConfig(t, svclinktest.NewCA(t), 9200) // 監聽組好但不 Start：這裡直接打背後的處理程式
	cfg.GMCapPerAdjust, cfg.GMCapPerWindow = 1_000, 10_000
	s := startWith(t, cfg, nil, WithEdgeLookup(loopbackEdge))
	h := s.app.GMHandler()
	if h == nil {
		t.Fatal("給了 MR_GM_PORT，GM 監聽應該開")
	}
	g := s.guest(t)
	tok, player := g.GetAccessToken(), g.GetPlayerId()
	if w := s.welcomeOf(t, tok, title); w.GetBalance() != 5000 {
		t.Fatalf("第一款進場的餘額 %d", w.GetBalance())
	}
	if w := s.welcomeOf(t, tok, otherTitle); w.GetBalance() != 5000 {
		t.Fatalf("第二款進場的餘額 %d", w.GetBalance())
	}
	body := `{"player":"` + player + `","amount":500,"note":"補償"}`
	if code, res := gmPost(t, h, "req-1", body); code != http.StatusOK || res != `{"result":"applied","balance":5500}` {
		t.Fatalf("GM 補發：%d %s", code, res)
	}
	c := s.enter(t, tok, "")
	if c.welcome.GetBalance() != 5500 {
		t.Fatalf("GM 補發之後重連的餘額 %d，應為 5500", c.welcome.GetBalance())
	}
	id := ids.UUID()
	if r := c.spin(id, 1).GetSpinResult().GetRound(); r.GetBalanceBefore() != 5500 {
		t.Fatalf("GM 補發之後下一局的結算前餘額 %d，應為 5500", r.GetBalanceBefore())
	}
	c.ack(id)
	if w := s.welcomeOf(t, tok, otherTitle); w.GetBalance() != 5000 {
		t.Fatalf("GM 只補第一款，第二款的餘額卻是 %d", w.GetBalance())
	}
	over := `{"player":"` + player + `","amount":1001,"note":"超過單筆上限"}`
	if code, res := gmPost(t, h, "req-2", over); code != http.StatusConflict || res != `{"result":"cap"}` {
		t.Fatalf("超過設定的單筆上限：%d %s", code, res)
	}
	if start(t).app.GMHandler() != nil {
		t.Fatal("沒給 MR_GM_PORT，GM 監聽不該開")
	}
}

// gmLinkConfig 是預備站開 GM 監聽（不開統計）的設定：憑據寫進暫存檔，edge 網段換成本機。
func gmLinkConfig(t *testing.T, ca *svclinktest.CA, port uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, ca.PEM(t, linkSelf, svclink.RoleServer), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := l3Config()
	cfg.Stage, cfg.GMPort, cfg.GMCapPerAdjust, cfg.GMCapPerWindow = engine.StageNext, port, gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow
	cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = netip.MustParsePrefix("127.0.0.0/24"), linkProject, "b", path
	return cfg
}

// gmLinkClient 是 caller 的用戶端（ca 簽的憑據），連 ap 上的監聽。
func gmLinkClient(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort) *svclink.Client {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-slots-b"}, Port: ap.Port(),
		Now: svclinktest.Now, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return cl
}

// 驗收 G4（ADR-0006 決策 2、7、8）：設定給了 MR_GM_PORT，Serve 開起 GM 監聽（綁在 edge 網段裡自己的位址）。
// GM 的憑證查得到餘額、寫入要先問位子與開機編號再帶冪等鍵送；沒帶預期位子的寫入在處理程式之前就被擋；
// 營運後台的憑證握手就被拒；公開埠沒有這兩個路徑；關機時一起關。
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
	a, err := New(gmLinkConfig(t, ca, port), logger, fixedClock{}, WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	public := listen()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, public) }()
	select {
	case <-started:
	case serveErr := <-done:
		t.Fatalf("Serve 沒有啟動：%v", serveErr)
	}
	ap := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port)
	gm := gmLinkClient(t, ca, linkGM, ap)
	res, err := gm.Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath(title) + "?player=p1"})
	if err != nil || res.Status != http.StatusOK || strings.TrimSpace(string(res.Body)) != `{"balance":0}` {
		t.Fatalf("GM 查沒來過的玩家：%v %v", res, err)
	}
	target, err := gm.Target(t.Context())
	if err != nil || target.Slot != "b" {
		t.Fatalf("GM 問位子：%+v %v", target, err)
	}
	body := []byte(`{"player":"p1","amount":500,"note":"補償"}`)
	header := http.Header{svclink.HeaderIdempotencyKey: {"req-1"}, "Content-Type": {"application/json"}}
	res, err = gm.Write(t.Context(), target, svclink.Request{Method: http.MethodPost, Path: gmapi.AdjustPath(title), Header: header, Body: body})
	if err != nil || res.Status != http.StatusConflict || strings.TrimSpace(string(res.Body)) != `{"result":"no_account"}` {
		t.Fatalf("GM 補發給沒來過的玩家：%v %v", res, err)
	}
	res, err = gm.Do(t.Context(), svclink.Request{Method: http.MethodPost, Path: gmapi.AdjustPath(title), Header: header, Body: body})
	if err != nil || res.Status != http.StatusPreconditionRequired {
		t.Fatalf("沒帶預期位子的寫入應該在處理程式之前擋下（428）：%v %v", res, err)
	}
	if _, err := gmLinkClient(t, ca, linkBackoffice, ap).Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath(title) + "?player=p1"}); err == nil {
		t.Fatal("營運後台的憑證不該連得上 GM 監聽")
	}
	c := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+public.Addr().String()+gmapi.AdjustPath(title), bytes.NewReader(body))
	req.Header = header
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("公開埠打 GM 調整得 %d，應為 404", resp.StatusCode)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
	if _, err := gm.Do(t.Context(), svclink.Request{Method: http.MethodGet, Path: gmapi.BalancePath(title) + "?player=p1"}); !errors.Is(err, svclink.ErrNotDelivered) {
		t.Errorf("關機之後 GM 監聽應該關了，得 %v", err)
	}
}

// 驗收 G4：GM 監聽組不起來就啟動失敗（同統計監聽；不帶著打不通的監聽跑）。
func TestGMLinkFailsFast(t *testing.T) {
	ca := svclinktest.NewCA(t)
	tests := map[string]struct {
		mod  func(*config.Config)
		edge EdgeLookup
	}{
		"憑據檔讀不到": {func(c *config.Config) { c.SvcBundle = filepath.Join(t.TempDir(), "missing") }, loopbackEdge},
		"憑據是別款的": {func(c *config.Config) {
			path := filepath.Join(t.TempDir(), "svc")
			if err := os.WriteFile(path, ca.PEM(t, "baccarat."+linkProject+".internal", svclink.RoleServer), 0o600); err != nil {
				t.Fatal(err)
			}
			c.SvcBundle = path
		}, loopbackEdge},
		"找不到 edge 位址": {func(*config.Config) {}, func(netip.Prefix) (netip.Addr, error) { return netip.Addr{}, svclink.ErrConfig }},
		"上限不合規定":      {func(c *config.Config) { c.GMCapPerAdjust = gmapi.CeilingPerAdjust + 1 }, loopbackEdge},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := gmLinkConfig(t, ca, 9200)
			tt.mod(&cfg)
			if a, err := New(cfg, slog.New(slog.DiscardHandler), fixedClock{}, WithEdgeLookup(tt.edge)); err == nil {
				_ = a.Shutdown(context.Background())
				t.Fatal("應該啟動失敗")
			}
		})
	}
}

// 驗收 G5（決策 5）：正式環境給了 MR_GM_PORT 也不開，開始服務時記一筆警告寫明原因。
func TestNoGMLinkInProd(t *testing.T) {
	cfg := l3Config()
	cfg.Stage, cfg.GMSkipped = engine.StageProd, "MR_STAGE 不是 next：不開 GM 監聽"
	warned := make(chan struct{})
	a, err := New(cfg, slog.New(onMessage{slog.DiscardHandler, "給了 MR_GM_PORT 但不開 GM 監聽", warned}), fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if a.GMHandler() != nil {
		t.Fatal("正式環境不開 GM 監聽")
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, ln) }()
	select {
	case <-warned:
	case serveErr := <-done:
		t.Fatalf("Serve 提早結束：%v", serveErr)
	case <-time.After(5 * time.Second):
		t.Fatal("正式環境給了 MR_GM_PORT，要記一筆警告")
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
}
