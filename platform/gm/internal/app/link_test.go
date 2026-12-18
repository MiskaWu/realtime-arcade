package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	project = "arcade-next"
	player  = "3f6c1e2a-8b4d-4c7e-9a1f-2d5b8e0c4a71"
)

// fakeGame 是假的遊戲 GM 監聽（svclink，身分 <服務>.arcade-next.internal）：查餘額回 12500，調整一律生效，記下打到哪條路徑。
type fakeGame struct {
	service string
	mu      sync.Mutex
	posts   []map[string]any
	keys    []string // 調整帶的冪等鍵
	paths   []string // 每個請求的路徑（含查餘額）
	asked   []string // 名稱解析被問到的位子別名
	addr    netip.AddrPort
}

func (f *fakeGame) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, gamelink.MatchesPath+"/") {
		_, _ = io.WriteString(w, `{"match":"`+r.PathValue("match")+`",`+matchRow+`,"settlements":[],"refunds":[]}`)
		return
	}
	if r.URL.Path == gamelink.MatchesPath {
		_, _ = io.WriteString(w, `{"matches":[{"match":"`+rushMatch+`",`+matchRow+`}]}`)
		return
	}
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

// 假遊戲的局紀錄：清單一局、明細沒有結算與退款（形狀照 platform/gm/testdata/matchlink_examples.json）。
const (
	rushMatch = "6f1e2d3c-4b5a-4968-8776-655443322110"
	matchRow  = `"ended_at":"2026-12-16T03:12:45.123Z","rules_version":3,"seat":2,"score":1840,"chips":1325,"wagered":2400,"paid_out":2725`
)

// resolve 只認位子 a 的別名，並記下被問到哪些名稱。
func (f *fakeGame) resolve(_ context.Context, host string, _ uint16) ([]netip.AddrPort, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, host)
	if host != project+"-"+f.service+"-a" {
		return nil, errors.New("查無此名")
	}
	return []netip.AddrPort{f.addr}, nil
}

func (f *fakeGame) received() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posts)
}

func (f *fakeGame) hit() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.paths)
}

// linked 開一個假的百家樂，回傳接上它的設定（預備環境）。
func linked(t *testing.T) (app.Config, *fakeGame) {
	t.Helper()
	return linkTo(t, "baccarat")
}

// linkTo 開一個假的遊戲 GM 監聽：沒給款式時路由在 /gm/v1，給了就每一款各掛 /gm/v1/titles/<款式>；局紀錄的兩條讀取路由一律掛。
// 把 GM 的用戶端憑據寫進暫存檔，回傳只接上它的設定（預備環境，埠變數照 app.PortVar）。
func linkTo(t *testing.T, service string, titles ...string) (app.Config, *fakeGame) {
	t.Helper()
	ca := svclinktest.NewCA(t)
	f := &fakeGame{service: service}
	bases := []gamelink.Base{gamelink.Root}
	if len(titles) > 0 {
		bases = make([]gamelink.Base, 0, len(titles))
		for _, title := range titles {
			b, err := gamelink.Title(title)
			if err != nil {
				t.Fatal(err)
			}
			bases = append(bases, b)
		}
	}
	routes := make([]svclink.Route, 0, 2*len(bases)+2)
	for _, b := range bases {
		routes = append(routes, svclink.Read("GET "+b.Balance(), svclink.Plain(f)), svclink.Write("POST "+b.Adjust(), svclink.Plain(f)))
	}
	routes = append(routes, svclink.Read("GET "+gamelink.MatchesPath, svclink.Plain(f)), svclink.Read("GET "+gamelink.MatchesPath+"/{match}", svclink.Plain(f)))
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, svclink.Identity(service+"."+project+".internal"), svclink.RoleServer),
		Addr:   netip.MustParseAddrPort("127.0.0.1:0"), Edge: netip.MustParsePrefix("127.0.0.0/24"),
		Caller: "gm." + project + ".internal", Scope: svclink.ScopeControl(), Slot: "a", PerSource: 4, Now: svclinktest.Now,
	}, routes...)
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
		"MR_STAGE": "next", "MR_GM_MODE": "both", "MR_PROJECT": project, app.PortVar(service): strconv.Itoa(int(f.addr.Port())),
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
	l, ok := links.Ledgers["baccarat"]
	if len(links.Ledgers) != 1 || len(links.Matches) != 0 || !ok {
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
	if _, err := links.Ledgers["baccarat"].Balance(t.Context(), w); err == nil {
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
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	connected, demo := map[string]bool{}, map[string]bool{}
	for _, g := range games {
		m, _ := g.(map[string]any)
		id, _ := m["id"].(string)
		connected[id], _ = m["connected"].(bool)
		demo[id], _ = m["demo"].(bool)
	}
	if len(connected) != len(app.TableGames(api.EnvNext)) || !connected["baccarat"] || connected["slots-neon-orchard"] || connected["memory-rush"] {
		t.Fatalf("遊戲 %v：只有百家樂接上", info["games"])
	}
	// 遊戲清單照實寫示範身分能不能動（畫面靠它標選單），和服務的規定（Policy.NoDemo）是同一份。
	for id, ok := range demo {
		if ok == (id == "baccarat") {
			t.Fatalf("遊戲 %v：示範身分只有接上的百家樂不能動（%s 是 %v）", info["games"], id, ok)
		}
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
		"id": "c0ffee00c0ffee01", "game": "slots-neon-orchard", "player": player, "amount": 500, "reason": "斷線補償",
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
	if _, err := app.New(t.Context(), missing, nil, clock{}, nil); err == nil {
		t.Error("憑據檔不存在時服務要起不來")
	}
}

// 驗收 S5（g-gm-slots-link）：只給老虎機的埠時接上老虎機的每一款（資料表上的）：用同一張 GM 憑據、照 <專案>-slots-a 找老虎機，
// 每一款的查餘額與調整都打到那一款的路徑，不會送到別款；百家樂沒接上。
func TestLinksReachEachSlotsTitle(t *testing.T) {
	t.Parallel()
	titles := app.SlotsTitles() // 資料表裡老虎機的每一款
	cfg, f := linkTo(t, "slots", titles...)
	links, err := app.Links(cfg, clock{}.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(links.Ledgers) != len(titles) || len(links.Matches) != 0 {
		t.Fatalf("接上的帳本 %v，要只有老虎機的 %d 款", links, len(titles))
	}
	w, _ := gm.PlayerAccount(player)
	for i, title := range titles {
		l, ok := links.Ledgers[gm.GameID("slots-"+title)]
		if !ok {
			t.Fatalf("沒接上 slots-%s：%v", title, links)
		}
		if bal, err := l.Balance(t.Context(), w); err != nil || bal != 12500 {
			t.Fatalf("%s 查餘額 %d %v", title, bal, err)
		}
		pin, err := l.(gm.Pinner).Pin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		key := "gm/k" + strconv.Itoa(i)
		tx := gm.Tx{Key: key, Entries: []gm.Entry{{Account: w, Amount: 100}, {Account: gm.AdjustAccount, Amount: -100}}, Note: "補償", At: svclinktest.Now(), Pin: pin}
		if err := l.Post(t.Context(), tx); err != nil {
			t.Fatalf("%s 調整：%v", title, err)
		}
		hit := f.hit()
		base := "/gm/v1/titles/" + title
		if got := hit[len(hit)-2:]; got[0] != base+"/balance" || got[1] != base+"/adjust" {
			t.Errorf("%s 打到 %v，要 %s 的查餘額與調整", title, got, base)
		}
	}
	if n := len(f.received()); n != len(titles) {
		t.Errorf("老虎機收到 %d 筆調整，要 %d", n, len(titles))
	}
	f.mu.Lock()
	asked := slices.Clone(f.asked)
	f.mu.Unlock()
	if !slices.Contains(asked, project+"-slots-a") || slices.ContainsFunc(asked, func(h string) bool { return strings.Contains(h, "baccarat") }) {
		t.Errorf("名稱解析問了 %v，要問 %s-slots-a、不問百家樂", asked, project)
	}
	noDemo := app.Policy(cfg).NoDemo
	for _, title := range titles {
		if !slices.Contains(noDemo, gm.GameID("slots-"+title)) {
			t.Errorf("接上老虎機之後示範身分要不能動 slots-%s：%v", title, noDemo)
		}
	}
	if slices.Contains(noDemo, "baccarat") {
		t.Errorf("百家樂沒接上，示範身分要照常能動它：%v", noDemo)
	}
}

// 驗收 S6（g-gm-slots-link）：接上老虎機時畫面標老虎機每一款已接上、百家樂與搶記憶體沒有；示範身分調整任一款被拒、老虎機什麼都沒收到。
func TestStagingSlotsTitlesConnected(t *testing.T) {
	t.Parallel()
	cfg, f := linkTo(t, "slots", app.SlotsTitles()...)
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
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
	want := map[string]bool{"baccarat": false, "memory-rush": false, "demo-ledger": false}
	for _, title := range app.SlotsTitles() {
		want["slots-"+title] = true
	}
	if !maps.Equal(connected, want) {
		t.Fatalf("接上的遊戲 %v，要 %v", connected, want)
	}
	_, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "support"})
	tok, _ := sess["token"].(string)
	code, res := send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
		"id": "c0ffee00c0ffee02", "game": "slots-neon-quarry", "player": player, "amount": 500, "reason": "斷線補償",
	})
	if code != http.StatusOK || res["outcome"] != "refused" || res["code"] != "demo_game" {
		t.Fatalf("示範身分調整老虎機 %d %v，要被拒、代碼 demo_game", code, res)
	}
	if got := f.received(); len(got) != 0 {
		t.Fatalf("示範身分被拒，老虎機卻收到 %v", got)
	}
}
