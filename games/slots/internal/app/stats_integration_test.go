//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"io"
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

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

var (
	l3OpsKey      = strings.Repeat("o", 32)
	l3OldOpsKey   = strings.Repeat("p", 32)
	l3DrillKey    = strings.Repeat("d", 32)
	l3OldDrillKey = strings.Repeat("e", 32)
)

// statsServer 起完整的伺服器，但不開統計監聽（startWithoutStatsLink）：公開埠掛在 /slots/ 前綴底下；
// 統計直接呼叫背後的查詢（不經 svclink，不受營運後台範圍的限制）。統計監聽本身的測試另外起（TestStatsLink…）。
type statsServer struct {
	public string // 公開埠的服務根（含前綴）
	app    *App
}

func startWithoutStatsLink(t *testing.T) *statsServer {
	t.Helper()
	return startStatsIn(t, "")
}

// startStatsIn 同 startWithoutStatsLink，部署環境是 stage（空字串當正式環境，engine.md §3.2）。
func startStatsIn(t *testing.T, stage string) *statsServer {
	t.Helper()
	cfg := config.Config{
		JWTSecret: []byte(l3Secret), GuestPerMin: 1000, ShutdownTimeout: 5 * time.Second, Build: "l3-build", Conn: looseConn,
		DrillKeys: [][]byte{[]byte(l3DrillKey), []byte(l3OldDrillKey)}, Stage: stage,
	}
	a, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/slots/", http.StripPrefix("/slots", a.Handler()))
	pub := httptest.NewServer(mux)
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		pub.Close()
	})
	return &statsServer{public: pub.URL + "/slots", app: a}
}

// call 送一個統計請求（protobuf），回傳狀態碼與本文。
func call(t *testing.T, url, auth string, m proto.Message) (int, []byte) {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, body
}

// 驗收 S1：公開埠沒有統計端點（含用戶端回報），不管什麼方法都 404。
func TestStatsEndpointsAreNotOnThePublicPort(t *testing.T) {
	s := startWithoutStatsLink(t)
	for _, p := range []string{opsmetrics.DescribePath, opsmetrics.StatsPath, "/arcadeops/v1/client-reports"} {
		if code, _ := call(t, s.public+p, "Bearer "+l3OpsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
			t.Errorf("公開埠 POST %s：%d，要 404", p, code)
		}
		res, err := http.Get(s.public + p) //nolint:noctx // 測試
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("公開埠 GET %s：%d，要 404", p, res.StatusCode)
		}
	}
	if s.app.StatsLinkOpen() {
		t.Error("沒有 MR_STATS_PORT，統計監聽不該組起來")
	}
}

// 驗收 S9：Describe 的部署版本是設定給的，理論 RTP 就是款式資料的，在這個部署環境開放的每一款的每一個版本都在、都有變異數；
// 沒開放的款式不在（engine.md §3.2）。
func TestDescribeMatchesTitleData(t *testing.T) {
	for _, stage := range []string{engine.StageProd, engine.StageNext} {
		describeMatches(t, stage)
	}
}

func describeMatches(t *testing.T, stage string) {
	t.Helper()
	s := startStatsIn(t, stage)
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	all, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := all.OpenIn(stage)
	if err != nil {
		t.Fatal(err)
	}
	d := s.app.StatsBackend().Describe()
	if d.GetBuildVersion() != "l3-build" || d.GetGameId() != "slots" {
		t.Fatalf("Describe：%v", d)
	}
	n := 0
	for _, title := range cat.Titles() {
		for _, v := range title.Versions {
			want, _ := v.RTP.Float64()
			var found *ops.TheoreticalRtp
			for _, r := range d.GetTheoreticalRtps() {
				if r.GetBetType() == title.Model.ID && r.GetRtpVersion() == v.ID {
					found = r
				}
			}
			if found == nil || found.GetRtp() != want || found.PayoutVariancePerUnit == nil {
				t.Fatalf("%s：%s %s 的理論 RTP：%v（款式資料 %v）", stage, title.Model.ID, v.ID, found, want)
			}
			n++
		}
	}
	if len(d.GetTheoreticalRtps()) != n {
		t.Fatalf("%s：理論 RTP 有 %d 筆，開放的款式有 %d 個版本", stage, len(d.GetTheoreticalRtps()), n)
	}
}

// query 查 [from, to) 的 BUCKET_ALL；範圍往外對齊到分鐘。
func query(t *testing.T, s *statsServer, from, to time.Time, f *ops.DimensionFilter) *ops.QueryStatsResponse {
	t.Helper()
	req := &ops.QueryStatsRequest{
		InterfaceVersion: 1, Bucket: ops.Bucket_BUCKET_ALL, Filter: f,
		FromUnixMs: from.Truncate(time.Minute).UnixMilli(), ToUnixMs: to.Truncate(time.Minute).Add(time.Minute).UnixMilli(),
	}
	res, err := s.app.StatsBackend().Query(t.Context(), req, opsmetrics.Exclusion{})
	if err != nil {
		t.Fatalf("QueryStats：%v", err)
	}
	return res
}

type tally struct{ wager, payout, ledgerWager, ledgerPayout, refund, ledgerRefund int64 }

func totals(res *ops.QueryStatsResponse) (tally, uint64, uint64) {
	var out tally
	var settlements, dups uint64
	for _, r := range res.GetEconomyRows() {
		out.wager += r.GetValues().GetWagerTotal()
		out.payout += r.GetValues().GetPayoutTotal()
		out.refund += r.GetValues().GetRefundTotal()
		settlements += r.GetValues().GetSettlements()
	}
	for _, r := range res.GetOperationsRows() {
		out.ledgerWager += r.GetValues().GetLedgerWagerTotal()
		out.ledgerPayout += r.GetValues().GetLedgerPayoutTotal()
		out.ledgerRefund += r.GetValues().GetLedgerRefundTotal()
		dups += r.GetValues().GetDuplicateSettlements()
	}
	return out, settlements, dups
}

// 驗收 S8（07 F2）、S7：bot 以演練登入轉 N 局，自己記的押注與派彩總額，等於統計依（BOT, 演練, 族群, BUCKET_ALL）查到的，逐位相等；
// 同時有別的演練、同族群跨演練的 bot 與真人在玩，過濾接錯就對不上。帳本那一側也相等、沒有重複結算。演練憑證錯就登入不了。
func TestBotTotalsMatchTheStats(t *testing.T) {
	s := startWithoutStatsLink(t)
	from := time.Now()
	type player struct {
		drill  *botclient.Drill
		rounds int
	}
	// 每位最多 8 局：一條連線每秒 10 則、最多連發 20 則（wsconn），bot 不等間隔，一局是轉與確認兩則。
	var players []player
	for range 2 {
		players = append(players,
			player{&botclient.Drill{Key: l3DrillKey, ID: "d1", Cohort: "a"}, 8},
			player{&botclient.Drill{Key: l3OldDrillKey, ID: "d1", Cohort: "a"}, 7}, // 上一把演練憑證也收
			player{&botclient.Drill{Key: l3DrillKey, ID: "d1", Cohort: "b"}, 6},
			player{&botclient.Drill{Key: l3DrillKey, ID: "d2", Cohort: "a"}, 5},
			player{nil, 4}, // 訪客（真人）
		)
	}
	got := map[string]botclient.Result{}
	for i, p := range players {
		r, err := (&botclient.Client{Base: s.public}).Play(t.Context(), botclient.Options{
			Title: title, Rounds: p.rounds, LineBet: 2, ClientSeed: "f2-" + string(rune('a'+i)), Drill: p.drill,
		})
		if err != nil {
			t.Fatalf("第 %d 個玩家：%v", i, err)
		}
		k := "human"
		if p.drill != nil {
			k = p.drill.ID + "/" + p.drill.Cohort
		}
		acc := got[k]
		acc.Rounds, acc.Wagered, acc.Won = acc.Rounds+r.Rounds, acc.Wagered+r.Wagered, acc.Won+r.Won
		got[k] = acc
	}
	to := time.Now()
	// 驗收 c-slots-complete-until C8：組起來的伺服器（局的時刻取自統計紀錄）轉完之後，界線不是 0、不晚於現在。
	if cu := query(t, s, from, to, nil).GetCompleteUntilUnixMs(); cu <= 0 || cu > time.Now().UnixMilli() {
		t.Errorf("bot 轉完之後要有非 0、不晚於現在的完整界線，得 %d", cu)
	}
	sum := func(keys ...string) botclient.Result {
		var out botclient.Result
		for _, k := range keys {
			out.Rounds, out.Wagered, out.Won = out.Rounds+got[k].Rounds, out.Wagered+got[k].Wagered, out.Won+got[k].Won
		}
		return out
	}
	str := proto.String
	for _, c := range []struct {
		name   string
		filter *ops.DimensionFilter
		want   botclient.Result
	}{
		{"F2：演練 d1、族群 a", &ops.DimensionFilter{PlayerKind: ops.PlayerKind_PLAYER_KIND_BOT, DrillId: str("d1"), BotCohort: str("a")}, sum("d1/a")},
		{"真人", &ops.DimensionFilter{PlayerKind: ops.PlayerKind_PLAYER_KIND_HUMAN}, sum("human")},
		{"演練 d1", &ops.DimensionFilter{DrillId: str("d1")}, sum("d1/a", "d1/b")},
		{"族群 a（跨演練）", &ops.DimensionFilter{BotCohort: str("a")}, sum("d1/a", "d2/a")},
		{"補位 bot（老虎機沒有）", &ops.DimensionFilter{PlayerKind: ops.PlayerKind_PLAYER_KIND_BOT, BotCohort: str("fill")}, botclient.Result{}},
		{"全部", nil, sum("d1/a", "d1/b", "d2/a", "human")},
	} {
		tl, settlements, dups := totals(query(t, s, from, to, c.filter))
		want := tally{wager: c.want.Wagered, payout: c.want.Won, ledgerWager: c.want.Wagered, ledgerPayout: c.want.Won}
		if tl != want || settlements != uint64(c.want.Rounds) || dups != 0 {
			t.Errorf("%s：統計 %+v（%d 局、重複 %d），bot 端 %+v（%d 局）", c.name, tl, settlements, dups, want, c.want.Rounds)
		}
	}

	_, err := (&botclient.Client{Base: s.public}).Play(t.Context(), botclient.Options{
		Title: title, Rounds: 1, LineBet: 2, ClientSeed: "f2-bad", Drill: &botclient.Drill{Key: strings.Repeat("x", 32), ID: "d1", Cohort: "a"},
	})
	if !errors.Is(err, botclient.ErrLogin) {
		t.Fatalf("演練憑證錯要登入失敗，得 %v", err)
	}
}

const (
	linkProject    = "arcade-test"
	linkSelf       = svclink.Identity("slots." + linkProject + ".internal")
	linkBackoffice = svclink.Identity("backoffice." + linkProject + ".internal")
)

// fixedClock 的 Now 是測試 CA 的固定時刻（憑證的有效期照它算）；計時器照真的走。
type fixedClock struct{ clock.Real }

func (fixedClock) Now() time.Time { return svclinktest.Now() }

func loopbackEdge(netip.Prefix) (netip.Addr, error) { return netip.MustParseAddr("127.0.0.1"), nil }

// linkConfig 是預備站接上這款時的統計設定：憑據寫進暫存檔（部署是 /run/secrets/svc），edge 網段換成本機。
func linkConfig(t *testing.T, ca *svclinktest.CA, port uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, ca.PEM(t, linkSelf, svclink.RoleServer), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Config{
		JWTSecret: []byte(l3Secret), GuestPerMin: 10, ShutdownTimeout: 5 * time.Second, Build: "sha-1a2b3c4", Conn: looseConn,
		StatsPort: port, EdgeNet: netip.MustParsePrefix("127.0.0.0/24"), Project: linkProject, Slot: "a", SvcBundle: path,
		OpsKeys: [][]byte{[]byte(l3OpsKey), []byte(l3OldOpsKey)},
	}
}

// linkPost 以 caller 的用戶端憑據（ca 簽的）呼叫 ap 上的統計監聽。
func linkPost(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort, path, key string, req proto.Message) (*svclink.Response, error) {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-slots-a"}, Port: ap.Port(),
		Now: svclinktest.Now, Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{"Content-Type": {"application/x-protobuf"}}
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
	}
	return cl.Do(t.Context(), svclink.Request{Method: http.MethodPost, Path: path, Header: h, Body: body})
}

// linkJournal 記兩局：演練 d1／族群 a 的 bot 一局、真人一局，都在 at。
func linkJournal(t *testing.T, at time.Time) *opsstats.Journal {
	t.Helper()
	bot, err := drill.NewPlayer("d1", "a")
	if err != nil {
		t.Fatal(err)
	}
	j := opsstats.NewJournal("l3", 0, svclinktest.Now)
	for i, player := range []string{bot, "6f1c2a3b-0000-4000-8000-000000000001"} {
		id := "00000000-0000-4000-8000-00000000000" + string(rune('1'+i))
		r := &settle.Round{ID: id, Title: title, Version: settle.Version{ID: "rtp96"}, TotalBet: 20, At: at}
		j.Record(player, r, []settle.Entry{{From: "player/" + player, To: "house/" + title, Amount: 20, Round: id, At: at}})
	}
	return j
}

// botQuery 是營運後台範圍允許的形狀：只看 bot、依演練分組，at 所在的那一分鐘。
func botQuery(at time.Time) *ops.QueryStatsRequest {
	from := at.Truncate(time.Minute)
	return &ops.QueryStatsRequest{
		InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from.UnixMilli(), ToUnixMs: from.Add(time.Minute).UnixMilli(),
		Bucket: ops.Bucket_BUCKET_ALL, GroupBy: []ops.Dimension{ops.Dimension_DIMENSION_DRILL_ID},
		Filter: &ops.DimensionFilter{PlayerKind: ops.PlayerKind_PLAYER_KIND_BOT},
	}
}

func wantStatus(t *testing.T, name string, res *svclink.Response, err error, status int, code ops.ErrorCode) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s：請求沒有送到：%v", name, err)
	}
	var e ops.Error
	if res.Status != status || proto.Unmarshal(res.Body, &e) != nil || e.GetCode() != code {
		t.Errorf("%s：要 %d %s，得 %d %v", name, status, code, res.Status, e.GetCode())
	}
}

// 驗收 c-slots-ops-svclink S1、S3：統計監聽是 newStatsLink 組的 svclink 監聽＋opsmetrics 外殼。營運後台身分、範圍內的查詢通過，
// 查到的是演練 bot 那一局；不帶 player_kind = BOT 是 403、沒有金鑰或金鑰錯是 401、上一把金鑰也收；
// 別的身分（GM）、別的專案與別把 CA 簽的營運後台憑證握手就失敗，請求沒有送到。
func TestStatsLink(t *testing.T) {
	ca := svclinktest.NewCA(t)
	at := svclinktest.Now()
	cfg := linkConfig(t, ca, 9100)
	svc := opsstats.NewService(linkJournal(t, at), "l3", at, nil)
	srv, err := newStatsLink(cfg, svc, netip.MustParseAddrPort("127.0.0.1:0"), svclinktest.Now, slog.New(slog.DiscardHandler))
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

	for _, key := range []string{l3OpsKey, l3OldOpsKey} {
		res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, key, &ops.DescribeRequest{InterfaceVersion: opsstats.InterfaceVersion})
		var desc ops.DescribeResponse
		if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &desc) != nil || desc.GetGameId() != opsstats.GameID {
			t.Fatalf("金鑰 %q…：Describe 應拿到老虎機的自述：%v %v", key[:2], res, err)
		}
	}
	res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, l3OpsKey, botQuery(at))
	var stats ops.QueryStatsResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &stats) != nil {
		t.Fatalf("範圍內的查詢應該通過：%v %v", res, err)
	}
	rows := stats.GetEconomyRows()
	if len(rows) != 1 || rows[0].GetDimensions().GetDrillId() != "d1" || rows[0].GetValues().GetSettlements() != 1 {
		t.Errorf("營運後台只看得到演練 d1 的那一局：%v", rows)
	}

	noBot := botQuery(at)
	noBot.Filter = nil
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, l3OpsKey, noBot)
	wantStatus(t, "不帶 player_kind = BOT", res, err, http.StatusForbidden, ops.ErrorCode_ERROR_CODE_FORBIDDEN)
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, "", botQuery(at))
	wantStatus(t, "沒有金鑰", res, err, http.StatusUnauthorized, ops.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, l3OpsKey+"x", botQuery(at))
	wantStatus(t, "金鑰錯", res, err, http.StatusUnauthorized, ops.ErrorCode_ERROR_CODE_UNAUTHENTICATED)

	for name, c := range map[string]struct {
		ca     *svclinktest.CA
		caller svclink.Identity
	}{
		"GM 的身分":         {ca, svclink.Identity("gm." + linkProject + ".internal")},
		"別的專案的營運後台":      {ca, svclink.Identity("backoffice.other.internal")},
		"別把 CA 簽的營運後台憑證": {svclinktest.NewCA(t), linkBackoffice},
	} {
		if _, err := linkPost(t, c.ca, c.caller, ap, opsmetrics.StatsPath, l3OpsKey, botQuery(at)); !errors.Is(err, svclink.ErrNotDelivered) && !errors.Is(err, svclink.ErrMaybeDelivered) {
			t.Errorf("%s：握手應該失敗，得 %v", name, err)
		}
	}
}

// 驗收 c-slots-ops-svclink S1：給了 MR_STATS_PORT，Serve 開起統計監聽（綁在 edge 網段裡自己的位址），營運後台查得到，
// Describe 的部署版本是啟動時給的那個；關機時一起關。
func TestServeOpensStatsLink(t *testing.T) {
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
	a, err := New(linkConfig(t, ca, port), logger, fixedClock{}, WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	if !a.StatsLinkOpen() {
		t.Fatal("給了 MR_STATS_PORT，統計監聽應該組起來")
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, listen()) }()
	select {
	case <-started:
	case serveErr := <-done:
		t.Fatalf("Serve 沒有啟動：%v", serveErr)
	}
	ap := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port)
	res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, l3OpsKey, &ops.DescribeRequest{InterfaceVersion: opsstats.InterfaceVersion})
	var desc ops.DescribeResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &desc) != nil {
		t.Fatalf("Serve 開的統計監聽應該查得到：%v %v", res, err)
	}
	if desc.GetBuildVersion() != "sha-1a2b3c4" {
		t.Errorf("Describe 的部署版本要是啟動時給的（MR_BUILD_VERSION），得 %q", desc.GetBuildVersion())
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
	if _, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, l3OpsKey, &ops.DescribeRequest{}); !errors.Is(err, svclink.ErrNotDelivered) {
		t.Errorf("關機之後統計監聽應該關了，得 %v", err)
	}
}

// 驗收 c-slots-ops-svclink S1：統計監聽組不起來就不啟動（不帶著打不通的統計跑）：憑據檔讀不到、憑據是別款的、找不到 edge 網段的位址。
func TestStatsLinkFailsFast(t *testing.T) {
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
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := linkConfig(t, ca, 9100)
			tt.mod(&cfg)
			if a, err := New(cfg, slog.New(slog.DiscardHandler), fixedClock{}, WithEdgeLookup(tt.edge)); err == nil {
				_ = a.Shutdown(context.Background())
				t.Fatal("應該啟動失敗")
			}
		})
	}
}

// onMessage 在記到指定訊息時關掉 ch（只關一次）；其他照 next。
type onMessage struct {
	slog.Handler
	msg string
	ch  chan struct{}
}

func (h onMessage) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == h.msg {
		close(h.ch)
	}
	return h.Handler.Handle(ctx, r) //nolint:wrapcheck // 測試用的日誌轉接
}

func (h onMessage) Enabled(context.Context, slog.Level) bool { return true }
