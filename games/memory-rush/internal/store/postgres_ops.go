package store

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gen/sqlc"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
)

// opsQueryTimeout 是讀營運紀錄的等待上限：範圍最長 366 天（SPEC §4），比一般查詢久。實際耗時待 L5 量（裁決 M-01 第 6 點 (e)）。
const opsQueryTimeout = 30 * time.Second

// opsBatch 是一次讀幾場：記憶體只跟這個數成正比，不隨範圍成長（裁決 M-01 第 6 點 (e)）。
const opsBatch = 128

// saveOps 在 SaveMatch 的交易內寫入營運紀錄（批次寫入，一場數千筆）。
func saveOps(ctx context.Context, q *sqlc.Queries, id pgtype.UUID, ops *opsrec.Records) error {
	if len(ops.Settlements) > 0 {
		rows := make([]sqlc.InsertSettlementsParams, len(ops.Settlements))
		for i, s := range ops.Settlements {
			rows[i] = sqlc.InsertSettlementsParams{
				MatchID: id, Seat: int16(s.Seat), ClientSeq: int64(s.ClientSeq), AtMs: s.AtMS,
				Bet: toInt64(s.Bet), Payout: toInt64(s.Payout), Target: s.Target, BuildVersion: s.Build,
			}
		}
		if _, err := q.InsertSettlements(ctx, rows); err != nil {
			return fmt.Errorf("insert settlements: %w", err)
		}
	}
	if len(ops.Refunds) > 0 {
		rows := make([]sqlc.InsertRefundsParams, len(ops.Refunds))
		for i, r := range ops.Refunds {
			rows[i] = sqlc.InsertRefundsParams{
				MatchID: id, Seat: int16(r.Seat), ClientSeq: int64(r.ClientSeq), AtMs: r.AtMS, Amount: toInt64(r.Amount), BuildVersion: r.Build,
			}
		}
		if _, err := q.InsertRefunds(ctx, rows); err != nil {
			return fmt.Errorf("insert refunds: %w", err)
		}
	}
	if len(ops.Ledger) > 0 {
		rows := make([]sqlc.InsertLedgerEntriesParams, len(ops.Ledger))
		for i, e := range ops.Ledger {
			rows[i] = sqlc.InsertLedgerEntriesParams{
				MatchID: id, Seat: int16(e.Seat), ClientSeq: int64(e.ClientSeq), AtMs: e.AtMS,
				Kind: int16(e.Kind), Amount: toInt64(e.Amount), BuildVersion: e.Build,
			}
		}
		if _, err := q.InsertLedgerEntries(ctx, rows); err != nil {
			return fmt.Errorf("insert ledger entries: %w", err)
		}
	}
	return nil
}

// EachOpsMatch 實作 OpsReader。先把租約過期的行程標成下線，再用一個短交易算完整界線、寫回已發布界線並提交（publish），
// 之後另開唯讀交易找場與讀場（fence.go 說明為什麼晚讀仍是同一個讀取點）。場依編號排序，每次讀 opsBatch 場。
func (p *Postgres) EachOpsMatch(ctx context.Context, fromMS, toMS int64, fn func(*OpsMatch) error) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, opsQueryTimeout)
	defer cancel()
	if err := p.markExpired(ctx); err != nil {
		return 0, fmt.Errorf("each ops match: %w", err)
	}
	p.fence.hook("marked")
	c, err := p.publish(ctx)
	if err != nil {
		return 0, err
	}
	p.fence.hook("read")
	if err := p.eachOpsMatch(ctx, fromMS, toMS, fn); err != nil {
		return 0, fmt.Errorf("each ops match: %w", err)
	}
	return c, nil
}

// publish 在一個短的 REPEATABLE READ 交易裡發布界線（boundary）並提交。登記在同一列加計數，
// 和發布交易的快照交錯時發布會序列化衝突，重試幾次；等鎖逾時或一直衝突就回 ErrBusy（統計回「請稍後重試」）。
func (p *Postgres) publish(ctx context.Context) (int64, error) {
	for attempt := 1; ; attempt++ {
		var c int64
		err := pgx.BeginTxFunc(ctx, p.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
			var berr error
			c, berr = p.boundary(ctx, tx)
			return berr
		})
		switch {
		case err == nil:
			return c, nil
		case pgCode(err) == lockNotAvailable:
			return 0, fmt.Errorf("each ops match: %w", ErrBusy)
		case pgCode(err) == serializationFailure && attempt < boundaryRetries:
			continue
		case pgCode(err) == serializationFailure:
			return 0, fmt.Errorf("each ops match: %w: %w", ErrBusy, err)
		default:
			return 0, fmt.Errorf("each ops match: %w", err)
		}
	}
}

// eachOpsMatch 在一個唯讀的 REPEATABLE READ 交易裡讀資料（找場與分批讀同一個快照），不拿任何鎖。
func (p *Postgres) eachOpsMatch(ctx context.Context, fromMS, toMS int64, fn func(*OpsMatch) error) error {
	return pgx.BeginTxFunc(ctx, p.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error { //nolint:wrapcheck // 呼叫端包裝
		q := p.q.WithTx(tx)
		ids, err := q.OpsMatchIDs(ctx, sqlc.OpsMatchIDsParams{
			FromAt: pgtype.Timestamptz{Time: time.UnixMilli(fromMS), Valid: true},
			ToAt:   pgtype.Timestamptz{Time: time.UnixMilli(toMS), Valid: true},
			FromMs: fromMS, ToMs: toMS,
		})
		if err != nil {
			return fmt.Errorf("match ids: %w", err)
		}
		slices.SortFunc(ids, func(a, b pgtype.UUID) int { return bytes.Compare(a.Bytes[:], b.Bytes[:]) })
		for batch := range slices.Chunk(ids, opsBatch) {
			matches, err := readOps(ctx, q, batch)
			if err != nil {
				return err
			}
			for i := range matches {
				if err := fn(&matches[i]); err != nil {
					return fmt.Errorf("ops match %s: %w", matches[i].ID, err)
				}
			}
		}
		return nil
	})
}

// readOps 讀一批場的全部紀錄，依場次編號排序；每張表的列依寫入順序（id）。
func readOps(ctx context.Context, q *sqlc.Queries, ids []pgtype.UUID) ([]OpsMatch, error) {
	matches, err := q.OpsMatchesByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("matches: %w", err)
	}
	out := make([]OpsMatch, len(matches))
	at := make(map[[16]byte]*OpsMatch, len(matches))
	for i, m := range matches {
		out[i] = OpsMatch{ID: m.ID.String(), RulesVersion: int(m.RulesVersion), EndedAtMS: m.EndedAt.Time.UnixMilli()}
		at[m.ID.Bytes] = &out[i]
	}
	seats, err := q.OpsSeatsByMatch(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("seats: %w", err)
	}
	for _, s := range seats {
		if m := at[s.MatchID.Bytes]; m != nil && s.PlayerID.Valid && s.Seat >= 0 && int(s.Seat) < len(m.PlayerIDs) {
			m.PlayerIDs[s.Seat] = s.PlayerID.String()
			m.Drills[s.Seat] = DrillTag{Drill: s.DrillID.String, Cohort: s.BotCohort.String}
		}
	}
	settlements, err := q.OpsSettlementsByMatch(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("settlements: %w", err)
	}
	for _, r := range settlements {
		if m := at[r.MatchID.Bytes]; m != nil {
			m.Settlements = append(m.Settlements, opsrec.Settlement{
				Seat: uint8(r.Seat), ClientSeq: uint32(r.ClientSeq), AtMS: r.AtMs, // 欄位有 CHECK 限制範圍
				Bet: uint64(max(r.Bet, 0)), Payout: uint64(max(r.Payout, 0)), Target: r.Target, Build: r.BuildVersion,
			})
		}
	}
	refunds, err := q.OpsRefundsByMatch(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("refunds: %w", err)
	}
	for _, r := range refunds {
		if m := at[r.MatchID.Bytes]; m != nil {
			m.Refunds = append(m.Refunds, opsrec.Refund{
				Seat: uint8(r.Seat), ClientSeq: uint32(r.ClientSeq), AtMS: r.AtMs, Amount: uint64(max(r.Amount, 0)), Build: r.BuildVersion,
			})
		}
	}
	entries, err := q.OpsLedgerEntriesByMatch(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("ledger entries: %w", err)
	}
	for _, r := range entries {
		if m := at[r.MatchID.Bytes]; m != nil {
			m.Ledger = append(m.Ledger, opsrec.LedgerEntry{
				Seat: uint8(r.Seat), ClientSeq: uint32(r.ClientSeq), AtMS: r.AtMs,
				Kind: opsrec.EntryKind(r.Kind), Amount: uint64(max(r.Amount, 0)), Build: r.BuildVersion,
			})
		}
	}
	return out, nil
}
