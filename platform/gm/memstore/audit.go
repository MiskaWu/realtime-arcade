package memstore

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// MaxRecords 是記憶體版稽核紀錄的筆數上限（#289 審查：正式站人人能用示範身分寫，沒有上限會撐爆記憶體）。
// 一筆最多約 750 位元組（原因 166 字、玩家碼 122 字時量的），4 萬筆約 30 MB；GM 單元的記憶體上限是 128 MB（GOMEMLIMIT 96 MiB）。
// 到了上限，新的指令回 gm.ErrStoreFull、不寫；已經寫了意圖的指令照收結果，意圖才不會卡在半路，所以最多 2×MaxRecords 筆。
// 不整份輪替：那會刪掉稽核紀錄，同一個指令編號重送也不再回同一個結果。重新部署（程序重開）才清空。
const MaxRecords = 40000

// Audit 是記憶體版的稽核紀錄：只能附加。存進去與拿出來的都是副本，呼叫端改了不影響已經存下的紀錄。
type Audit struct {
	mu       sync.Mutex
	records  []gm.Record
	commands map[gm.CommandID]phase
}

// phase 是一個指令編號已經寫了哪幾筆。
type phase struct{ intent, result bool }

var _ gm.Audit = (*Audit)(nil)

// NewAudit 建一份空的稽核紀錄。
func NewAudit() *Audit { return &Audit{commands: map[gm.CommandID]phase{}} }

// Append 見 gm.Audit。
func (a *Audit) Append(_ context.Context, r gm.Record) (gm.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := a.commands[r.Command]
	intent := r.Outcome == gm.OutcomeApplying
	if seen.result || (intent && seen.intent) {
		return gm.Record{}, fmt.Errorf("指令 %q：%w", r.Command, gm.ErrDuplicateCommand)
	}
	if len(a.records) >= MaxRecords && (intent || !seen.intent) {
		return gm.Record{}, fmt.Errorf("稽核紀錄已有 %d 筆：%w", len(a.records), gm.ErrStoreFull)
	}
	prev := ""
	if n := len(a.records); n > 0 {
		prev = a.records[n-1].Hash
	}
	r.Seq = uint64(len(a.records)) + 1
	r.Roles = slices.Clone(r.Roles)
	r = gm.Chain(prev, r)
	a.records = append(a.records, r)
	if intent {
		seen.intent = true
	} else {
		seen.result = true
	}
	a.commands[r.Command] = seen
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
