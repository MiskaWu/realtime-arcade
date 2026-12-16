package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gen/sqlc"
)

// 對外呼叫的期限（backend.md §3）。
const (
	queryTimeout = 2 * time.Second
	saveTimeout  = 5 * time.Second
)

// uniqueViolation 是 PostgreSQL 的 SQLSTATE 23505（主鍵或唯一鍵衝突）。
const uniqueViolation = "23505"

// requireAuth 是連資料庫時唯一接受的驗證方式（pgconn 的 require_auth，對應 libpq 的同名參數；docs/references.md）。
// 伺服器要求明文密碼或 MD5、或不要求驗證就放行時，pgx 在送出任何密碼之前就中止連線：共用主機上冒名登記
// 同名網路別名的資料庫拿不到密碼，也收不到查詢。寫死在程式裡，連線字串與 PGREQUIREAUTH 都放寬不了。
// 正式、CI 與本機的 PostgreSQL 映像設了密碼時，TCP 連線預設就是 SCRAM（L3 的 TestOpenPostgresUsesSCRAM 確認）。
const requireAuth = "scram-sha-256"

// Postgres 是 PostgreSQL 版的儲存。
type Postgres struct {
	pool  *pgxpool.Pool
	q     *sqlc.Queries
	fence fence                               // 完整界線的寫入登記（fence.go）
	gmTx  func(context.Context, pgx.Tx) error // 測試用：GM 查詢的交易設好之後呼叫（驗唯讀與等待上限）；nil = 不呼叫
}

// OpenPostgres 建立連線池並確認連得上。只接受 SCRAM 驗證（requireAuth）。
func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse postgres url: %w", err)
	}
	cfg.ConnConfig.RequireAuth = requireAuth
	// 行程凍住、連線停在交易開著時，資料庫結束那條連線、放掉寫入守門的共享鎖（fence.go）。
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = strconv.FormatInt(FenceIdleInTx.Milliseconds(), 10)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Postgres{pool: pool, q: sqlc.New(pool), fence: fence{lease: FenceLease}}, nil
}

// CreatePlayer 新增玩家。
func (p *Postgres) CreatePlayer(ctx context.Context, pl Player) error {
	if err := pl.check(); err != nil {
		return err
	}
	id, err := parseUUID(pl.ID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	if err := p.q.CreatePlayer(ctx, sqlc.CreatePlayerParams{ID: id, Name: pl.Name, DrillID: optText(pl.Drill), BotCohort: optText(pl.Cohort)}); err != nil {
		return fmt.Errorf("create player: %w", err)
	}
	return nil
}

// SaveMatch 在單一交易內寫入 matches → match_players → 營運紀錄 → replays（backend.md §5）。
// 交易一開始過寫入守門（fence.go）：沒過的場照寫，但標 ops_fenced、不寫營運紀錄，統計整場不讀。
func (p *Postgres) SaveMatch(ctx context.Context, rec *Match) error {
	id, err := parseUUID(rec.ID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	var fenced bool // 計數在提交之後：交易失敗、落庫器重試時不多算
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		var gerr error
		fenced, gerr = p.guard(ctx, q, rec)
		if gerr != nil {
			return gerr
		}
		p.fence.hook("guarded")
		if ierr := q.InsertMatch(ctx, sqlc.InsertMatchParams{
			ID: id, RulesVersion: int32(rec.RulesVersion), Seed: rec.Seed[:], SeedCommit: rec.Commit[:],
			FinalHash: int64(rec.FinalHash), // uint64 以位元原樣存成 bigint
			StartedAt: pgtype.Timestamptz{Time: rec.StartedAt, Valid: true},
			EndedAt:   pgtype.Timestamptz{Time: rec.EndedAt, Valid: true},
			OpsFenced: fenced,
		}); ierr != nil {
			return fmt.Errorf("insert match: %w", ierr)
		}
		for _, mp := range rec.Players {
			var pid pgtype.UUID
			if mp.PlayerID != "" {
				var perr error
				if pid, perr = parseUUID(mp.PlayerID); perr != nil {
					return perr
				}
			}
			if ierr := q.InsertMatchPlayer(ctx, sqlc.InsertMatchPlayerParams{
				MatchID: id, Seat: int16(mp.Seat), PlayerID: pid,
				Score: toInt64(mp.Score), Chips: toInt64(mp.Chips), Wagered: toInt64(mp.Wagered), PaidOut: toInt64(mp.PaidOut),
			}); ierr != nil {
				return fmt.Errorf("insert match player %d: %w", mp.Seat, ierr)
			}
		}
		if !fenced {
			if oerr := saveOps(ctx, q, id, &rec.Ops); oerr != nil {
				return oerr
			}
		}
		if rec.Replay != nil {
			if ierr := q.InsertReplay(ctx, sqlc.InsertReplayParams{MatchID: id, Log: rec.Replay, Result: rec.Result}); ierr != nil {
				return fmt.Errorf("insert replay: %w", ierr)
			}
		}
		return nil
	})
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return fmt.Errorf("save match %s: %w", rec.ID, ErrDuplicate)
	}
	if err != nil {
		return fmt.Errorf("save match: %w", err)
	}
	if fenced {
		p.fence.fenced.Add(1)
	}
	return nil
}

// DailyLeaderboard 回傳某日每位真人的最高分。
func (p *Postgres) DailyLeaderboard(ctx context.Context, day string, limit int) ([]LeaderRow, error) {
	d, err := time.ParseInLocation(time.DateOnly, day, Taipei)
	if err != nil {
		return nil, fmt.Errorf("parse day: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := p.q.DailyLeaderboard(ctx, sqlc.DailyLeaderboardParams{
		Day: pgtype.Date{Time: d, Valid: true}, Limit: int32(min(limit, 1000)), // 已限制上界
	})
	if err != nil {
		return nil, fmt.Errorf("daily leaderboard: %w", err)
	}
	out := make([]LeaderRow, len(rows))
	for i, r := range rows {
		out[i] = LeaderRow{
			PlayerID: r.PlayerID.String(), Name: r.Name,
			BestScore: uint64(max(r.BestScore, 0)), MatchesPlayed: uint32(max(r.MatchesPlayed, 0)), // 非負
		}
	}
	return out, nil
}

// GetReplay 取重播。
func (p *Postgres) GetReplay(ctx context.Context, matchID string) (Replay, error) {
	id, err := parseUUID(matchID)
	if err != nil {
		return Replay{}, ErrNotFound // 不合法的 id 一律當成找不到，不洩漏格式細節
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	row, err := p.q.GetReplay(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Replay{}, ErrNotFound
	}
	if err != nil {
		return Replay{}, fmt.Errorf("get replay: %w", err)
	}
	return Replay{Log: row.Log, Result: row.Result}, nil
}

// SeatsByPlayers 列出這些玩家在每一局的座位，依局與座位排序（演練對帳用，只讀）。
func (p *Postgres) SeatsByPlayers(ctx context.Context, playerIDs []string) ([]PlayerSeat, error) {
	ids := make([]pgtype.UUID, len(playerIDs))
	for i, s := range playerIDs {
		var err error
		if ids[i], err = parseUUID(s); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := p.q.SeatsByPlayers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("seats by players: %w", err)
	}
	out := make([]PlayerSeat, len(rows))
	for i, r := range rows {
		if out[i], err = seatFromRow(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ErrNegativeSeat 是座位列讀到負數：落庫的座位、分數、籌碼、押注、派彩都不會是負數，讀到就是資料壞了。
// 回錯誤而不是夾成 0：夾掉的話，對帳兩邊可能剛好相等，壞掉的帳就被當成對的。
var ErrNegativeSeat = errors.New("座位列有負數")

func seatFromRow(r sqlc.SeatsByPlayersRow) (PlayerSeat, error) {
	for _, f := range []struct {
		name string
		v    int64
	}{{"座位", int64(r.Seat)}, {"分數", r.Score}, {"籌碼", r.Chips}, {"押注", r.Wagered}, {"派彩", r.PaidOut}} {
		if f.v < 0 {
			return PlayerSeat{}, fmt.Errorf("局 %s 玩家 %s 的%s是 %d: %w", r.MatchID.String(), r.PlayerID.String(), f.name, f.v, ErrNegativeSeat)
		}
	}
	return PlayerSeat{MatchID: r.MatchID.String(), MatchPlayer: MatchPlayer{
		Seat: uint8(r.Seat), PlayerID: r.PlayerID.String(), // 座位 0–3（資料表 CHECK）
		Score: uint64(r.Score), Chips: uint64(r.Chips), Wagered: uint64(r.Wagered), PaidOut: uint64(r.PaidOut),
	}}, nil
}

// Ping 確認資料庫可用（/readyz）。
func (p *Postgres) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	if err := p.pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}
	return nil
}

// Close 關閉連線池。
func (p *Postgres) Close() { p.pool.Close() }

var errBadUUID = errors.New("uuid 格式不合法")

func parseUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		return u, fmt.Errorf("%w: %w", errBadUUID, err)
	}
	return u, nil
}

// toInt64 把非負的 uint64 存成 bigint；遊戲數值遠小於 2^63（game-rules §3）。
func toInt64(v uint64) int64 {
	if v > 1<<62 {
		return 1 << 62
	}
	return int64(v)
}

// optText 把空字串存成 NULL（訪客沒有演練身分）。
func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
