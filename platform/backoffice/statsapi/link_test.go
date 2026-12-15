package statsapi_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	gameID     = svclink.Identity("slots.arcade-next.internal")
	backoffice = svclink.Identity("backoffice.arcade-next.internal")
	minuteMs   = int64(60_000)
)

var opsKey = strings.Repeat("k", opsmetrics.MinKeyBytes)

// listen 把替身掛在真的 svclink 監聽（backoffice 範圍）＋opsmetrics 外殼上，回傳監聽的位址。
func listen(t *testing.T, ca *svclinktest.CA, f *statsfake.Fake, self svclink.Identity) netip.AddrPort {
	t.Helper()
	ap, _ := listenAt(t, ca, f, self, "a")
	return ap
}

// listenAt 同 listen，位子由呼叫端給，另外回傳監聽（取它的開機編號）。
func listenAt(t *testing.T, ca *svclinktest.CA, f *statsfake.Fake, self svclink.Identity, slot string) (netip.AddrPort, *svclink.Server) {
	t.Helper()
	keys, err := opsmetrics.NewKeys([]byte(opsKey))
	if err != nil {
		t.Fatal(err)
	}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, self, svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: netip.MustParsePrefix("127.0.0.0/24"),
		Caller: backoffice, Scope: svclink.ScopeBackoffice(), Slot: slot, PerSource: 8, Now: svclinktest.Now,
	}, opsmetrics.NewShell(f.Backend(), slog.New(slog.DiscardHandler)).Routes(keys)...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return netip.MustParseAddrPort(addr.String()), s
}

func dial(t *testing.T, ca *svclinktest.CA, ap netip.AddrPort, key string) *statsapi.LinkClient {
	t.Helper()
	link, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, backoffice, svclink.RoleClient), Server: gameID, Hosts: []string{"arcade-next-slots-a"}, Port: ap.Port(), Now: svclinktest.Now,
		Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) { return []netip.AddrPort{ap}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return statsapi.NewLinkClient(link, key)
}

func drillQuery() *opsv1.QueryStatsRequest {
	return &opsv1.QueryStatsRequest{
		InterfaceVersion: statsapi.InterfaceVersion, FromUnixMs: 0, ToUnixMs: 60 * minuteMs, Bucket: opsv1.Bucket_BUCKET_ALL,
		GroupBy: []opsv1.Dimension{opsv1.Dimension_DIMENSION_DRILL_ID},
		Filter:  &opsv1.DimensionFilter{PlayerKind: opsv1.PlayerKind_PLAYER_KIND_BOT},
	}
}

func fake() *statsfake.Fake {
	f := statsfake.New(&opsv1.DescribeResponse{GameId: "slots", DisplayName: "老虎機", InterfaceVersion: statsapi.InterfaceVersion})
	f.SetCompleteUntil(30 * minuteMs)
	bot := func(drill string, wager int64) statsfake.Record {
		return statsfake.Record{
			AtUnixMs: minuteMs,
			Dims:     &opsv1.Dimensions{PlayerKind: opsv1.PlayerKind_PLAYER_KIND_BOT, DrillId: drill, BuildVersion: "v1", RtpVersion: "r1", BetType: "base"},
			Econ:     &opsv1.EconomyValues{WagerTotal: wager, PayoutTotal: wager, Settlements: 1},
		}
	}
	f.Add(bot("d1", 100), bot("", 7)) // 第二筆是補位 bot：backoffice 範圍要排除
	return f
}

// 驗收 BR1：營運後台經真的 svclink 監聽與 opsmetrics 外殼呼叫遊戲。回應照解；
// 錯誤照狀態碼與 arcadeops.v1.Error 解成 *statsapi.Error，介面版本不符判得出來。
func TestLinkClientOverShell(t *testing.T) {
	t.Parallel()
	ca := svclinktest.NewCA(t)
	f := fake()
	ap := listen(t, ca, f, gameID)
	cl := dial(t, ca, ap, opsKey)
	ctx := t.Context()

	desc, err := cl.Describe(ctx, &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion})
	if err != nil || desc.GetDisplayName() != "老虎機" {
		t.Fatalf("Describe 應該拿到遊戲的自述，得到 %v %v", desc, err)
	}
	res, err := cl.QueryStats(ctx, drillQuery())
	if err != nil {
		t.Fatalf("演練的查詢應該成功：%v", err)
	}
	if n := len(res.GetEconomyRows()); n != 1 || res.GetEconomyRows()[0].GetDimensions().GetDrillId() != "d1" || res.GetEconomyRows()[0].GetValues().GetWagerTotal() != 100 {
		t.Errorf("只該有演練 d1 一列、押注 100（補位 bot 排除），得到 %d 列：%v", n, res.GetEconomyRows())
	}
	if res.GetCompleteUntilUnixMs() != 30*minuteMs {
		t.Errorf("完整界線要照遊戲回的，得到 %d", res.GetCompleteUntilUnixMs())
	}

	wantErr := func(name string, err error, status int, code opsv1.ErrorCode) {
		t.Helper()
		var e *statsapi.Error
		if !errors.As(err, &e) || e.HTTPStatus != status || e.Code != code {
			t.Errorf("%s：應該是 %d %s，得到 %v", name, status, code, err)
		}
	}
	_, err = dial(t, ca, ap, strings.Repeat("x", opsmetrics.MinKeyBytes)).QueryStats(ctx, drillQuery())
	wantErr("金鑰不對", err, http.StatusUnauthorized, opsv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED)

	noFilter := drillQuery()
	noFilter.Filter = nil
	_, err = cl.QueryStats(ctx, noFilter)
	wantErr("範圍外的查詢", err, http.StatusForbidden, opsv1.ErrorCode_ERROR_CODE_FORBIDDEN)

	v2 := drillQuery()
	v2.InterfaceVersion = 2
	_, err = cl.QueryStats(ctx, v2)
	if !statsapi.IsVersionMismatch(err) {
		t.Errorf("不支援的介面版本應該判成版本不符，得到 %v", err)
	}

	f.FailWhen(func(int, *opsv1.QueryStatsRequest) error {
		return &statsapi.Error{HTTPStatus: http.StatusServiceUnavailable, Code: opsv1.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "忙"}
	})
	_, err = cl.QueryStats(ctx, drillQuery())
	wantErr("遊戲暫時無法查詢", err, http.StatusServiceUnavailable, opsv1.ErrorCode_ERROR_CODE_UNAVAILABLE)
}

// 驗收 BR1：只認那一款的固定身分。名稱解析到別款（同一把 CA 簽的別的遊戲）時不送出請求。
func TestLinkClientRejectsOtherGame(t *testing.T) {
	t.Parallel()
	ca := svclinktest.NewCA(t)
	ap := listen(t, ca, fake(), "baccarat.arcade-next.internal")
	_, err := dial(t, ca, ap, opsKey).QueryStats(t.Context(), drillQuery())
	if !errors.Is(err, svclink.ErrNotDelivered) {
		t.Fatalf("對方出示的身分不是老虎機，應該沒送到，得到 %v", err)
	}
	var e *statsapi.Error
	if errors.As(err, &e) {
		t.Errorf("沒送到不是遊戲回的錯誤，不該解成狀態碼：%v", e)
	}
}

// 驗收 BR9：用戶端把每個回應的位子與開機編號交給要的呼叫端（記憶體儲存的遊戲靠它分出是哪一次啟動，SPEC §4）；
// 遊戲回錯誤時也記下；沒要的呼叫照常。
func TestLinkClientReportsOrigin(t *testing.T) {
	t.Parallel()
	ca := svclinktest.NewCA(t)
	ap, srv := listenAt(t, ca, fake(), gameID, "b")
	cl := dial(t, ca, ap, opsKey)

	ctx, o := statsapi.WithOrigin(t.Context())
	if _, err := cl.Describe(ctx, &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion}); err != nil {
		t.Fatal(err)
	}
	if o.Slot != "b" || o.Boot == "" || o.Boot != srv.Target().Boot {
		t.Errorf("回應者應該是位子 b、開機編號 %q，得到 %+v", srv.Target().Boot, *o)
	}

	ctx, o = statsapi.WithOrigin(t.Context())
	noFilter := drillQuery()
	noFilter.Filter = nil
	if _, err := cl.QueryStats(ctx, noFilter); err == nil {
		t.Fatal("範圍外的查詢應該失敗")
	}
	if o.Boot != srv.Target().Boot {
		t.Errorf("遊戲回錯誤時也要記下回應者，得到 %+v", *o)
	}

	if _, err := cl.QueryStats(t.Context(), drillQuery()); err != nil {
		t.Errorf("沒要回應者的呼叫照常：%v", err)
	}
}
