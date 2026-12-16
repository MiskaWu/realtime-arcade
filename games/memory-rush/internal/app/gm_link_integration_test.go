//go:build integration

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gmlookup"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

var linkGM = svclink.Identity("gm." + linkProject + ".internal")

// gmConfig 是預備站接上 GM 時的設定（沒有統計監聽）：憑據寫進暫存檔，edge 網段換成本機。
func gmConfig(t *testing.T, ca *svclinktest.CA, port uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, ca.PEM(t, linkSelf, svclink.RoleServer), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Stage, cfg.GMPort, cfg.GMLookupsPerHour = config.StageNext, port, config.DefaultGMLookupsPerHour
	cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = netip.MustParsePrefix("127.0.0.0/24"), linkProject, "a", path
	return cfg
}

// linkGet 以 caller 的用戶端憑據（ca 簽的）對 ap 上的 GM 監聽送一個請求。
func linkGet(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort, method, path string) (*svclink.Response, error) {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-memory-rush-a"}, Port: ap.Port(),
		Now: svclinktest.Now, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return cl.Do(t.Context(), svclink.Request{Method: method, Path: path})
}

func result(res *svclink.Response) string {
	var r struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(res.Body, &r)
	return r.Result
}

// gmStore 存一局：座位 1 是 player，其他是 bot；結束在測試 CA 的固定時刻（台北 12-10 08:00）。
func gmStore(t *testing.T, player string) (*store.Memory, string) {
	t.Helper()
	at := svclinktest.Now().Add(-time.Minute)
	m := &store.Match{ID: ids.UUID(), RulesVersion: 3, StartedAt: at.Add(-90 * time.Second), EndedAt: at}
	for i := range m.Players {
		m.Players[i].Seat = uint8(i)
	}
	m.Players[1].PlayerID, m.Players[1].Score, m.Players[1].Chips = player, 70, 930
	s := store.NewMemory()
	if err := s.CreatePlayer(t.Context(), store.Player{ID: player, Name: "真名不得外流"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMatch(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return s, m.ID
}

// 驗收 g-mr-gm-lookup ML10、ML12：GM 監聽是 newGMLink 組的 svclink 監聽（控制範圍），只收 GM 的身分；
// 營運後台、別的專案的 GM、別把 CA 簽的 GM 憑證都握手失敗。只有 GET：POST 不收。
// 局號在路徑裡：沒編碼的「..」被路由器轉址、編碼過的回 400，都查不到東西。回應沒有玩家名稱。
func TestGMLink(t *testing.T) {
	ca := svclinktest.NewCA(t)
	player := ids.UUID()
	mem, matchID := gmStore(t, player)
	cfg := gmConfig(t, ca, 9200)
	h, err := gmlookup.New(gmlookup.Config{Reader: mem, PerHour: 600, Now: svclinktest.Now})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newGMLink(cfg, h, netip.MustParseAddrPort("127.0.0.1:0"), svclinktest.Now, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	addr, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	ap := netip.MustParseAddrPort(addr.String())

	res, err := linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"?player="+player)
	var page struct {
		Matches []map[string]any `json:"matches"`
	}
	if err != nil || res.Status != http.StatusOK || json.Unmarshal(res.Body, &page) != nil || len(page.Matches) != 1 || page.Matches[0]["match"] != matchID {
		t.Fatalf("GM 查清單：%v %v", res, err)
	}
	res, err = linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"/"+matchID+"?player="+player)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("GM 查明細：%v %v", res, err)
	}
	if bytes.Contains(res.Body, []byte("真名不得外流")) || containsName(res.Body) {
		t.Error("回應不得有玩家名稱")
	}
	res, err = linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"/"+matchID+"?player="+ids.UUID())
	if err != nil || res.Status != http.StatusNotFound || result(res) != "not_found" {
		t.Errorf("別人的玩家編號加這一局要 404：%v %v", res, err)
	}
	res, err = linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"/%2E%2E?player="+player)
	if err != nil || res.Status != http.StatusBadRequest || result(res) != "invalid" {
		t.Errorf("編碼過的 .. 要 400 invalid：%v %v", res, err)
	}
	res, err = linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"/..?player="+player)
	if err != nil || res.Status == http.StatusOK {
		t.Errorf("沒編碼的 .. 不得回 200：%v %v", res, err)
	}
	res, err = linkGet(t, ca, linkGM, ap, http.MethodPost, gmlookup.ListPath+"?player="+player)
	if err != nil || res.Status != http.StatusMethodNotAllowed {
		t.Errorf("只有 GET：POST 要 405，得 %v %v", res, err)
	}
	for name, c := range map[string]struct {
		ca     *svclinktest.CA
		caller svclink.Identity
	}{
		"營運後台的身分":        {ca, linkBackoffice},
		"別的專案的 GM":       {ca, svclink.Identity("gm.other.internal")},
		"別把 CA 簽的 GM 憑證": {svclinktest.NewCA(t), linkGM},
	} {
		if _, err := linkGet(t, c.ca, c.caller, ap, http.MethodGet, gmlookup.ListPath+"?player="+player); !errors.Is(err, svclink.ErrNotDelivered) && !errors.Is(err, svclink.ErrMaybeDelivered) {
			t.Errorf("%s：握手應該失敗，得 %v", name, err)
		}
	}
}

// containsName 回報回應的 JSON 裡有沒有 name 這類能識別真人的鍵。
func containsName(body []byte) bool {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	for _, k := range []string{"name", "display_name", "created_at", "drill_id", "bot_cohort", "seed", "seed_commit"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// 驗收 ML10：公開埠與管理埠沒有 /gm/v1/ 的路徑（404）；GM 監聽背後的路由由 GMHandler 給（L3 直接打）。
// 驗收 ML9：MR_STAGE 不是 next 時讀設定就不開（GMSkipped），啟動時記一筆警告寫明原因。
func TestGMOnlyOnItsOwnListener(t *testing.T) {
	ca := svclinktest.NewCA(t)
	a, err := New(t.Context(), gmConfig(t, ca, 9200), discardLogger(), fixedClock{}, "l3", WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.GMHandler() == nil || a.gmLink == nil {
		t.Fatal("給了 MR_GM_PORT、MR_STAGE=next，GM 監聽應該組好")
	}
	target := gmlookup.ListPath + "?player=" + ids.UUID()
	for name, h := range map[string]http.Handler{"公開埠": a.Handler(), "管理埠": a.AdminHandler()} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s 不得有 GM 的路徑，得 %d", name, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	a.GMHandler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Errorf("GM 監聽背後的路由要回 200，得 %d", rec.Code)
	}

	cfg := testConfig()
	cfg.GMSkipped = "MR_STAGE=prod：正式環境不開 GM 監聽"
	logs := &logRecords{}
	b, err := New(t.Context(), cfg, slog.New(logs), fixedClock{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.GMHandler() != nil || b.gmLink != nil {
		t.Error("不是預備站不得開 GM 監聽")
	}
	if v, ok := logs.attr("給了 MR_GM_PORT 但不開 GM 監聽", "reason"); !ok || v.String() != cfg.GMSkipped {
		t.Errorf("要記不開的原因，得 %v %v", v, ok)
	}
}

// 驗收 ML10：Serve 開起 GM 監聽（綁在 edge 網段裡自己的位址），GM 查得到；收到停機訊號時最先關，在排空房間之前。
func TestServeOpensGMLinkAndClosesItFirst(t *testing.T) {
	ca := svclinktest.NewCA(t)
	var lc net.ListenConfig
	listen := func() net.Listener {
		ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln
	}
	free := listen()
	port := uint16(free.Addr().(*net.TCPAddr).Port)
	_ = free.Close()
	player := ids.UUID()
	mem, _ := gmStore(t, player)

	started := make(chan struct{})
	logs := &logRecords{}
	a, err := New(t.Context(), gmConfig(t, ca, port), slog.New(onMessage{logs, "伺服器啟動", started}), fixedClock{}, "l3", WithEdgeLookup(loopbackEdge), WithStore(mem))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, listen(), listen()) }()
	select {
	case <-started:
	case serveErr := <-done:
		t.Fatalf("Serve 沒有啟動：%v", serveErr)
	}
	ap := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port)
	if res, err := linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"?player="+player); err != nil || res.Status != http.StatusOK {
		t.Fatalf("Serve 開的 GM 監聽應該查得到：%v %v", res, err)
	}
	if v, ok := logs.attr("伺服器啟動", "gm"); !ok || v.String() != ap.String() {
		t.Errorf("啟動日誌要記 GM 監聽的位址 %s，得 %v %v", ap, v, ok)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
	if _, err := linkGet(t, ca, linkGM, ap, http.MethodGet, gmlookup.ListPath+"?player="+player); !errors.Is(err, svclink.ErrNotDelivered) {
		t.Errorf("關機之後 GM 監聽應該關了，得 %v", err)
	}
	closed, drain := logs.index("GM 監聽已關"), logs.index("開始排空")
	if closed < 0 || drain < 0 || closed > drain {
		t.Errorf("GM 監聽要在排空房間之前關（日誌順序：GM 監聽已關 %d、開始排空 %d）", closed, drain)
	}
}

// 驗收 ML14：進行中的局查不到（還沒落庫）；打完、落庫之後查得到，明細是這個座位被接受的每一發。
// 打一整局要在 synctest 的假時鐘裡（不能開真的監聽，也不能載入照真實時刻簽的憑據），查詢直接接在伺服器的儲存上。
func TestGMFindsMatchOnlyAfterPersist(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, testConfig())
		a := h.app
		gm, err := gmlookup.New(gmlookup.Config{Reader: a.store, PerHour: 600, Now: a.clock.Now})
		if err != nil {
			t.Fatal(err)
		}
		seats := h.joinAll("A", "B", "C", "D")
		player, matchID := seats[0].login.GetPlayerId(), seats[0].join.GetMatchId()
		get := func(target string) (int, map[string]any) {
			rec := httptest.NewRecorder()
			gm.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			return rec.Code, body
		}
		if code, body := get(gmlookup.ListPath + "?player=" + player); code != http.StatusOK || len(body["matches"].([]any)) != 0 {
			t.Errorf("配對好、還沒打完的局不在清單：%d %v", code, body)
		}
		if code, _ := get(gmlookup.ListPath + "/" + matchID + "?player=" + player); code != http.StatusNotFound {
			t.Errorf("還沒落庫的局明細要 404，得 %d", code)
		}
		h.playAll(seats, botai.Default)
		synctest.Wait()
		code, body := get(gmlookup.ListPath + "?player=" + player)
		rows, _ := body["matches"].([]any)
		if code != http.StatusOK || len(rows) != 1 || rows[0].(map[string]any)["match"] != matchID {
			t.Fatalf("落庫之後查得到：%d %v", code, body)
		}
		code, body = get(gmlookup.ListPath + "/" + matchID + "?player=" + player)
		sets, _ := body["settlements"].([]any)
		refs, _ := body["refunds"].([]any)
		if code != http.StatusOK || len(sets)+len(refs) != int(seats[0].stats.Accepted) || body["seat"] != float64(seats[0].join.GetSeat()) {
			t.Errorf("明細要是這個座位被接受的每一發（%d 發），得 %d 筆結算、%d 筆退款，座位 %v", seats[0].stats.Accepted, len(sets), len(refs), body["seat"])
		}
	})
}

// index 是第一則訊息為 msg 的日誌的位置；沒有回 -1。
func (l *logRecords) index(msg string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, r := range l.recs {
		if r.Message == msg {
			return i
		}
	}
	return -1
}
