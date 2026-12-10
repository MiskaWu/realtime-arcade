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
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

var opsKey = strings.Repeat("o", 32)

func statsConfig() config.Config {
	return config.Config{
		JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 100, ShutdownTimeout: 40 * time.Second, Conn: looseConn, SeatsPerSource: table.Seats,
		StatsAddr: "127.0.0.1:1", OpsKeys: [][]byte{[]byte(opsKey)},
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

// 驗收 S2：統計埠經真的 Serve 起來，只有兩個端點；公開埠與管理埠沒有這兩個路徑；listener 和設定不一致就不啟動。
func TestStatsRoutes(t *testing.T) {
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
		return ln
	}
	if err := a.Serve(t.Context(), Listeners{Public: listen(), Admin: listen()}); !errors.Is(err, ErrStatsListener) {
		t.Fatalf("設定了統計埠卻沒給 listener：得 %v", err)
	}
	l := Listeners{Public: listen(), Admin: listen(), Stats: listen()}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, l) }()
	c := &http.Client{Timeout: 5 * time.Second}
	url := func(ln net.Listener, path string) string { return "http://" + ln.Addr().String() + path }
	if code, _ := statsPost(t, c, url(l.Stats, opsstats.DescribePath), opsKey, &ops.DescribeRequest{}); code != http.StatusOK {
		t.Fatalf("統計埠的 Describe 得 %d", code)
	}
	if code, _ := statsPost(t, c, url(l.Stats, opsstats.DescribePath), "", &ops.DescribeRequest{}); code != http.StatusUnauthorized {
		t.Fatalf("沒有營運金鑰得 %d，應為 401", code)
	}
	if code, _ := statsPost(t, c, url(l.Stats, "/healthz"), opsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
		t.Fatalf("統計埠的其他路徑得 %d，應為 404", code)
	}
	for _, ln := range []net.Listener{l.Public, l.Admin} {
		for _, path := range []string{opsstats.DescribePath, opsstats.StatsPath} {
			if code, _ := statsPost(t, c, url(ln, path), opsKey, &ops.DescribeRequest{}); code != http.StatusNotFound {
				t.Fatalf("%s 打 %s 得 %d，應為 404", ln.Addr(), path, code)
			}
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("關機：%v", err)
	}

	b, err := New(t.Context(), config.Config{JWTSecret: []byte("l3-integration-secret-0123456789abcdef"), GuestPerMin: 10, ShutdownTimeout: time.Second, Conn: looseConn, SeatsPerSource: table.Seats},
		slog.New(slog.DiscardHandler), clock.Real{}, "l3")
	if err != nil {
		t.Fatal(err)
	}
	if b.StatsHandler() != nil {
		t.Fatal("沒設定營運金鑰時沒有統計埠")
	}
	if err := b.Serve(t.Context(), Listeners{Public: listen(), Admin: listen(), Stats: listen()}); !errors.Is(err, ErrStatsListener) {
		t.Fatalf("沒設定統計埠卻給了 listener：得 %v", err)
	}
}

// 驗收 S1：設定只收 IP 字面值或 localhost，但作業系統實際綁到的位址才算數。管理埠或統計埠實際綁在所有介面或公網位址，
// 就在開始服務之前拒絕（lessons L-805）。「0」這類縮寫由設定檢查擋（TestStatsConfig），真的綁所有介面會隨解析器與防火牆而異，這裡用回報指定位址的 listener 模擬。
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
		&net.UnixAddr{Name: "/tmp/stats.sock", Net: "unix"},
	}
	for _, wide := range wides {
		for _, port := range []string{"管理埠", "統計埠"} {
			l := Listeners{Public: listen(), Admin: listen(), Stats: listen()}
			if port == "管理埠" {
				l.Admin = addrListener{l.Admin, wide}
			} else {
				l.Stats = addrListener{l.Stats, wide}
			}
			if err := a.Serve(t.Context(), l); !errors.Is(err, ErrBindAddr) {
				t.Fatalf("%s實際綁在 %s，要拒絕啟動，得 %v", port, wide, err)
			}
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
		body, err := proto.Marshal(&ops.QueryStatsRequest{
			InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from.UnixMilli(), ToUnixMs: from.Add(24 * time.Hour).UnixMilli(), Bucket: ops.Bucket_BUCKET_ALL,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, opsstats.StatsPath, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set("Authorization", "Bearer "+opsKey)
		w := httptest.NewRecorder()
		a.StatsHandler().ServeHTTP(w, req)
		var res ops.QueryStatsResponse
		if w.Code != http.StatusOK || proto.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("統計查詢：%d %s", w.Code, w.Body.String())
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
