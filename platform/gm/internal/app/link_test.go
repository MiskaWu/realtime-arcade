package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	project = "arcade-next"
	player  = "3f6c1e2a-8b4d-4c7e-9a1f-2d5b8e0c4a71"
)

// fakeBaccarat 是假的百家樂 GM 監聽（svclink，身分 baccarat.arcade-next.internal）：查餘額回 12500，調整一律生效。
type fakeBaccarat struct {
	mu    sync.Mutex
	posts []map[string]any
	keys  []string // 調整帶的冪等鍵
	asked []string // 名稱解析被問到的位子別名
	addr  netip.AddrPort
}

func (f *fakeBaccarat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		_, _ = io.WriteString(w, `{"balance":12500}`)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.posts = append(f.posts, body)
	f.keys = append(f.keys, r.Header.Get(svclink.HeaderIdempotencyKey))
	f.mu.Unlock()
	_, _ = io.WriteString(w, `{"result":"applied","balance":12500}`)
}

// resolve 只認位子 a 的別名，並記下被問到哪些名稱。
func (f *fakeBaccarat) resolve(_ context.Context, host string, _ uint16) ([]netip.AddrPort, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, host)
	if host != project+"-baccarat-a" {
		return nil, errors.New("查無此名")
	}
	return []netip.AddrPort{f.addr}, nil
}

func (f *fakeBaccarat) received() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

// linked 開一個假的百家樂，把 GM 的用戶端憑據寫進暫存檔，回傳接上它的設定（預備環境）。
func linked(t *testing.T) (app.Config, *fakeBaccarat) {
	t.Helper()
	ca := svclinktest.NewCA(t)
	f := &fakeBaccarat{}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, "baccarat."+project+".internal", svclink.RoleServer),
		Addr:   netip.MustParseAddrPort("127.0.0.1:0"), Edge: netip.MustParsePrefix("127.0.0.0/24"),
		Caller: "gm." + project + ".internal", Scope: svclink.ScopeControl(), Slot: "a", PerSource: 4, Now: svclinktest.Now,
	},
		svclink.Read("GET "+gamelink.BalancePath, svclink.Plain(f)),
		svclink.Write("POST "+gamelink.AdjustPath, svclink.Plain(f)),
	)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	f.addr = netip.MustParseAddrPort(a.String())
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	bundle := filepath.Join(t.TempDir(), "svc")
	if err = os.WriteFile(bundle, ca.PEM(t, "gm."+project+".internal", svclink.RoleClient), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := app.Load(env(map[string]string{
		"MR_GM_ENV": "staging", "MR_PROJECT": project, "MR_GM_BACCARAT_PORT": strconv.Itoa(int(f.addr.Port())),
		"MR_EDGE_NET": "127.0.0.0/24", "MR_SVC_BUNDLE": bundle,
	}))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Resolve = f.resolve
	return cfg, f
}

// 接線：GM 用 gm.<專案>.internal 的用戶端憑據、照 <專案>-baccarat-a、-b 的位子別名找百家樂，查餘額與調整都送到它的 GM 監聽。
func TestLinksReachBaccarat(t *testing.T) {
	t.Parallel()
	cfg, f := linked(t)
	links, err := app.Links(cfg, clock{}.Now)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := links["baccarat"]
	if len(links) != 1 || !ok {
		t.Fatalf("接上的帳本 %v，要只有百家樂", links)
	}
	w, _ := gm.PlayerAccount(player)
	if bal, err := l.Balance(t.Context(), w); err != nil || bal != 12500 {
		t.Fatalf("查餘額 %d %v", bal, err)
	}
	f.mu.Lock()
	asked := slices.Clone(f.asked)
	f.mu.Unlock()
	if !slices.Contains(asked, project+"-baccarat-a") {
		t.Errorf("名稱解析問了 %v，要有 %s-baccarat-a", asked, project)
	}
	if app.Policy(cfg).NoDemo == nil || !slices.Contains(app.Policy(cfg).NoDemo, "baccarat") {
		t.Errorf("接上百家樂之後示範身分要不能動它：%v", app.Policy(cfg).NoDemo)
	}
}

// 位子別名解析到 edge 網段外的位址就不連（P-26 的緩解：不靠名稱解析的結果決定連去哪個網段）。
func TestLinksStayInsideEdge(t *testing.T) {
	t.Parallel()
	cfg, f := linked(t)
	cfg.EdgeNet = netip.MustParsePrefix("10.89.0.0/24") // 假百家樂在 127.0.0.1，不在這個網段
	links, err := app.Links(cfg, clock{}.Now)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := gm.PlayerAccount(player)
	if _, err := links["baccarat"].Balance(t.Context(), w); err == nil {
		t.Fatal("網段外的位址要連不上")
	}
	if got := f.received(); len(got) != 0 {
		t.Errorf("網段外的位址收到 %v", got)
	}
}

// 預備環境接上百家樂：畫面標出只有百家樂接上；示範身分調整百家樂被拒（demo_game）、遊戲什麼都沒收到，
// 查百家樂的玩家回 403；示範身分照常調整沒接上的遊戲（替身）。
func TestStagingDemoCannotTouchBaccarat(t *testing.T) {
	t.Parallel()
	cfg, f := linked(t)
	a, err := app.New(cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	connected := map[string]bool{}
	for _, g := range games {
		m, _ := g.(map[string]any)
		id, _ := m["id"].(string)
		connected[id], _ = m["connected"].(bool)
	}
	if len(connected) != 3 || !connected["baccarat"] || connected["slots"] || connected["memory-rush"] {
		t.Fatalf("遊戲 %v：只有百家樂接上", info["games"])
	}
	code, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "support"})
	tok, _ := sess["token"].(string)
	if code != http.StatusCreated || tok == "" {
		t.Fatalf("登入 %d %v", code, sess)
	}
	code, res := send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
		"id": "c0ffee00c0ffee00", "game": "baccarat", "player": player, "amount": 500, "reason": "斷線補償",
	})
	if code != http.StatusOK || res["outcome"] != "refused" || res["code"] != "demo_game" {
		t.Fatalf("示範身分調整百家樂 %d %v，要被拒、代碼 demo_game", code, res)
	}
	if got := f.received(); len(got) != 0 {
		t.Fatalf("示範身分被拒，百家樂卻收到 %v", got)
	}
	code, pl := send(t, h, http.MethodGet, "/v1/players/baccarat/"+player, tok, nil)
	if code != http.StatusForbidden || pl["code"] != "demo_game" {
		t.Errorf("示範身分查百家樂的玩家 %d %v，要 403 demo_game", code, pl)
	}
	code, res = send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
		"id": "c0ffee00c0ffee01", "game": "slots", "player": player, "amount": 500, "reason": "斷線補償",
	})
	if code != http.StatusOK || res["outcome"] != "done" {
		t.Errorf("示範身分調整老虎機（替身）%d %v，要生效", code, res)
	}
}

// 憑據有問題時服務起不來，不會帶著接不上的帳本上線：檔案不存在、內容不是 GM 的用戶端憑據。
func TestLinksNeedGMBundle(t *testing.T) {
	t.Parallel()
	cfg, _ := linked(t)
	missing := cfg
	missing.Bundle = filepath.Join(t.TempDir(), "nope")
	if _, err := app.Links(missing, clock{}.Now); err == nil {
		t.Error("憑據檔不存在要報錯")
	}
	wrong := cfg
	wrong.Bundle = filepath.Join(t.TempDir(), "svc")
	ca := svclinktest.NewCA(t)
	if err := os.WriteFile(wrong.Bundle, ca.PEM(t, "backoffice."+project+".internal", svclink.RoleClient), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Links(wrong, clock{}.Now); err == nil {
		t.Error("別人的憑據要報錯")
	}
	if _, err := app.New(missing, nil, clock{}, nil); err == nil {
		t.Error("憑據檔不存在時服務要起不來")
	}
}
