// Package auditlog 是稽核紀錄的規矩，記憶體版（memstore）與檔案版（filestore）共用同一份：序號與雜湊怎麼接、
// 同一個指令編號最多一筆意圖與一筆結果、筆數上限、依條件列出。不上鎖，也不管存在哪裡：那是用它的儲存的事。
package auditlog

import (
	"fmt"
	"slices"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// MaxRecords 是一份稽核紀錄裡指令的筆數上限（#289 審查：示範身分人人能寫，沒有上限會撐爆記憶體；檔案版也整份放在記憶體裡）。
// GM 同時放兩份（正式與示範），單元的記憶體上限是 128 MB（GOMEMLIMIT 96 MiB）：原因與玩家碼都放到最長、兩份都滿時，
// 連替身帳本與列一次申請在內量到約 85 MiB。要調高，先重量一次。
// 頁面只取要的那幾筆（gm.Filter 的 Requests、Dangling、Player）：兩份三類都滿、三個人同時打開「待決申請」與玩家明細，
// 堆積最高約 54 MiB；以前整份複製時約 81 MiB，開一次頁面配置約 180 MiB（實測，同樣放到最長、GOMEMLIMIT 96 MiB）。
// 到了上限，新的指令回 gm.ErrStoreFull、不寫；已經寫了意圖的指令照收結果，意圖才不會卡在半路，所以最多 2×MaxRecords 筆。
// 不整份輪替：那會刪掉稽核紀錄，同一個指令編號重送也不再回同一個結果。記憶體版重新部署就清空；檔案版要人換新檔（platform/gm/README.md）。
const MaxRecords = 10000

// MaxLookups 是查局紀錄的紀錄（gm.ActionViewMatches）另算的上限，不吃 MaxRecords（#308 審查 (3)）：查詢灌不滿指令的額度、
// 擋不住調整；指令滿了也擋不住查詢。
const MaxLookups = 5000

// MaxSignIns 是正式帳號登入的紀錄（gm.ActionSignIn）另算的上限：一筆很短；反覆登入灌不滿指令與查詢的額度。
// 只有正式那一份會有。帳號編號放到最長、存成檔案再讀回來，3,000 筆常駐約 2.3 MiB（實測），加上 MaxRecords 說明裡的 85 MiB 仍在 GOMEMLIMIT 之內。
const MaxSignIns = 3000

// kind 是另算上限的一類紀錄；不是查詢也不是登入的都是指令。
type kind uint8

const (
	command kind = iota
	lookup
	signIn
	kinds
)

// caps 是每一類的上限與說法。
var caps = [kinds]struct {
	max  int
	name string
}{command: {MaxRecords, "指令"}, lookup: {MaxLookups, "查局紀錄"}, signIn: {MaxSignIns, "登入"}}

func kindOf(a gm.Action) kind {
	switch a { //nolint:exhaustive // 其他動作都是指令
	case gm.ActionViewMatches:
		return lookup
	case gm.ActionSignIn:
		return signIn
	default:
		return command
	}
}

// Log 是一份稽核紀錄在記憶體裡的樣子；零值就能用。
type Log struct {
	records  []gm.Record
	commands map[gm.CommandID]phase
	count    [kinds]int // records 裡每一類各幾筆（上限 caps）
}

// phase 是一個指令編號已經寫了哪幾筆。
type phase struct{ intent, result bool }

// Last 是最後一筆；空的回零值（Seq 為 0）。
func (l *Log) Last() gm.Record {
	if len(l.records) == 0 {
		return gm.Record{}
	}
	return l.records[len(l.records)-1]
}

// At 是序號 seq 的那一筆；沒有這個序號時第二個回傳值是 false。
func (l *Log) At(seq uint64) (gm.Record, bool) {
	if seq == 0 || seq > uint64(len(l.records)) {
		return gm.Record{}, false
	}
	return l.records[seq-1], true
}

// Usage 是離上限多近：每一類各自用掉的比例，取最大的那一個（1 是滿了）。
func (l *Log) Usage() float64 {
	used := 0.0
	for k, c := range caps {
		used = max(used, float64(l.count[k])/float64(c.max))
	}
	return used
}

// Next 檢查 r 能不能接在最後一筆後面，能就回接好的那一筆（填好 Seq、Prev、Hash），但還不收；收是 Add。
// 分成兩步，檔案版才能先寫進磁碟、寫成功了才算數。
func (l *Log) Next(r gm.Record) (gm.Record, error) {
	last := l.Last()
	if r.Seq != 0 && r.Seq != last.Seq+1 {
		return gm.Record{}, fmt.Errorf("要寫成第 %d 筆，現在已經有 %d 筆：%w", r.Seq, last.Seq, gm.ErrStale)
	}
	if err := l.admit(r); err != nil {
		return gm.Record{}, err
	}
	if k := kindOf(r.Action); l.count[k] >= caps[k].max && !l.commands[r.Command].intent {
		return gm.Record{}, fmt.Errorf("稽核紀錄已有 %d 筆%s：%w", l.count[k], caps[k].name, gm.ErrStoreFull)
	}
	r.Seq = last.Seq + 1
	r.Roles = slices.Clone(r.Roles)
	return gm.Chain(last.Hash, r), nil
}

// admit 檢查指令編號：意圖只能是第一筆，有了結果就不再收。
func (l *Log) admit(r gm.Record) error {
	seen := l.commands[r.Command]
	if seen.result || (r.Outcome == gm.OutcomeApplying && seen.intent) {
		return fmt.Errorf("指令 %q：%w", r.Command, gm.ErrDuplicateCommand)
	}
	return nil
}

// Add 收一筆接好的紀錄。序號、前一筆的雜湊、自己的雜湊與指令編號都要對，不對就是紀錄壞了（gm.ErrCorrupt），不收。
// 不看筆數上限：已經寫下的紀錄一定讀得回來。
func (l *Log) Add(r gm.Record) error {
	last := l.Last()
	switch {
	case r.Seq != last.Seq+1:
		return fmt.Errorf("第 %d 筆的序號是 %d：%w", last.Seq+1, r.Seq, gm.ErrCorrupt)
	case r.Prev != last.Hash:
		return fmt.Errorf("第 %d 筆接的不是前一筆：%w", r.Seq, gm.ErrCorrupt)
	case gm.Chain(last.Hash, r).Hash != r.Hash:
		return fmt.Errorf("第 %d 筆的內容和雜湊不符：%w", r.Seq, gm.ErrCorrupt)
	}
	if err := l.admit(r); err != nil {
		return fmt.Errorf("第 %d 筆：%w：%w", r.Seq, gm.ErrCorrupt, err)
	}
	if l.commands == nil {
		l.commands = map[gm.CommandID]phase{}
	}
	seen := l.commands[r.Command]
	if r.Outcome == gm.OutcomeApplying {
		seen.intent = true
	} else {
		seen.result = true
	}
	l.commands[r.Command] = seen
	l.count[kindOf(r.Action)]++
	l.records = append(l.records, Clone(r))
	return nil
}

// List 見 gm.Audit.List。
func (l *Log) List(f gm.Filter) ([]gm.Record, error) {
	if f.Limit < 0 || f.Last < 0 {
		return nil, fmt.Errorf("筆數 %d、%d：%w", f.Limit, f.Last, gm.ErrInvalid)
	}
	rs := l.records
	if f.Last > 0 && f.Last < len(rs) {
		rs = rs[len(rs)-f.Last:]
	}
	var out []gm.Record
	for _, r := range rs {
		if f.Limit > 0 && len(out) == f.Limit {
			break
		}
		if l.match(r, f) {
			out = append(out, Clone(r))
		}
	}
	return out, nil
}

func (l *Log) match(r gm.Record, f gm.Filter) bool {
	return r.Seq > f.After &&
		(!f.Requests || r.Event != "") &&
		(!f.Dangling || (r.Outcome == gm.OutcomeApplying && !l.commands[r.Command].result)) &&
		(f.Command == "" || r.Command == f.Command) &&
		(f.Request == "" || r.Request == f.Request) &&
		(f.Player == "" || r.Input.Player == f.Player) &&
		(f.Actor == "" || r.Actor == f.Actor) &&
		(f.Action == "" || r.Action == f.Action)
}

// Clone 是 r 的副本：改了它不影響存著的那一筆。
func Clone(r gm.Record) gm.Record {
	r.Roles = slices.Clone(r.Roles)
	return r
}
