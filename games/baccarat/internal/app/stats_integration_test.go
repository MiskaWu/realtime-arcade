//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/opsstats"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var opsKey = strings.Repeat("o", 32) // 明顯是假的值，秘密掃描不會當成金鑰

// statsConfig 開了統計（MR_STATS_PORT）：New 只建統計紀錄與查詢，憑據、edge 網段在 Serve 開監聽時才讀（linkConfig 補上）。
func statsConfig() config.Config {
	return config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 100, ShutdownTimeout: 40 * time.Second, Conn: looseConn,
		StatsPort: 9100, OpsKeys: [][]byte{[]byte(opsKey)},
	}
}

func statsPost(t *testing.T, c *http.Client, url, auth string, m proto.Message) (int, []byte) {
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
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var body bytes.Buffer
	if _, err := body.ReadFrom(res.Body); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, body.Bytes()
}

// 驗收 B1：沒有 MR_STATS_PORT 時不開統計監聽、不建統計紀錄，Serve 照常啟動與關機。
func TestStatsListenerIsOptional(t *testing.T) {
	started := make(chan struct{})
	a, err := New(t.Context(), config.Config{JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: 5 * time.Second, Conn: looseConn},
		slog.New(onMessage{slog.DiscardHandler, "伺服器啟動", started}), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	if a.StatsBackend() != nil {
		t.Fatal("沒給 MR_STATS_PORT 時統計不開")
	}
	var lc net.ListenConfig
	l := Listeners{}
	for _, p := range []*net.Listener{&l.Public, &l.Admin} {
		if *p, err = lc.Listen(t.Context(), "tcp4", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, l) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("Serve 沒有啟動：%v", err)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}
}

// 驗收 S1：設定只收 IP 字面值或 localhost，但作業系統實際綁到的位址才算數。管理埠實際綁在所有介面或公網位址，
// 就在開始服務之前拒絕（lessons L-805）。「0」這類縮寫由設定檢查擋（TestBindAddressGuards），真的綁所有介面會隨解析器與防火牆而異，
// 這裡用回報指定位址的 listener 模擬。統計監聽改由 svclink 綁在 edge 網段裡自己的位址、只收那個網段的來源（ADR-0006）。
func TestServeChecksBoundAddrs(t *testing.T) {
	a, err := New(t.Context(), statsConfig(), slog.New(slog.DiscardHandler), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	listen := func() net.Listener {
		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	wides := []net.Addr{
		&net.TCPAddr{IP: net.IPv6unspecified, Port: 9091},
		&net.TCPAddr{IP: net.IPv4zero, Port: 9091},
		&net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 9091},
		&net.TCPAddr{IP: net.ParseIP("::ffff:8.8.8.8"), Port: 9091},
		&net.UnixAddr{Name: "/tmp/admin.sock", Net: "unix"},
	}
	for _, wide := range wides {
		l := Listeners{Public: listen(), Admin: addrListener{listen(), wide}}
		if err := a.Serve(t.Context(), l); !errors.Is(err, ErrBindAddr) {
			t.Fatalf("管理埠實際綁在 %s，要拒絕啟動，得 %v", wide, err)
		}
	}
}

// addrListener 回報指定的位址：模擬設定檢查放行、實際卻綁到所有介面的情況。
type addrListener struct {
	net.Listener
	addr net.Addr
}

func (l addrListener) Addr() net.Addr { return l.addr }

// 驗收 S13：封閉環境對帳。只有 bot 的牌桌，bot 端記下的押注與派彩等於統計端點不分組的值，帳本那一側也相等、重複 0。
func TestStatsMatchBots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, err := New(t.Context(), statsConfig(), slog.New(slog.DiscardHandler), clock.Real{}, "l3")
		if err != nil {
			t.Fatal(err)
		}
		a.Start(t.Context())
		mux := http.NewServeMux()
		mux.Handle(prefix+"/", http.StripPrefix(prefix, a.Handler()))
		srv := httptest.NewTestServer(t, mux)
		start := time.Now()
		cli := &botclient.Client{Base: srv.URL + prefix, HTTP: srv.Client()}
		var (
			mu            sync.Mutex
			wager, payout int64
			wg            sync.WaitGroup
		)
		areas := []pb.Area{pb.Area_AREA_PLAYER, pb.Area_AREA_BANKER, pb.Area_AREA_TIE, pb.Area_AREA_BANKER, pb.Area_AREA_PLAYER}
		for i, area := range areas {
			wg.Go(func() {
				for n := range 3 {
					res, err := cli.PlayOne(t.Context(), fmt.Sprintf("S13-%d-%d", i, n), area, uint32(20*(i+1)))
					if err != nil {
						t.Errorf("bot %d 第 %d 局：%v", i, n, err)
						return
					}
					mu.Lock()
					wager += int64(res.Amount)
					payout += int64(res.After) - int64(res.Before) + int64(res.Amount) // 拿回的積分（含本金）
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if err := a.Shutdown(context.Background()); err != nil {
			t.Fatalf("關機：%v", err)
		}

		from := start.Truncate(time.Minute).Add(-time.Hour)
		// synctest 裡不能開真的監聽（svclink 的金鑰、範圍與身分由 TestStatsLink 驗），這裡直接呼叫監聽背後的查詢（internal 範圍，不排除）。
		res, err := a.StatsBackend().Query(t.Context(), &ops.QueryStatsRequest{
			InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from.UnixMilli(), ToUnixMs: from.Add(24 * time.Hour).UnixMilli(), Bucket: ops.Bucket_BUCKET_ALL,
		}, opsmetrics.Exclusion{})
		if err != nil {
			t.Fatalf("統計查詢：%v", err)
		}
		if len(res.GetEconomyRows()) != 1 || len(res.GetOperationsRows()) != 1 {
			t.Fatalf("不分組時各一列，得經濟 %d、營運 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()))
		}
		e, o := res.GetEconomyRows()[0].GetValues(), res.GetOperationsRows()[0].GetValues()
		if e.GetWagerTotal() != wager || e.GetPayoutTotal() != payout || e.GetRefundTotal() != 0 || e.GetSettlements() != uint64(3*len(areas)) {
			t.Fatalf("統計端點：押注 %d、派彩 %d、退款 %d、結算 %d；bot 端：押注 %d、派彩 %d、結算 %d",
				e.GetWagerTotal(), e.GetPayoutTotal(), e.GetRefundTotal(), e.GetSettlements(), wager, payout, 3*len(areas))
		}
		if o.GetLedgerWagerTotal() != wager || o.GetLedgerPayoutTotal() != payout || o.GetLedgerRefundTotal() != 0 || o.GetDuplicateSettlements() != 0 || o.GetRounds() == 0 {
			t.Fatalf("帳本那一側：%v；bot 端押注 %d、派彩 %d", o, wager, payout)
		}
	})
}
