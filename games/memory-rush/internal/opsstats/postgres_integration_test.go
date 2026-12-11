//go:build integration

package opsstats

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 驗收 T6（L3）與裁決 M-01 第 6 點的兩個例子：在 PostgreSQL 拿掉唯一索引、繞過寫入路徑直接寫重複紀錄。
// 一筆時刻落在場起訖之外（只查那一分鐘也要抓得到），一筆帶不同的部署版本（依版本過濾時歸到第 2 筆的版本）。
// 不重複的部分和記憶體版的回應逐位元相同。
func TestDuplicatesInPostgres(t *testing.T) {
	pg, url := storetest.OpenIsolatedURL(t)
	g := amountGame()
	if err := pg.CreatePlayer(t.Context(), store.Player{ID: g.m.Players[0].PlayerID, Name: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := pg.SaveMatch(t.Context(), g.m); err != nil {
		t.Fatal(err)
	}
	mem := storeOf(t, amountGame())
	if a, b := query(t, pg, both(minutes, groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_BET_TYPE))),
		query(t, mem, both(minutes, groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_BET_TYPE))); !equalRows(a, b) {
		t.Fatalf("PostgreSQL 與記憶體版的回應不同：\nPG  %v\nmem %v", a, b)
	}

	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(t.Context())) }()
	const insert = "INSERT INTO mr_settlements (match_id, seat, client_seq, at_ms, bet, payout, target, build_version) VALUES ($1, 0, $2, $3, $4, $5, $6, $7)"
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{"DROP INDEX mr_settlements_key", nil},
		{insert, []any{g.m.ID, 1, ms(hms(9, 0)), 2, 4, "memory-card", "b1"}}, // 場外（場在 12:01:30 結束）
		{insert, []any{g.m.ID, 2, ms(hms(0, 25)), 5, 0, "ssd", "b2"}},        // 另一個部署版本
	} {
		if _, err := conn.Exec(t.Context(), c.sql, c.args...); err != nil {
			t.Fatalf("%s：%v", c.sql, err)
		}
	}
	late := query(t, pg, func(r *pb.QueryStatsRequest) { r.FromUnixMs = ms(hms(9, 0)) })
	if got := opsTotal(late, -1, dups); got != 1 {
		t.Errorf("場外的重複：只查 12:09 那一分鐘應有 1 次，得 %d", got)
	}
	b2 := query(t, pg, filter(&pb.DimensionFilter{BuildVersion: proto.String("b2")}))
	b1 := query(t, pg, filter(&pb.DimensionFilter{BuildVersion: proto.String("b1")}))
	if got, other := opsTotal(b2, -1, dups), opsTotal(b1, -1, dups); got != 1 || other != 1 {
		t.Errorf("跨部署版本：b2 那一次歸到 b2、場外那一次在 b1，各 1；得 b2 %d、b1 %d", got, other)
	}
}

// equalRows 比較兩個回應的列與桶；完整界線只有落庫版提供，不比（落庫版的界線由 store 的完整界線測試檢查）。
func equalRows(a, b *pb.QueryStatsResponse) bool {
	a, b = proto.CloneOf(a), proto.CloneOf(b)
	a.CompleteUntilUnixMs, b.CompleteUntilUnixMs = 0, 0
	return proto.Equal(a, b)
}
