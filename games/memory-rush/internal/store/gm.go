package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gen/sqlc"
)

// GM 監聽的局紀錄查詢（protocol.md §9；驗收 g-mr-gm-lookup）。只讀：Postgres 版每次在 READ ONLY 交易裡、
// 帶陳述式等待上限 gmStatementTimeout；整個請求另有處理程式給的期限（借連線的等待也算在裡面）。

// gmStatementTimeout 是每個查詢陳述式的等待上限（SET LOCAL statement_timeout）。
const gmStatementTimeout = "2s"

// GMPageQuery 是一頁局的查詢：玩家在日期範圍（台北，YYYY-MM-DD，含頭尾）的座位，新的在前；Before 不是 nil 時只取它之前的。
type GMPageQuery struct {
	PlayerID       string
	FromDay, ToDay string
	Before         *GMCursor
	Limit          int
}

// GMCursor 是清單的接續點：上一頁最後一列的結束時刻（毫秒）與局號。只拿來比大小，不擴大範圍。
type GMCursor struct {
	EndedAtMS int64
	MatchID   string
}

// GMSeat 是一位玩家在一局的座位：清單的一列，也是明細的表頭。結束時刻取到毫秒（floor）。
type GMSeat struct {
	MatchID                        string
	EndedAtMS                      int64
	RulesVersion                   int
	Seat                           uint8
	Score, Chips, Wagered, PaidOut uint64
}

// GMDetailQuery 是一局的明細：這位玩家在這一局的座位，局的日期不早於 SinceDay；結算與退款各最多讀 MaxRows 筆。
type GMDetailQuery struct {
	MatchID, PlayerID, SinceDay string
	MaxRows                     int
}

// GMSettlement 是一筆結算。
type GMSettlement struct {
	Seq           uint32
	AtMS          int64
	Bet, Payout   uint64
	Target, Build string
}

// GMRefund 是一筆退款。
type GMRefund struct {
	Seq    uint32
	AtMS   int64
	Amount uint64
	Build  string
}

// GMDetail 是一局的明細：座位加這個座位的結算與退款（依序號）。
type GMDetail struct {
	GMSeat
	Settlements []GMSettlement
	Refunds     []GMRefund
}

// cursorKey 是排序與游標比較用的鍵：結束時刻（毫秒）、局號。
func (s GMSeat) cursorKey() GMCursor { return GMCursor{EndedAtMS: s.EndedAtMS, MatchID: s.MatchID} }

// before 回報 c 是否排在 o 之前（新的在前，所以是比較小的那一個）。
func (c GMCursor) before(o GMCursor) bool {
	return cmp.Or(cmp.Compare(c.EndedAtMS, o.EndedAtMS), cmp.Compare(c.MatchID, o.MatchID)) < 0
}

// GMMatches 實作 GM 監聽的清單（Postgres）。
func (p *Postgres) GMMatches(ctx context.Context, q GMPageQuery) ([]GMSeat, error) {
	arg, err := pageParams(q)
	if err != nil {
		return nil, fmt.Errorf("gm matches: %w", err)
	}
	var out []GMSeat
	err = p.gmRead(ctx, func(q *sqlc.Queries) error {
		rows, qerr := q.GMMatches(ctx, arg)
		if qerr != nil {
			return fmt.Errorf("list: %w", qerr)
		}
		out = make([]GMSeat, 0, len(rows))
		for _, r := range rows {
			s, serr := gmSeat(r.MatchID, r.EndedMs, r.RulesVersion, r.Seat, r.Score, r.Chips, r.Wagered, r.PaidOut)
			if serr != nil {
				return serr
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("gm matches: %w", err)
	}
	return out, nil
}

// GMMatch 實作 GM 監聽的明細（Postgres）。這位玩家沒坐這一局或那一局早於 SinceDay 回 ErrNotFound。
func (p *Postgres) GMMatch(ctx context.Context, q GMDetailQuery) (GMDetail, error) {
	match, err1 := parseUUID(q.MatchID)
	player, err2 := parseUUID(q.PlayerID)
	since, err3 := parseDay(q.SinceDay)
	if err := errors.Join(err1, err2, err3); err != nil {
		return GMDetail{}, fmt.Errorf("gm match: %w", err)
	}
	var d GMDetail
	err := p.gmRead(ctx, func(qs *sqlc.Queries) error {
		r, serr := qs.GMSeat(ctx, sqlc.GMSeatParams{MatchID: match, PlayerID: player, SinceDay: since})
		if errors.Is(serr, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if serr != nil {
			return fmt.Errorf("seat: %w", serr)
		}
		if d.GMSeat, serr = gmSeat(r.MatchID, r.EndedMs, r.RulesVersion, r.Seat, r.Score, r.Chips, r.Wagered, r.PaidOut); serr != nil {
			return serr
		}
		limit := int32(min(q.MaxRows, 1<<16)) // 上面夾在 int32 範圍內
		sets, serr := qs.GMSettlements(ctx, sqlc.GMSettlementsParams{MatchID: match, Seat: r.Seat, MaxRows: limit})
		if serr != nil {
			return fmt.Errorf("settlements: %w", serr)
		}
		refs, rerr := qs.GMRefunds(ctx, sqlc.GMRefundsParams{MatchID: match, Seat: r.Seat, MaxRows: limit})
		if rerr != nil {
			return fmt.Errorf("refunds: %w", rerr)
		}
		d.Settlements = make([]GMSettlement, 0, len(sets))
		for _, s := range sets {
			d.Settlements = append(d.Settlements, GMSettlement{
				Seq: uint32(s.ClientSeq), AtMS: s.AtMs, Bet: uint64(s.Bet), Payout: uint64(s.Payout), // 資料庫的 CHECK 限定非負、序號在 uint32 內
				Target: s.Target, Build: s.BuildVersion,
			})
		}
		d.Refunds = make([]GMRefund, 0, len(refs))
		for _, r := range refs {
			d.Refunds = append(d.Refunds, GMRefund{Seq: uint32(r.ClientSeq), AtMS: r.AtMs, Amount: uint64(r.Amount), Build: r.BuildVersion}) // 同上
		}
		return nil
	})
	if err != nil {
		return GMDetail{}, fmt.Errorf("gm match: %w", err)
	}
	return d, nil
}

// gmRead 在 READ ONLY 交易裡跑 fn，交易一開始設陳述式等待上限。借連線也用 ctx：處理程式給的期限把等待連線算在裡面。
func (p *Postgres) gmRead(ctx context.Context, fn func(*sqlc.Queries) error) error {
	return pgx.BeginTxFunc(ctx, p.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error { //nolint:wrapcheck // 呼叫端包裝
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '"+gmStatementTimeout+"'"); err != nil {
			return fmt.Errorf("set statement_timeout: %w", err)
		}
		if p.gmTx != nil {
			if err := p.gmTx(ctx, tx); err != nil {
				return err
			}
		}
		return fn(p.q.WithTx(tx))
	})
}

func pageParams(q GMPageQuery) (sqlc.GMMatchesParams, error) {
	player, err1 := parseUUID(q.PlayerID)
	from, err2 := parseDay(q.FromDay)
	to, err3 := parseDay(q.ToDay)
	arg := sqlc.GMMatchesParams{FromDay: from, ToDay: to, PlayerID: player, MaxRows: int32(min(max(q.Limit, 0), 1<<16))} // 夾在 int32 範圍內
	var err4 error
	if q.Before != nil {
		arg.Paged, arg.BeforeMs = true, q.Before.EndedAtMS
		arg.BeforeID, err4 = parseUUID(q.Before.MatchID)
	}
	return arg, errors.Join(err1, err2, err3, err4)
}

// gmSeat 把一列轉成座位。數字是負的就回錯誤（ErrNegativeSeat，同 seatFromRow 的理由）：資料異常不夾成 0、不換成很大的正數。
func gmSeat(id pgtype.UUID, endedMS int64, rules int32, seat int16, score, chips, wagered, paidOut int64) (GMSeat, error) {
	for _, v := range []int64{int64(seat), score, chips, wagered, paidOut} {
		if v < 0 {
			return GMSeat{}, fmt.Errorf("局 %s 座位 %d 有負數 %d: %w", id.String(), seat, v, ErrNegativeSeat)
		}
	}
	return GMSeat{
		MatchID: id.String(), EndedAtMS: endedMS, RulesVersion: int(rules), Seat: uint8(seat), // 座位 0 到 3（資料庫的 CHECK）
		Score: uint64(score), Chips: uint64(chips), Wagered: uint64(wagered), PaidOut: uint64(paidOut), // 上面驗過非負
	}, nil
}

// parseDay 解析台北日期（YYYY-MM-DD）。
func parseDay(s string) (pgtype.Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return pgtype.Date{}, fmt.Errorf("日期 %q: %w", s, err)
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

// GMMatches 實作 GM 監聽的清單（記憶體版，和 Postgres 版同一個行為）。
func (m *Memory) GMMatches(_ context.Context, q GMPageQuery) ([]GMSeat, error) {
	if _, err := pageParams(q); err != nil {
		return nil, fmt.Errorf("gm matches: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []GMSeat
	for i := range m.matches {
		rec := &m.matches[i]
		day := Day(rec.EndedAt)
		if day < q.FromDay || day > q.ToDay {
			continue
		}
		for _, mp := range rec.Players {
			if mp.PlayerID == "" || mp.PlayerID != q.PlayerID {
				continue
			}
			s := memSeat(rec, mp)
			if q.Before == nil || s.cursorKey().before(*q.Before) {
				out = append(out, s)
			}
		}
	}
	slices.SortFunc(out, func(x, y GMSeat) int {
		return cmp.Or(cmp.Compare(y.EndedAtMS, x.EndedAtMS), cmp.Compare(y.MatchID, x.MatchID))
	})
	return out[:min(len(out), max(q.Limit, 0))], nil
}

// GMMatch 實作 GM 監聽的明細（記憶體版）。
func (m *Memory) GMMatch(_ context.Context, q GMDetailQuery) (GMDetail, error) {
	_, err1 := parseUUID(q.MatchID)
	_, err2 := parseUUID(q.PlayerID)
	_, err3 := parseDay(q.SinceDay)
	if err := errors.Join(err1, err2, err3); err != nil {
		return GMDetail{}, fmt.Errorf("gm match: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.matches {
		rec := &m.matches[i]
		if rec.ID != q.MatchID || Day(rec.EndedAt) < q.SinceDay {
			continue
		}
		for _, mp := range rec.Players {
			if mp.PlayerID == "" || mp.PlayerID != q.PlayerID {
				continue
			}
			d := GMDetail{GMSeat: memSeat(rec, mp), Settlements: []GMSettlement{}, Refunds: []GMRefund{}}
			for _, s := range rec.Ops.Settlements {
				if s.Seat == mp.Seat {
					d.Settlements = append(d.Settlements, GMSettlement{Seq: s.ClientSeq, AtMS: s.AtMS, Bet: s.Bet, Payout: s.Payout, Target: s.Target, Build: s.Build})
				}
			}
			for _, r := range rec.Ops.Refunds {
				if r.Seat == mp.Seat {
					d.Refunds = append(d.Refunds, GMRefund{Seq: r.ClientSeq, AtMS: r.AtMS, Amount: r.Amount, Build: r.Build})
				}
			}
			slices.SortFunc(d.Settlements, func(x, y GMSettlement) int { return cmp.Compare(x.Seq, y.Seq) })
			slices.SortFunc(d.Refunds, func(x, y GMRefund) int { return cmp.Compare(x.Seq, y.Seq) })
			n := max(q.MaxRows, 0)
			d.Settlements, d.Refunds = d.Settlements[:min(len(d.Settlements), n)], d.Refunds[:min(len(d.Refunds), n)]
			return d, nil
		}
	}
	return GMDetail{}, fmt.Errorf("gm match: %w", ErrNotFound)
}

func memSeat(rec *Match, mp MatchPlayer) GMSeat {
	return GMSeat{
		MatchID: rec.ID, EndedAtMS: rec.EndedAt.UnixMilli(), RulesVersion: rec.RulesVersion, Seat: mp.Seat,
		Score: mp.Score, Chips: mp.Chips, Wagered: mp.Wagered, PaidOut: mp.PaidOut,
	}
}
