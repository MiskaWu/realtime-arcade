//go:build integration

package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	linkProject    = "arcade-test"
	linkSelf       = svclink.Identity("memory-rush." + linkProject + ".internal")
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
	cfg := testConfig()
	cfg.StatsPort, cfg.EdgeNet, cfg.Project, cfg.Slot, cfg.SvcBundle = port, netip.MustParsePrefix("127.0.0.0/24"), linkProject, "a", path
	cfg.OpsKeys = [][]byte{[]byte(l3OpsKey)}
	return cfg
}

// linkPost 以 caller 的用戶端憑據（ca 簽的）呼叫 ap 上的統計監聽。
func linkPost(t *testing.T, ca *svclinktest.CA, caller svclink.Identity, ap netip.AddrPort, path, key string, req proto.Message) (*svclink.Response, error) {
	t.Helper()
	cl, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, caller, svclink.RoleClient), Server: linkSelf, Hosts: []string{linkProject + "-memory-rush-a"}, Port: ap.Port(),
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

// fillBotStore 存一場只有補位 bot 的局：座位 0 開一發、命中沒派彩。
func fillBotStore(t *testing.T) (*store.Memory, time.Time) {
	t.Helper()
	at := time.Date(2026, 12, 10, 4, 0, 10, 0, time.UTC)
	m := &store.Match{ID: "link-test", RulesVersion: 1, StartedAt: at.Add(-90 * time.Second), EndedAt: at.Add(20 * time.Second)}
	for i := range m.Players {
		m.Players[i].Seat = uint8(i)
	}
	ms := at.UnixMilli()
	m.Ops.Ledger = []opsrec.LedgerEntry{
		{Seat: 0, ClientSeq: 1, AtMS: ms, Kind: opsrec.EntryWager, Amount: 2, Build: "l3"},
		{Seat: 0, ClientSeq: 1, AtMS: ms, Kind: opsrec.EntryLose, Amount: 2, Build: "l3"},
	}
	m.Ops.Settlements = []opsrec.Settlement{{Seat: 0, ClientSeq: 1, AtMS: ms, Bet: 2, Target: "ssd", Build: "l3"}}
	s := store.NewMemory()
	if err := s.SaveMatch(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return s, at
}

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

// 驗收 m-ops-svclink S1、S3：統計監聽是 newStatsLink 組的 svclink 監聽＋opsmetrics 外殼。營運後台身分、範圍內的查詢通過，
// 補位 bot 的列排除（演練之外的紀錄不給營運後台）；不帶 player_kind = BOT 是 403、金鑰錯是 401；
// 別的身分（GM）與別把 CA 簽的營運後台憑證握手就失敗，請求沒有送到。
func TestStatsLink(t *testing.T) {
	ca := svclinktest.NewCA(t)
	mem, at := fillBotStore(t)
	cfg := linkConfig(t, ca, 9100)
	srv, err := newStatsLink(cfg, opsstats.NewService(mem, "l3", svclinktest.Now()), netip.MustParseAddrPort("127.0.0.1:0"), svclinktest.Now, discardLogger())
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

	res, err := linkPost(t, ca, linkBackoffice, ap, opsmetrics.DescribePath, l3OpsKey, &ops.DescribeRequest{InterfaceVersion: opsstats.InterfaceVersion})
	var desc ops.DescribeResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &desc) != nil || desc.GetGameId() != opsstats.GameID {
		t.Fatalf("Describe 應拿到搶記憶體的自述：%v %v", res, err)
	}
	res, err = linkPost(t, ca, linkBackoffice, ap, opsmetrics.StatsPath, l3OpsKey, botQuery(at))
	var stats ops.QueryStatsResponse
	if err != nil || res.Status != http.StatusOK || proto.Unmarshal(res.Body, &stats) != nil {
		t.Fatalf("範圍內的查詢應該通過：%v %v", res, err)
	}
	if len(stats.GetEconomyRows()) != 0 || len(stats.GetOperationsRows()) != 0 {
		t.Errorf("補位 bot 沒有演練編號，不得出現在營運後台：%v", &stats)
	}
	if len(stats.GetBuckets()) != 1 {
		t.Errorf("分桶照樣回，得 %v", stats.GetBuckets())
	}
	all, err := opsstats.NewService(mem, "l3", svclinktest.Now()).Query(t.Context(), botQuery(at), opsmetrics.Exclusion{})
	if err != nil || len(all.GetEconomyRows()) != 1 {
		t.Fatalf("不排除時應有補位 bot 一列（證明上面是被排除的）：%v %v", all, err)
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

// 驗收 m-ops-svclink S1、S5：設定給了 MR_STATS_PORT，Serve 開起統計監聽（綁在 edge 網段裡自己的位址），營運後台查得到，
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
	a, err := New(t.Context(), linkConfig(t, ca, port), logger, fixedClock{}, "sha-1a2b3c4", WithEdgeLookup(loopbackEdge))
	if err != nil {
		t.Fatal(err)
	}
	if a.StatsBackend() == nil {
		t.Fatal("給了 MR_STATS_PORT，統計應該開")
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

// 驗收 m-ops-svclink S1：統計監聽組不起來就不啟動（不帶著打不通的統計跑）：憑據檔讀不到、憑據是別款的、找不到 edge 網段的位址。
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
			if a, err := New(t.Context(), cfg, discardLogger(), fixedClock{}, "l3", WithEdgeLookup(tt.edge)); err == nil {
				a.Close()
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
	return h.Handler.Handle(ctx, r)
}

func (h onMessage) Enabled(context.Context, slog.Level) bool { return true }

// closeCountingStore 記下 Close 被呼叫幾次。
type closeCountingStore struct {
	*store.Memory
	closed int
}

func (s *closeCountingStore) Close() { s.closed++ }

// 統計監聽在 Serve 開不起來（埠被占用）：回錯誤，並和 New 失敗時一樣收掉連線池與前端目錄（#190 審查建議）。
func TestServeClosesWhenStatsLinkCannotStart(t *testing.T) {
	ca := svclinktest.NewCA(t)
	var lc net.ListenConfig
	listen := func() net.Listener {
		ln, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln
	}
	taken := listen() // 一直占著：統計監聽綁不上
	defer func() { _ = taken.Close() }()
	port := uint16(taken.Addr().(*net.TCPAddr).Port)
	st := &closeCountingStore{Memory: store.NewMemory()}
	a, err := New(t.Context(), linkConfig(t, ca, port), discardLogger(), fixedClock{}, "l3", WithEdgeLookup(loopbackEdge), WithStore(st))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Serve(t.Context(), listen(), listen()); err == nil {
		t.Fatal("統計監聽的埠被占用時 Serve 應回錯誤")
	}
	if st.closed != 1 {
		t.Errorf("Serve 開不起統計監聽時應收掉儲存一次，得 %d 次", st.closed)
	}
}
