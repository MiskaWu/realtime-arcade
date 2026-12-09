package memstore

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// Audit 是記憶體版的稽核紀錄：只能附加。同一個指令編號只能有一筆；沒有指令編號的紀錄（查詢）不受這個限制。存進去與拿出來的都是副本，呼叫端改了不影響已經存下的紀錄。
type Audit struct {
	mu       sync.Mutex
	records  []gm.Record
	commands map[gm.CommandID]bool
}

var _ gm.Audit = (*Audit)(nil)

// NewAudit 建一份空的稽核紀錄。
func NewAudit() *Audit { return &Audit{commands: map[gm.CommandID]bool{}} }

// Append 見 gm.Audit。
func (a *Audit) Append(_ context.Context, r gm.Record) (gm.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Command != "" && a.commands[r.Command] {
		return gm.Record{}, fmt.Errorf("指令 %q：%w", r.Command, gm.ErrDuplicateCommand)
	}
	prev := ""
	if n := len(a.records); n > 0 {
		prev = a.records[n-1].Hash
	}
	r.Seq = uint64(len(a.records)) + 1
	r.Roles = slices.Clone(r.Roles)
	r = gm.Chain(prev, r)
	a.records = append(a.records, r)
	if r.Command != "" {
		a.commands[r.Command] = true
	}
	return clone(r), nil
}

// List 見 gm.Audit。
func (a *Audit) List(_ context.Context, f gm.Filter) ([]gm.Record, error) {
	if f.Limit < 0 {
		return nil, fmt.Errorf("筆數上限 %d：%w", f.Limit, gm.ErrInvalid)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []gm.Record
	for _, r := range a.records {
		if f.Limit > 0 && len(out) == f.Limit {
			break
		}
		if match(r, f) {
			out = append(out, clone(r))
		}
	}
	return out, nil
}

func match(r gm.Record, f gm.Filter) bool {
	return r.Seq > f.After &&
		(f.Command == "" || r.Command == f.Command) &&
		(f.Request == "" || r.Request == f.Request) &&
		(f.Player == "" || r.Input.Player == f.Player)
}

func clone(r gm.Record) gm.Record {
	r.Roles = slices.Clone(r.Roles)
	return r
}
