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
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

var (
	l3OpsKey      = strings.Repeat("o", 32)
	l3OldOpsKey   = strings.Repeat("p", 32)
	l3DrillKey    = strings.Repeat("d", 32)
	l3OldDrillKey = strings.Repeat("e", 32)
)

// statsServer 起完整的伺服器：公開埠掛在 /slots/ 前綴底下，統計監聽埠另起一個（和部署時的兩個 listener 相同）。
type statsServer struct {
	public string // 公開埠的服務根（含前綴）
	stats  string // 統計監聽埠的網址
}

func startWithStats(t *testing.T) *statsServer {
	t.Helper()
	cfg := config.Config{
		JWTSecret: []byte(l3Secret), GuestPerMin: 1000, ShutdownTimeout: 5 * time.Second, Build: "l3-build", Conn: looseConn,
		OpsKeys: [][]byte{[]byte(l3OpsKey), []byte(l3OldOpsKey)}, DrillKeys: [][]byte{[]byte(l3DrillKey), []byte(l3OldDrillKey)},
	}
	a, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/slots/", http.StripPrefix("/slots", a.Handler()))
	pub := httptest.NewServer(mux)
	st := httptest.NewServer(a.StatsHandler())
	t.Cleanup(func() {
		if err := a.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		pub.Close()
		st.Close()
	})
	return &statsServer{public: pub.URL + "/slots", stats: st.URL}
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

// 驗收 S1：公開埠沒有統計端點（含用戶端回報，platform/opsmetrics 就緒前），不管什麼方法都 404。
func TestStatsEndpointsAreNotOnThePublicPort(t *testing.T) {
	s := startWithStats(t)
	for _, p := range []string{opsstats.DescribePath, opsstats.StatsPath, "/arcadeops/v1/client-reports"} {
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
}

// 驗收 S1、S9：統計監聽埠沒有金鑰、金鑰錯都是 401 且回應相同；目前與上一把都收；Describe 的理論 RTP 就是款式資料的。
func TestStatsPortNeedsTheOpsKey(t *testing.T) {
	s := startWithStats(t)
	codeA, bodyA := call(t, s.stats+opsstats.DescribePath, "", &ops.DescribeRequest{})
	codeB, bodyB := call(t, s.stats+opsstats.DescribePath, "Bearer "+strings.Repeat("x", 32), &ops.DescribeRequest{})
	if codeA != http.StatusUnauthorized || codeB != http.StatusUnauthorized || !bytes.Equal(bodyA, bodyB) {
		t.Fatalf("沒有金鑰 %d、金鑰錯 %d，要都是 401 且回應相同", codeA, codeB)
	}
	if code, _ := call(t, s.stats+"/arcadeops/v1/client-reports", "Bearer "+l3OpsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
		t.Fatalf("統計監聽埠不收用戶端回報，得 %d", code)
	}
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{l3OpsKey, l3OldOpsKey} {
		code, body := call(t, s.stats+opsstats.DescribePath, "Bearer "+key, &ops.DescribeRequest{})
		var d ops.DescribeResponse
		if code != http.StatusOK || proto.Unmarshal(body, &d) != nil {
			t.Fatalf("金鑰 %q…：%d", key[:2], code)
		}
		if d.GetBuildVersion() != "l3-build" || d.GetGameId() != "slots" {
			t.Fatalf("Describe：%v", &d)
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
					t.Fatalf("%s %s 的理論 RTP：%v（款式資料 %v）", title.Model.ID, v.ID, found, want)
				}
				n++
			}
		}
		if len(d.GetTheoreticalRtps()) != n {
			t.Fatalf("理論 RTP 有 %d 筆，款式資料有 %d 個版本", len(d.GetTheoreticalRtps()), n)
		}
	}
}

// query 查 [from, to) 的 BUCKET_ALL；範圍往外對齊到分鐘。
func query(t *testing.T, s *statsServer, from, to time.Time, f *ops.DimensionFilter) *ops.QueryStatsResponse {
	t.Helper()
	req := &ops.QueryStatsRequest{
		InterfaceVersion: 1, Bucket: ops.Bucket_BUCKET_ALL, Filter: f,
		FromUnixMs: from.Truncate(time.Minute).UnixMilli(), ToUnixMs: to.Truncate(time.Minute).Add(time.Minute).UnixMilli(),
	}
	code, body := call(t, s.stats+opsstats.StatsPath, "Bearer "+l3OpsKey, req)
	var res ops.QueryStatsResponse
	if code != http.StatusOK || proto.Unmarshal(body, &res) != nil {
		t.Fatalf("QueryStats %d", code)
	}
	return &res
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
	s := startWithStats(t)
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

// 伺服器進入點的形狀：統計監聽埠和公開埠是兩個 listener，一起開、一起關；有營運金鑰卻沒給統計 listener 就拒絕啟動。
func TestServeRunsTheStatsListener(t *testing.T) {
	cfg := config.Config{JWTSecret: []byte(l3Secret), GuestPerMin: 10, ShutdownTimeout: 5 * time.Second, Conn: looseConn, OpsKeys: [][]byte{[]byte(l3OpsKey)}}
	a, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	pub, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	st, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, pub, st) }()
	code, _ := call(t, "http://"+st.Addr().String()+opsstats.DescribePath, "Bearer "+l3OpsKey, &ops.DescribeRequest{})
	if code != http.StatusOK {
		t.Fatalf("統計監聽埠 Describe：%d", code)
	}
	if code, _ := call(t, "http://"+pub.Addr().String()+opsstats.DescribePath, "Bearer "+l3OpsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
		t.Fatalf("公開埠 Describe：%d，要 404", code)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}

	b, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	pub2, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pub2.Close() })
	if err := b.Serve(t.Context(), pub2, nil); !errors.Is(err, ErrStatsListener) {
		t.Fatalf("有營運金鑰卻沒給統計 listener，要拒絕啟動，得 %v", err)
	}

	// 雙保險：設定只收 IP 字面值，但作業系統實際綁到的位址才算數；不是本機或私有網段就不啟動（game-rules §17）。
	c, err := New(cfg, slog.New(slog.DiscardHandler), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	for _, wide := range []net.Addr{
		&net.TCPAddr{IP: net.IPv6unspecified, Port: 9100},
		&net.TCPAddr{IP: net.IPv4zero, Port: 9100},
		&net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 9100},
	} {
		pub3, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		st3, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pub3.Close(), st3.Close() })
		ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
		err = c.Serve(ctx, pub3, addrListener{st3, wide})
		stop()
		if !errors.Is(err, ErrStatsAddr) {
			t.Fatalf("統計監聽埠實際綁在 %s，要拒絕啟動，得 %v", wide, err)
		}
	}
}

// addrListener 回報指定的位址：模擬設定檢查放行、實際卻綁到所有介面的情況。
type addrListener struct {
	net.Listener
	addr net.Addr
}

func (l addrListener) Addr() net.Addr { return l.addr }
