package memstore

import (
	"context"
	"sync"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/auditlog"
)

// Audit 是記憶體版的稽核紀錄：只能附加，程序結束就沒了。規矩與筆數上限在 internal/auditlog，和檔案版（filestore）同一份；
// 存進去與拿出來的都是副本，呼叫端改了不影響已經存下的紀錄。
type Audit struct {
	mu  sync.Mutex
	log auditlog.Log
}

var _ gm.Audit = (*Audit)(nil)

// NewAudit 建一份空的稽核紀錄。
func NewAudit() *Audit { return &Audit{} }

// Append 見 gm.Audit。
func (a *Audit) Append(_ context.Context, r gm.Record) (gm.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	next, err := a.log.Next(r)
	if err != nil {
		return gm.Record{}, err //nolint:wrapcheck // 規矩的錯誤已經帶說明，兩種儲存回同一句
	}
	if err := a.log.Add(next); err != nil {
		return gm.Record{}, err //nolint:wrapcheck // 同上
	}
	return next, nil
}

// List 見 gm.Audit。
func (a *Audit) List(_ context.Context, f gm.Filter) ([]gm.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.log.List(f) //nolint:wrapcheck // 同上
}
