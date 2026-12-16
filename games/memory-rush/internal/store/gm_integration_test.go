//go:build integration

package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
)

// tableDigests 是這個 schema 每張表的列數與內容雜湊（整列轉文字、排序後串起來）。
func tableDigests(t *testing.T, conn *pgx.Conn) map[string]string {
	t.Helper()
	ctx := t.Context()
	rows, err := conn.Query(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) < 8 {
		t.Fatalf("表的清單：%v %v", names, err)
	}
	out := map[string]string{}
	for _, n := range names {
		var count int64
		var sum string
		q := fmt.Sprintf("SELECT count(*), md5(coalesce(string_agg(t::text, '|' ORDER BY t::text), '')) FROM %s t", pgx.Identifier{n}.Sanitize())
		if err := conn.QueryRow(ctx, q).Scan(&count, &sum); err != nil {
			t.Fatal(err)
		}
		out[n] = fmt.Sprintf("%d:%s", count, sum)
	}
	return out
}

// 驗收 g-mr-gm-lookup ML11：查詢在 READ ONLY 交易、帶 2 秒的陳述式等待上限；查清單與明細各一次，前後每張表的列數與內容雜湊相同。
func TestGMLookupIsReadOnly(t *testing.T) {
	p, url := storetest.OpenIsolatedURL(t)
	ctx := t.Context()
	a := ids.UUID()
	if err := p.CreatePlayer(ctx, store.Player{ID: a, Name: "A"}); err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	m := &store.Match{ID: ids.UUID(), RulesVersion: 3, StartedAt: end.Add(-90 * time.Second), EndedAt: end}
	m.Players[1] = store.MatchPlayer{Seat: 1, PlayerID: a, Score: 5, Chips: 900, Wagered: 100}
	for i := range m.Players {
		m.Players[i].Seat = uint8(i)
	}
	if err := p.SaveMatch(ctx, m); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	before := tableDigests(t, conn)

	var seen []string
	store.SetGMTxHook(p, func(ctx context.Context, tx pgx.Tx) error {
		var ro, timeout string
		if err := tx.QueryRow(ctx, "SELECT current_setting('transaction_read_only'), current_setting('statement_timeout')").Scan(&ro, &timeout); err != nil {
			return err
		}
		seen = append(seen, ro+" "+timeout)
		// 在儲存點裡試寫：唯讀交易要回 25006（read_only_sql_transaction），退回儲存點後交易照常
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		_, werr := sp.Exec(ctx, "CREATE TEMP TABLE gm_probe (x int)")
		if rerr := sp.Rollback(ctx); rerr != nil {
			return rerr
		}
		if werr == nil {
			return errors.New("唯讀交易裡試寫成功了")
		}
		if pgErr, ok := errors.AsType[*pgconn.PgError](werr); !ok || pgErr.Code != "25006" {
			return fmt.Errorf("唯讀交易裡試寫要回 25006: %w", werr)
		}
		return nil
	})
	page, err := p.GMMatches(ctx, store.GMPageQuery{PlayerID: a, FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 51})
	if err != nil || len(page) != 1 {
		t.Fatalf("清單：%+v %v", page, err)
	}
	if _, err := p.GMMatch(ctx, store.GMDetailQuery{MatchID: m.ID, PlayerID: a, SinceDay: "2026-09-17", MaxRows: 501}); err != nil {
		t.Fatalf("明細：%v", err)
	}
	if len(seen) != 2 || seen[0] != "on 2s" || seen[1] != "on 2s" {
		t.Errorf("每次查詢都要在唯讀交易、陳述式等待上限 2 秒，得 %q", seen)
	}
	after := tableDigests(t, conn)
	for n, v := range before {
		if after[n] != v {
			t.Errorf("表 %s 在查詢前後不同：%s → %s", n, v, after[n])
		}
	}
	if len(after) != len(before) {
		t.Errorf("查詢前後表的數目不同：%d → %d", len(before), len(after))
	}
}

// 設計審查建議 4（#308）：期限包含向連線池借連線的等待。連線池只有一條、被借走時，查詢照呼叫端給的期限放棄，不等到有連線。
func TestGMLookupDeadlineCoversConnWait(t *testing.T) {
	_, url := storetest.OpenIsolatedURL(t)
	p, err := store.OpenPostgres(t.Context(), url+"&pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	release, err := store.HoldConn(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = p.GMMatches(ctx, store.GMPageQuery{PlayerID: ids.UUID(), FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 51})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("連線池借光時要照期限放棄，得 %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("等了 %v 才放棄", d)
	}
}

// 驗收 g-mr-gm-lookup ML14：被統計守門擋下的局（matches.ops_fenced）照樣查得到；守門擋下的局不寫逐筆紀錄，明細的結算與退款是空的。
func TestGMLookupFindsFencedMatch(t *testing.T) {
	p, url := storetest.OpenIsolatedURL(t)
	ctx := t.Context()
	if err := p.Register(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.Retire(ctx); err != nil {
		t.Fatal(err)
	}
	a := ids.UUID()
	if err := p.CreatePlayer(ctx, store.Player{ID: a, Name: "A"}); err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	m := &store.Match{ID: ids.UUID(), RulesVersion: 3, StartedAt: end.Add(-90 * time.Second), EndedAt: end}
	for i := range m.Players {
		m.Players[i].Seat = uint8(i)
	}
	m.Players[0].PlayerID = a
	if err := p.SaveMatch(ctx, m); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	var fenced bool
	if err := conn.QueryRow(ctx, "SELECT ops_fenced FROM matches WHERE id = $1", m.ID).Scan(&fenced); err != nil || !fenced {
		t.Fatalf("前提：這一局要被守門擋下（ops_fenced），得 %v %v", fenced, err)
	}
	page, err := p.GMMatches(ctx, store.GMPageQuery{PlayerID: a, FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 51})
	if err != nil || len(page) != 1 || page[0].MatchID != m.ID {
		t.Errorf("清單要查得到被擋下的局：%+v %v", page, err)
	}
	d, err := p.GMMatch(ctx, store.GMDetailQuery{MatchID: m.ID, PlayerID: a, SinceDay: "2026-09-17", MaxRows: 501})
	if err != nil || d.MatchID != m.ID || len(d.Settlements) != 0 || len(d.Refunds) != 0 {
		t.Errorf("明細要查得到、沒有逐筆紀錄：%+v %v", d, err)
	}
}
