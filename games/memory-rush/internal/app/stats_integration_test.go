//go:build integration

package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
	ops "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var l3OpsKey = strings.Repeat("o", 32) // 明顯是假的值，秘密掃描不會當成金鑰

func postStats(t *testing.T, h http.Handler, path, key string, req proto.Message) *httptest.ResponseRecorder {
	t.Helper()
	body, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/x-protobuf")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 驗收 m-arcadeops-stats T1、T10：進程內打完一場（真人 1、補位 bot 3），帶營運金鑰查統計：真人列與 bot 列分開，
// 金額等於這一場落庫的座位總帳，重複結算 0、三個對帳差額 0；同一份紀錄寫進 PostgreSQL 再查，回應逐位元相同。
// 統計端點只在統計監聽（svclink；TestStatsLink 驗金鑰、範圍與身分）：公開埠是 404。
// synctest 裡不能開真的監聽，這裡直接呼叫監聽背後的查詢（internal 範圍，不排除）。
func TestStatsEndToEnd(t *testing.T) {
	rec := &recordingStore{Memory: store.NewMemory()}
	var req *ops.QueryStatsRequest
	var fromMemory []byte
	synctest.Test(t, func(t *testing.T) {
		a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3", WithStore(rec))
		if err != nil {
			t.Fatal(err)
		}
		h := startHarness(t, a)
		s := h.solo("stats")
		if _, err := h.cli.Play(t.Context(), s.join, botclient.Options{Bot: botai.Default, Seed: 1}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // 落庫是非同步的：等落庫器把這一局寫完
		if len(rec.saved) != 1 {
			t.Fatalf("應落庫 1 局，實際 %d", len(rec.saved))
		}
		m := rec.saved[0]
		from := m.StartedAt.Truncate(time.Minute).UnixMilli()
		req = &ops.QueryStatsRequest{
			InterfaceVersion: opsstats.InterfaceVersion, FromUnixMs: from, ToUnixMs: m.EndedAt.Truncate(time.Minute).Add(time.Minute).UnixMilli(),
			Bucket: ops.Bucket_BUCKET_ALL, GroupBy: []ops.Dimension{ops.Dimension_DIMENSION_PLAYER_KIND},
		}
		if w := postStats(t, a.Handler(), opsmetrics.StatsPath, l3OpsKey, req); w.Code != http.StatusNotFound {
			t.Errorf("公開埠的統計端點應是 404，得 %d", w.Code)
		}
		res, err := opsstats.NewService(rec, "l3", time.Now()).Query(t.Context(), req, opsmetrics.Exclusion{})
		if err != nil {
			t.Fatal(err)
		}
		if fromMemory, err = proto.Marshal(res); err != nil {
			t.Fatal(err)
		}
	})

	var res ops.QueryStatsResponse
	if err := proto.Unmarshal(fromMemory, &res); err != nil {
		t.Fatal(err)
	}
	m := rec.saved[0]
	var want [2]struct{ wager, payout int64 } // 0 真人、1 bot：座位總帳（押注已扣掉退款）
	for _, p := range m.Players {
		i := 1
		if p.PlayerID != "" {
			i = 0
		}
		want[i].wager += int64(p.Wagered)
		want[i].payout += int64(p.PaidOut)
	}
	kindIndex := map[ops.PlayerKind]int{ops.PlayerKind_PLAYER_KIND_HUMAN: 0, ops.PlayerKind_PLAYER_KIND_BOT: 1}
	var econ [2]struct{ wager, payout, refund int64 }
	var players [2]uint64
	for _, r := range res.GetEconomyRows() {
		i := kindIndex[r.GetDimensions().GetPlayerKind()]
		v := r.GetValues()
		econ[i].wager += v.GetWagerTotal()
		econ[i].payout += v.GetPayoutTotal()
		econ[i].refund += v.GetRefundTotal()
		players[i] += v.GetDistinctPlayers()
	}
	for i, name := range []string{"真人", "bot"} {
		if econ[i].wager != want[i].wager || econ[i].payout != want[i].payout {
			t.Errorf("%s：統計的押注 %d、派彩 %d，落庫座位總帳是 %d、%d", name, econ[i].wager, econ[i].payout, want[i].wager, want[i].payout)
		}
	}
	if players[0] != 1 || players[1] == 0 || players[1] > 3 {
		t.Errorf("下注玩家數：真人應為 1、bot 1 到 3，得 %v", players)
	}
	if len(res.GetOperationsRows()) != 2 {
		t.Fatalf("營運列應有真人與 bot 兩列：%v", res.GetOperationsRows())
	}
	for _, r := range res.GetOperationsRows() {
		i := kindIndex[r.GetDimensions().GetPlayerKind()]
		v := r.GetValues()
		if v.GetRounds() != 1 || v.GetDuplicateSettlements() != 0 {
			t.Errorf("%v：局數應為 1、重複結算 0，得 %v", r.GetDimensions().GetPlayerKind(), v)
		}
		if v.GetLedgerWagerTotal()-v.GetLedgerRefundTotal() != econ[i].wager || v.GetLedgerPayoutTotal() != econ[i].payout || v.GetLedgerRefundTotal() != econ[i].refund {
			t.Errorf("%v：帳本與結算紀錄對不上：帳本 %v，結算 %+v", r.GetDimensions().GetPlayerKind(), v, econ[i])
		}
	}

	// 同一份紀錄寫進 PostgreSQL，再用同一個查詢讀：回應要和記憶體版一樣。
	pg := storetest.OpenIsolated(t)
	for _, p := range rec.names {
		if err := pg.CreatePlayer(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	if err := pg.SaveMatch(t.Context(), m); err != nil {
		t.Fatalf("營運紀錄寫入 PostgreSQL 失敗：%v", err)
	}
	fromPG, err := opsstats.NewService(pg, "l3", time.Now()).Query(t.Context(), req, opsmetrics.Exclusion{})
	if err != nil {
		t.Fatal(err)
	}
	// 落庫版有完整界線（沒有登記的行程時就是資料庫的現在），記憶體版不提供（0）；其餘逐位元相同。
	if fromPG.GetCompleteUntilUnixMs() == 0 || res.GetCompleteUntilUnixMs() != 0 {
		t.Errorf("完整界線：落庫版應非 0、記憶體版應為 0，得 %d、%d", fromPG.GetCompleteUntilUnixMs(), res.GetCompleteUntilUnixMs())
	}
	fromPG.CompleteUntilUnixMs = 0
	if !proto.Equal(fromPG, &res) {
		t.Errorf("PostgreSQL 與記憶體版的回應不同：\nPG  %v\nmem %v", fromPG, &res)
	}
	if strings.Contains(string(fromMemory), m.ID) {
		t.Error("統計回應裡出現了場次編號")
	}
}

// 驗收 T2：沒有 MR_STATS_PORT 時不開統計監聽、啟動照常。
func TestStatsListenerIsOptional(t *testing.T) {
	a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.StatsBackend() != nil {
		t.Error("沒給 MR_STATS_PORT 時統計監聽不開")
	}
}

// 驗收 T2 的雙保險：設定只收 IP 字面值，但作業系統實際綁到的位址才算數。管理埠實際綁在所有介面或公網位址時
// Serve 不啟動（docs/backend.md §3）。統計監聽改由 svclink 綁在 edge 網段裡自己的位址、只收那個網段的來源（ADR-0006）。
func TestServeChecksBoundAddresses(t *testing.T) {
	var lc net.ListenConfig
	listen := func() net.Listener {
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	wide := []net.Addr{
		&net.TCPAddr{IP: net.IPv6unspecified, Port: 9100},
		&net.TCPAddr{IP: net.IPv4zero, Port: 9100},
		&net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 9100},
		&net.UnixAddr{Name: "admin.sock", Net: "unix"},
	}
	for _, addr := range wide {
		t.Run(addr.String(), func(t *testing.T) {
			a, err := New(t.Context(), testConfig(), discardLogger(), clockReal(), "l3")
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer stop()
			if err := a.Serve(ctx, listen(), addrListener{listen(), addr}); !errors.Is(err, ErrBindAddr) {
				t.Fatalf("管理埠實際綁在 %s，要拒絕啟動，得 %v", addr, err)
			}
		})
	}
}

// addrListener 回報指定的位址：模擬設定檢查放行、實際卻綁到所有介面的情況。
type addrListener struct {
	net.Listener
	addr net.Addr
}

func (l addrListener) Addr() net.Addr { return l.addr }
