//go:build integration

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	linkProject    = "arcade-test"
	linkSelf       = svclink.Identity("baccarat." + linkProject + ".internal")
	linkBackoffice = svclink.Identity("backoffice." + linkProject + ".internal")
)

// fixedClock 的 Now 是測試 CA 的固定時刻（憑證的有效期照它算）；計時器照真的走。
type fixedClock struct{ clock.Real }

func (fixedClock) Now() time.Time { return svclinktest.Now() }

func loopbackEdge(netip.Prefix) (netip.Addr, error) { return netip.MustParseAddr("127.0.0.1"), nil }

// linkConfig 是預備站接上百家樂時的統計設定：憑據寫進暫存檔（部署是 /run/secrets/svc），edge 網段換成本機。
func linkConfig(t *testing.T, ca *svclinktest.CA, port uint16) config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "svc")
	if err := os.WriteFile(path, ca.PEM(t, linkSelf, svclink.RoleServer), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := statsConfig()
	cfg.StatsPort, cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = port, netip.MustParsePrefix("127.0.0.0/24"), linkProject, "a", path
	return cfg
}

// linkPost 以 caller 的用戶端憑據（ca 簽的）呼叫 ap 上的統計監聽。
func linkPost(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort, path, key string, req proto.Message) (*svclink.Response, error) {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-baccarat-a"}, Port: ap.Port(),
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

// fillBots 把每一位玩家都當成補位 bot：是 bot，沒有演練編號；族群各不相同（只為了把列數撐過上限）。
type fillBots struct{}

func (fillBots) Dims(p ledger.PlayerID) opsstats.PlayerDims {
	return opsstats.PlayerDims{Bot: true, Cohort: string(p)}
}

// fillBotCount 比列數上限（10,000）多一：依族群分組時，不先排除就超過上限。
const fillBotCount = 10_001

// fillBotJournal 記一手只有補位 bot 的牌：每位押閒 100，莊贏，輸掉。時刻是測試 CA 的固定時刻。
func fillBotJournal() *opsstats.Journal {
	j := opsstats.NewJournal("l3", 0, svclinktest.Now, fillBots{})
	bets := make([]table.SettledBet, 0, fillBotCount)
	for i := range fillBotCount {
		ref := ledger.Ref{Player: ledger.PlayerID(fmt.Sprintf("fill-%d", i)), Bet: ledger.BetID(fmt.Sprintf("%032x", i+1))}
		j.Posted(ledger.Entry{Ref: ref, Round: "r1", Area: rules.AreaPlayer, Kind: sim.KindBet, Amount: 100})
		j.Accepted("r1", ref.Player, ref.Bet, svclinktest.Now())
		j.Posted(ledger.Entry{Ref: ref, Round: "r1", Area: rules.AreaPlayer, Kind: sim.KindLose})
		bets = append(bets, table.SettledBet{Player: ref.Player, Bet: ref.Bet, Area: rules.AreaPlayer, Stake: 100, Kind: sim.KindLose})
	}
	j.Settled("r1", svclinktest.Now(), bets)
	return j
}

// botQuery 是營運後台的查詢：只看 bot、依演練與族群分組。
func botQuery() *ops.QueryStatsRequest {
	from := svclinktest.Now().Truncate(time.Minute)
	return &ops.QueryStatsRequest{
		InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from.UnixMilli(), ToUnixMs: from.Add(time.Minute).UnixMilli(),
		Bucket: ops.Bucket_BUCKET_ALL, GroupBy: []ops.Dimension{ops.Dimension_DIMENSION_DRILL_ID, ops.Dimension_DIMENSION_BOT_COHORT},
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

// 驗收 B1：統計監聽是 newStatsLink 組的 svclink 監聽＋opsmetrics 外殼。營運後台身分、範圍內的查詢通過，
// 補位 bot 的紀錄在累加與列數上限之前就排除（演練之外的紀錄不給營運後台；外殼事後丟列擋不住列數上限的 400）；不帶 player_kind = BOT 是 403、沒有金鑰或金鑰錯是 401；
// 別的身分（GM、別的專案的營運後台）與別把 CA 簽的營運後台憑證握手就失敗，請求沒有送到。
func TestStatsLink(t *testing.T) {
	ca := svclinktest.NewCA(t)
	svc := opsstats.NewService(fillBotJournal(), "l3", svclinktest.Now())
	srv, err := newStatsLink(linkConfig(t, ca, 9100), svc, netip.MustParseAddrPort("127.0.0.1:0"), svclinktest.Now, slog.New(slog.DiscardHandler))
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

	res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, opsKey, &ops.DescribeRequest{InterfaceVersion: opsstats.InterfaceVersion})
	var desc ops.DescribeResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &desc) != nil || desc.GetGameId() != opsstats.GameID {
		t.Fatalf("Describe 應拿到百家樂的自述：%v %v", res, err)
	}
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, opsKey, botQuery())
	var stats ops.QueryStatsResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &stats) != nil {
		t.Fatalf("範圍內的查詢應該通過：%v %v", res, err)
	}
	if len(stats.GetEconomyRows()) != 0 || len(stats.GetOperationsRows()) != 0 || len(stats.GetBuckets()) != 1 {
		t.Errorf("補位 bot 沒有演練編號，不得出現在營運後台（分桶照樣回）：%v", &stats)
	}
	var tooMany *opsmetrics.Error
	if _, err := svc.Query(t.Context(), botQuery(), opsmetrics.Exclusion{}); !errors.As(err, &tooMany) || tooMany.Code != ops.ErrorCode_ERROR_CODE_TOO_MANY_ROWS {
		t.Fatalf("不排除時補位 bot 的列超過上限（證明上面是先排除的），得 %v", err)
	}

	noBot := botQuery()
	noBot.Filter = nil
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, opsKey, noBot)
	wantStatus(t, "不帶 player_kind = BOT", res, err, http.StatusForbidden, ops.ErrorCode_ERROR_CODE_FORBIDDEN)
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, "", botQuery())
	wantStatus(t, "沒有金鑰", res, err, http.StatusUnauthorized, ops.ErrorCode_ERROR_CODE_UNAUTHENTICATED)
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, opsKey+"x", botQuery())
	wantStatus(t, "金鑰錯", res, err, http.StatusUnauthorized, ops.ErrorCode_ERROR_CODE_UNAUTHENTICATED)

	for name, c := range map[string]struct {
		ca     *svclinktest.CA
		caller svclink.Identity
	}{
		"GM 的身分":         {ca, svclink.Identity("gm." + linkProject + ".internal")},
		"別的專案的營運後台":      {ca, svclink.Identity("backoffice.other.internal")},
		"別把 CA 簽的營運後台憑證": {svclinktest.NewCA(t), linkBackoffice},
	} {
		if _, err := linkPost(t, c.ca, c.caller, ap, opsmetrics.StatsPath, opsKey, botQuery()); !errors.Is(err, svclink.ErrNotDelivered) && !errors.Is(err, svclink.ErrMaybeDelivered) {
			t.Errorf("%s：握手應該失敗，得 %v", name, err)
		}
	}
}

// 驗收 B1、B2：設定給了 MR_STATS_PORT，Serve 開起統計監聽（綁在 edge 網段裡自己的位址），營運後台查得到，
// Describe 的部署版本是啟動時給的那個（MR_BUILD_VERSION）；公開埠與管理埠沒有這兩個路徑；關機時一起關。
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
	a, err := New(t.Context(), linkConfig(t, ca, port), logger, fixedClock{}, "sha-1a2b3c4", WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	if a.StatsBackend() == nil {
		t.Fatal("給了 MR_STATS_PORT，統計應該開")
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
	res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, opsKey, &ops.DescribeRequest{InterfaceVersion: opsstats.InterfaceVersion})
	var desc ops.DescribeResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &desc) != nil {
		t.Fatalf("Serve 開的統計監聽應該查得到：%v %v", res, err)
	}
	if desc.GetBuildVersion() != "sha-1a2b3c4" {
		t.Errorf("Describe 的部署版本要是啟動時給的（MR_BUILD_VERSION），得 %q", desc.GetBuildVersion())
	}
	c := &http.Client{Timeout: 5 * time.Second}
	for _, ln := range []net.Listener{l.Public, l.Admin} {
		for _, path := range []string{opsmetrics.DescribePath, opsmetrics.StatsPath} {
			if code, _ := statsPost(t, c, "http://"+ln.Addr().String()+path, opsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
				t.Errorf("%s 打 %s 得 %d，應為 404", ln.Addr(), path, code)
			}
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
	if _, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, opsKey, &ops.DescribeRequest{}); !errors.Is(err, svclink.ErrNotDelivered) {
		t.Errorf("關機之後統計監聽應該關了，得 %v", err)
	}
}

// 驗收 B1：統計監聽開不起來就不開始服務（不帶著打不通的統計跑）：憑據檔讀不到、憑據是別款的、找不到 edge 網段的位址。
// 憑據與網路介面在 Serve 開監聽時才讀，所以錯在 Serve，而且牌桌沒有開始。
func TestStatsLinkFailsFast(t *testing.T) {
	ca := svclinktest.NewCA(t)
	tests := map[string]struct {
		mod  func(*config.Config)
		edge EdgeLookup
	}{
		"憑據檔讀不到": {func(c *config.Config) { c.SvcBundle = filepath.Join(t.TempDir(), "missing") }, loopbackEdge},
		"憑據是別款的": {func(c *config.Config) {
			path := filepath.Join(t.TempDir(), "svc")
			if err := os.WriteFile(path, ca.PEM(t, "slots."+linkProject+".internal", svclink.RoleServer), 0o600); err != nil {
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
			a, err := New(t.Context(), cfg, slog.New(slog.DiscardHandler), fixedClock{}, "l3", WithEdgeLookup(tt.edge))
			if err != nil {
				t.Fatal(err)
			}
			var lc net.ListenConfig
			l := Listeners{}
			for _, p := range []*net.Listener{&l.Public, &l.Admin} {
				if *p, err = lc.Listen(t.Context(), "tcp4", "127.0.0.1:0"); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = (*p).Close() })
			}
			if err := a.Serve(t.Context(), l); err == nil {
				t.Fatal("應該不開始服務")
			}
			if a.stopTables != nil {
				t.Fatal("牌桌不該開始")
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
	return h.Handler.Handle(ctx, r)
}

func (h onMessage) Enabled(context.Context, slog.Level) bool { return true }
