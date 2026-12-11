package store

import (
	"context"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
)

// OpsMatch 是讀回來的一場：座位身分與這一場的全部營運紀錄（opsrec）。
type OpsMatch struct {
	ID           string
	RulesVersion int
	EndedAtMS    int64
	PlayerIDs    [4]string   // bot 為空
	Drills       [4]DrillTag // 座位玩家的演練身分；真人與補位 bot 是空的
	opsrec.Records
}

// DrillTag 是一位玩家的演練身分（platform/opsmetrics/SPEC.md §3）。
type DrillTag struct{ Drill, Cohort string }

// OpsReader 讀營運統計要的紀錄（opsstats 使用；裁決 D-2026-12-10-M-01 第 6 點）。
// 找出「有任何一筆紀錄的時刻、或結束時刻落在 [fromMS, toMS) 內」的每一場，依場次編號排序，一次一場連同那一場的全部紀錄交給 fn：
// 同一個結算鍵的紀錄都屬於同一場，所以歸屬到範圍內的資料一定都讀得到；找場與讀場不套維度過濾，也不用場的起訖裁剪。
// 同一次呼叫的資料來自同一個讀取點；fn 回錯誤就停下並原樣（包裝後）回傳。fn 拿到的 OpsMatch 只在呼叫期間有效。
// 回傳的是和資料同一個讀取點的完整界線（毫秒，SPEC §4；0 = 不提供界線）。
type OpsReader interface {
	EachOpsMatch(ctx context.Context, fromMS, toMS int64, fn func(*OpsMatch) error) (int64, error)
}

// touches 回報這一場有沒有任何一筆紀錄的時刻、或結束時刻落在 [fromMS, toMS) 內。
func (m *OpsMatch) touches(fromMS, toMS int64) bool {
	in := func(at int64) bool { return at >= fromMS && at < toMS }
	if in(m.EndedAtMS) {
		return true
	}
	for i := range m.Settlements {
		if in(m.Settlements[i].AtMS) {
			return true
		}
	}
	for i := range m.Refunds {
		if in(m.Refunds[i].AtMS) {
			return true
		}
	}
	for i := range m.Ledger {
		if in(m.Ledger[i].AtMS) {
			return true
		}
	}
	return false
}

// cloneRecords 複製一份營運紀錄（記憶體儲存不和呼叫端共用切片）。
func cloneRecords(r *opsrec.Records) opsrec.Records {
	return opsrec.Records{Settlements: slices.Clone(r.Settlements), Refunds: slices.Clone(r.Refunds), Ledger: slices.Clone(r.Ledger)}
}
