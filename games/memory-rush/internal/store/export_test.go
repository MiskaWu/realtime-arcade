package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// 完整界線的黑箱測試（fence_integration_test.go）用：資料庫時鐘、租約長度與統計請求的步驟鉤子由測試注入。

// SetFenceClock 讓登記、續約、標成下線與封頂都用 now 當資料庫的現在。
func SetFenceClock(p *Postgres, now func() time.Time) { p.fence.now = now }

// SetFenceLease 改登記的租約長度。
func SetFenceLease(p *Postgres, d time.Duration) { p.fence.lease = d }

// SetStepHook 讓統計請求在內部步驟之間呼叫 f（SPEC §9「同一個讀取點」）。
func SetStepHook(p *Postgres, f func(step string)) { p.fence.step = f }

// SetReleaseHook 讓落庫器在一場的下限放開之後呼叫 f（測試據此知道水位可以越過它）；要在 Run 之前設。
func SetReleaseHook(w *Writer, f func(*Match)) { w.released = f }

// ShowSetting 從連線池取一條連線讀資料庫設定（驗連線參數有生效）。
func ShowSetting(ctx context.Context, p *Postgres, name string) (string, error) {
	var v string
	err := p.pool.QueryRow(ctx, "SELECT current_setting($1)", name).Scan(&v)
	return v, err
}

// SetGMTxHook 讓 GM 查詢在交易設好之後呼叫 f（驗唯讀與陳述式等待上限有生效）。
func SetGMTxHook(p *Postgres, f func(context.Context, pgx.Tx) error) { p.gmTx = f }

// HoldConn 從連線池借走一條連線，回傳歸還的函式（驗借連線的等待也受期限限制）。
func HoldConn(ctx context.Context, p *Postgres) (func(), error) {
	c, err := p.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return c.Release, nil
}
