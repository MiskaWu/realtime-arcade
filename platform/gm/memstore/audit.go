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

// MaxLookups 是查局紀錄的紀錄（gm.ActionViewMatches）另算的上限，不吃 MaxRecords（#308 審查 (3)）：查詢灌不滿指令的額度、
// 擋不住調整；示範身分灌滿指令也擋不住查詢。一筆查詢最多約 1 KB（原因 500 位元組、玩家碼與局號或游標各 128），1 萬筆約 10 MB。
// 能查的只有部署注入的正式帳號（示範身分查不到接上遊戲的局），每個帳號每小時 60 次。滿了回 gm.ErrStoreFull、不查，重新部署才清空。
const MaxLookups = 10000

// Audit 是記憶體版的稽核紀錄：只能附加。存進去與拿出來的都是副本，呼叫端改了不影響已經存下的紀錄。
type Audit struct {
	mu       sync.Mutex
	records  []gm.Record
	commands map[gm.CommandID]phase
	lookups  int // records 裡查局紀錄的筆數（另算上限 MaxLookups）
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
	lookup := r.Action == gm.ActionViewMatches
	switch {
	case lookup && a.lookups >= MaxLookups:
		return gm.Record{}, fmt.Errorf("查局紀錄的紀錄已有 %d 筆：%w", a.lookups, gm.ErrStoreFull)
	case !lookup && len(a.records)-a.lookups >= MaxRecords && (intent || !seen.intent):
		return gm.Record{}, fmt.Errorf("稽核紀錄已有 %d 筆指令：%w", len(a.records)-a.lookups, gm.ErrStoreFull)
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
	if lookup {
		a.lookups++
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
