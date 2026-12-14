package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gen/sqlc"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
)

// 完整界線（platform/opsmetrics/SPEC.md §4 的四條性質；RULES.md「完整界線」，待遷移到 ADR-0004 的共用機制）。
//
// 每個伺服器行程在資料庫登記一列，記水位 W 與租約。W 保證這個行程歸屬時刻早於 W 的統計資料都已落庫、之後也不會再寫：
// 行程定期把 W 推進到「還在打或還沒寫完的場最早的歸屬時刻」與「現在」較早的一個（Fence）。
// 寫場時在同一個交易對自己的登記列取共享鎖（寫入守門）：行程已下線（含登記列不見了），或這一場最早的歸屬時刻早於 W，
// 這一場照寫（重播與排行榜不受影響），但標成 ops_fenced，統計整場不讀，也不寫它的營運紀錄。
// 伺服器（app）用落庫版時一定先登記；沒登記的儲存（測試與工具）不過守門，照寫可讀的場。
// 換版期間還沒升級的舊行程不知道 ops_fenced，寫進來的場吃欄位預設 true，統計不讀。
// 統計請求先把租約過期的行程標成下線（會等它手上的寫入交易結束），再用一個短的 REPEATABLE READ 交易發布界線：
// 鎖住已發布界線、取活著的行程最小的 W（以現在封頂）、界線取它與已發布界線較晚的一個，寫回並提交（鎖只拿幾毫秒）。
// 之後另開一個唯讀的 REPEATABLE READ 交易讀資料。晚讀不違反「同一個讀取點」：歸屬時刻早於界線 C 的場，
// 在發布交易的快照之前就已提交（W 要等寫入交易放掉共享鎖才推得過 C），所以晚取的快照一定有它；
// 晚讀多看到的只有歸屬時刻不早於 C 的場，落在未完成的桶。讀資料不拿鎖，新行程登記不必等長查詢（快審，第 3 項那張）。
const (
	// FenceLease 是登記的租約長度：行程這麼久沒續約，統計請求就把它標成下線，界線不再等它。
	FenceLease = 30 * time.Second
	// FenceRenewEvery 是續約與推進水位的間隔。
	FenceRenewEvery = 5 * time.Second
	// FenceIdleInTx 是連線停在「交易開著、沒在做事」的上限：行程凍住時資料庫結束那條連線、放掉共享鎖，標成下線才等得到。
	FenceIdleInTx = FenceLease
	// fenceLockWait 是標成下線與鎖已發布界線各自等鎖的上限（SET LOCAL lock_timeout）。
	fenceLockWait = "1s"
	// fenceTimeout 是登記、續約、下線各自的等待上限。
	fenceTimeout = 10 * time.Second
	// boundaryRetries 是統計交易遇到並行更新（serialization failure）時重試的次數。
	boundaryRetries = 3
)

// ErrBusy 是統計請求等不到已發布界線那一列（另一個請求或登記正拿著）；對外回「暫時無法查詢」。
var ErrBusy = errors.New("完整界線忙碌中")

// PostgreSQL 的 SQLSTATE（docs/references.md）。
const (
	serializationFailure = "40001"
	lockNotAvailable     = "55P03"
)

// fence 是 Postgres 的寫入登記狀態。
type fence struct {
	writer  atomic.Pointer[pgtype.UUID] // 目前的登記編號；nil = 沒登記（測試與工具），不過守門
	fenced  atomic.Int64                // 標成 ops_fenced 的場數
	retired atomic.Bool                 // 登記過、現在沒有有效的登記（下線之後、重新登記之前）
	lease   time.Duration
	now     func() time.Time // 測試注入的資料庫時鐘；nil 用資料庫自己的 now()
	step    func(string)     // 測試的步驟鉤子（SPEC §9「同一個讀取點」）：統計請求在內部步驟之間呼叫
}

func (f *fence) nowParam() pgtype.Timestamptz {
	if f.now == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: f.now(), Valid: true}
}

func (f *fence) hook(step string) {
	if f.step != nil {
		f.step(step)
	}
}

// Register 以新的編號登記這個行程（開機時、被標成下線之後）。水位的初值不早於已發布界線。
func (p *Postgres) Register(ctx context.Context) error {
	id, err := parseUUID(ids.UUID())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, fenceTimeout)
	defer cancel()
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := p.q.WithTx(tx)
		// 先鎖已發布界線：並行的統計交易因這次更新而衝突、重試，在新的快照裡看得到這一列。
		if _, lerr := q.LockBoundary(ctx); lerr != nil {
			return fmt.Errorf("lock boundary: %w", lerr)
		}
		if _, rerr := q.RegisterWriter(ctx, sqlc.RegisterWriterParams{ID: id, Now: p.fence.nowParam(), LeaseSecs: p.fence.lease.Seconds()}); rerr != nil {
			return fmt.Errorf("insert writer: %w", rerr)
		}
		if cerr := q.CountRegistration(ctx); cerr != nil {
			return fmt.Errorf("count registration: %w", cerr)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("register writer: %w", err)
	}
	p.fence.writer.Store(&id)
	p.fence.retired.Store(false)
	return nil
}

// Advance 續約，並把水位推進到 floorMS（以資料庫的現在封頂、只往前）。回 false 代表已被標成下線或還沒登記，要重新登記。
func (p *Postgres) Advance(ctx context.Context, floorMS int64) (bool, error) {
	id := p.fence.writer.Load()
	if id == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, fenceTimeout)
	defer cancel()
	_, err := p.q.AdvanceWriter(ctx, sqlc.AdvanceWriterParams{
		ID: *id, Floor: pgtype.Timestamptz{Time: time.UnixMilli(floorMS), Valid: true}, Now: p.fence.nowParam(), LeaseSecs: p.fence.lease.Seconds(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if p.fence.writer.CompareAndSwap(id, nil) {
			p.fence.retired.Store(true)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("advance writer: %w", err)
	}
	return true, nil
}

// Retire 把自己標成下線（關機排空之後），界線不必等租約過期。之後的寫場都會被標 ops_fenced。
func (p *Postgres) Retire(ctx context.Context) error {
	id := p.fence.writer.Swap(nil)
	if id == nil {
		return nil
	}
	p.fence.retired.Store(true)
	ctx, cancel := context.WithTimeout(ctx, fenceTimeout)
	defer cancel()
	if err := p.q.RetireWriter(ctx, *id); err != nil {
		return fmt.Errorf("retire writer: %w", err)
	}
	return nil
}

// Fenced 是沒過寫入守門、標成 ops_fenced 的場數（指標）。
func (p *Postgres) Fenced() int64 { return p.fence.fenced.Load() }

// guard 是寫入守門：在寫場的交易裡對自己的登記列取共享鎖到交易結束，回報這一場要不要標 ops_fenced。
// 被 Retire 或 Advance 發現下線之後，登記編號清空、重新登記之前寫的場也標 ops_fenced（retired）。
func (p *Postgres) guard(ctx context.Context, q *sqlc.Queries, rec *Match) (bool, error) {
	id := p.fence.writer.Load()
	if id == nil {
		return p.fence.retired.Load(), nil
	}
	w, err := q.ShareWriter(ctx, *id)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("share writer: %w", err)
	}
	return w.Down || rec.OpsFloorMS() < w.Watermark.Time.UnixMilli(), nil
}

// markExpired 把租約過期的行程標成下線（獨立的交易）。等鎖逾時就這次不標：界線照舊停在那個行程的水位，只會變慢。
func (p *Postgres) markExpired(ctx context.Context) error {
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, serr := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+fenceLockWait+"'"); serr != nil {
			return fmt.Errorf("set lock_timeout: %w", serr)
		}
		if _, merr := p.q.WithTx(tx).MarkExpiredWriters(ctx, p.fence.nowParam()); merr != nil {
			return fmt.Errorf("mark expired writers: %w", merr)
		}
		return nil
	})
	if err == nil || pgCode(err) == lockNotAvailable {
		return nil
	}
	return fmt.Errorf("標成下線: %w", err)
}

// boundary 在統計交易裡鎖住已發布界線、算新的界線並寫回（毫秒）。呼叫端接著用同一個交易讀資料。
func (p *Postgres) boundary(ctx context.Context, tx pgx.Tx) (int64, error) {
	q := p.q.WithTx(tx)
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+fenceLockWait+"'"); err != nil {
		return 0, fmt.Errorf("set lock_timeout: %w", err)
	}
	published, err := q.LockBoundary(ctx)
	if err != nil {
		return 0, fmt.Errorf("lock boundary: %w", err)
	}
	p.fence.hook("locked")
	floor, err := q.LiveFloor(ctx, p.fence.nowParam())
	if err != nil {
		return 0, fmt.Errorf("live floor: %w", err)
	}
	p.fence.hook("floor")
	c := max(published.Time.UnixMilli(), floor.Time.UnixMilli())
	if err := q.PublishBoundary(ctx, pgtype.Timestamptz{Time: time.UnixMilli(c), Valid: true}); err != nil {
		return 0, fmt.Errorf("publish boundary: %w", err)
	}
	p.fence.hook("published")
	return c, nil
}

func pgCode(err error) string {
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// Fencer 是 Fence 要的資料庫操作（*Postgres 實作）。
type Fencer interface {
	Register(ctx context.Context) error
	Advance(ctx context.Context, floorMS int64) (bool, error)
	Retire(ctx context.Context) error
}

// Fence 定期續約、推進水位；被標成下線（例如凍住超過租約）就重新登記。
type Fence struct {
	db     Fencer
	floor  func() int64
	clock  clock.Clock
	logger *slog.Logger
}

// NewFence 建立續約迴圈。floor 回傳這個行程還在打或還沒寫完的場最早的歸屬時刻，和「現在」較早的一個（毫秒）。
func NewFence(db Fencer, floor func() int64, clk clock.Clock, logger *slog.Logger) *Fence {
	return &Fence{db: db, floor: floor, clock: clk, logger: logger}
}

// Run 每 FenceRenewEvery 續約一次，直到 ctx 結束。
func (f *Fence) Run(ctx context.Context) {
	for {
		t := f.clock.NewTimer(FenceRenewEvery)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		f.Tick(ctx)
	}
}

// Tick 續約並推進水位一次；已被標成下線就重新登記。失敗只記錄：下一次再試，租約過期前都還算活著。
func (f *Fence) Tick(ctx context.Context) {
	ok, err := f.db.Advance(ctx, f.floor())
	if err != nil {
		f.logger.WarnContext(ctx, "續約失敗", "err", err)
		return
	}
	if ok {
		return
	}
	f.logger.WarnContext(ctx, "寫入登記已被標成下線，重新登記；還沒寫完、歸屬時刻早於新水位的場不進統計")
	if err := f.db.Register(ctx); err != nil {
		f.logger.ErrorContext(ctx, "重新登記失敗", "err", err)
	}
}
