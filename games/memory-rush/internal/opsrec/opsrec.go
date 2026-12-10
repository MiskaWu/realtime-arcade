// Package opsrec 是營運統計的逐筆紀錄（platform/opsmetrics/SPEC.md §6.2、§6.3；裁決 docs/decisions/2026-12-10-M-01.md）：
// 房間在對局中組出，儲存跟著局終結果寫入，opsstats 讀回來算統計。只有型別與對照表，不依賴任何其他層。
//
// 結算鍵是（玩家, （場次, 用戶端序號））；一位玩家一場只坐一個座位，所以場次 + 座位 + 用戶端序號就是結算鍵。
// 遊戲那一側（結算、退款）由房間從命中與到期事件組出；帳本那一側（分錄）由 sim 的籌碼帳在每個動作裡寫下。
// 兩側在同一個交易寫入，但來自不同的程式路徑（SPEC §6.3：從同一份紀錄算兩次不算對帳）。
package opsrec

import "github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"

// TickMS 是一個 tick 的毫秒數：紀錄的時刻 = 開局時刻 + tick × TickMS。
const TickMS = 1000 / rules.TickRateHz

// EntryKind 是帳本分錄的種類（SPEC §6.3 分錄種類表）。
type EntryKind uint8

// 分錄種類；值寫進資料庫，不得改。
const (
	EntryWager  EntryKind = 1 // 押注：開火時從玩家籌碼扣進保管（押注類）
	EntryPayout EntryKind = 2 // 派彩：真擊殺時入帳 bet × M（結果類）
	EntryLose   EntryKind = 3 // 輸：未擊殺或擊殺假貨（結果類，不進任何帳本值）
	EntryRefund EntryKind = 4 // 純退款：子彈逾時或局終仍在飛（結果類）
)

// Settlement 是一次命中的結算紀錄：押注開出結果（擊殺、未擊殺、假貨）。
type Settlement struct {
	Seat      uint8
	ClientSeq uint32
	AtMS      int64  // 結算事件的時刻：開局時刻 + 命中那一 tick × TickMS
	Bet       uint64 // 押注
	Payout    uint64 // 派彩（未擊殺與假貨是 0）
	Target    string // 下注種類：BetType(目標種類)
	Build     string // 寫入行程的部署版本
}

// Refund 是一顆未命中子彈的退款紀錄（逾時或局終仍在飛）。
type Refund struct {
	Seat      uint8
	ClientSeq uint32
	AtMS      int64 // 退款決定的時刻
	Amount    uint64
	Build     string
}

// LedgerEntry 是一筆帳本分錄：籌碼帳的一次變動。
type LedgerEntry struct {
	Seat      uint8
	ClientSeq uint32
	AtMS      int64 // 分錄自己的時刻（孤兒用它歸桶）
	Kind      EntryKind
	Amount    uint64
	Build     string
}

// Records 是一場的營運紀錄。
type Records struct {
	Settlements []Settlement
	Refunds     []Refund
	Ledger      []LedgerEntry
}

// betTypes 是每種目標的下注種類代號（SPEC §6.1：同一種目標每單位押注的派彩分佈相同，不能合成一個）。索引 = Kind。
var betTypes = [rules.NumKinds + 1]string{"", "memory-card", "memory-module", "ssd", "refurb", "gpu-boss"}

// BetType 回傳目標種類的下注種類代號；不認得的種類回空字串。
func BetType(k rules.Kind) string {
	if k < 1 || int(k) > rules.NumKinds {
		return ""
	}
	return betTypes[k]
}
