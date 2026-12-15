// Package settle 是老虎機的結算（docs/spec/game-rules.md §6、§8）：扣注、開獎、派彩、記錄是一個不可分割的操作，
// 同一個（玩家、局號）最多結算一次。種子期的啟用與未確認的局也在這裡，因為它們和結算共用同一份狀態。
// 每個操作是一個純決定：讀快照、算出 Change 與回覆；Store 負責把 Change 一次寫入。
package settle

import (
	"context"
	"errors"
	"time"
)

// ErrNoAccount 代表玩家還沒開戶（沒有先呼叫 Open）。
var ErrNoAccount = errors.New("玩家還沒開戶")

// ErrUnknownVersion 代表種子期的版本不在這次載入的清單裡（例如換版重啟後資料還在）。
var ErrUnknownVersion = errors.New("種子期的版本沒有載入")

// Combo 是版本組合（game-rules §1）：承諾涵蓋它，種子期內固定。
type Combo struct {
	Hash  [32]byte // 版本雜湊
	Rules uint32   // rules_version
}

// Version 是一個 RTP 版本。
type Version struct {
	ID    string
	RTP   string // 既約分數，例如 24/25
	Combo Combo
}

// Pending 是待啟用的種子：已公開承諾、還沒配上玩家種子。
type Pending struct {
	Seed    [32]byte
	Commit  [32]byte
	Version Version
}

// Epoch 是一個已啟用的種子期。
type Epoch struct {
	ID         uint64 // 這位玩家在這一款的第幾期，1 起
	Seed       [32]byte
	Commit     [32]byte
	ClientSeed string
	Version    Version
	NextNonce  uint64
}

// Account 是一位玩家在這一款的狀態；唯讀的快照，改動一律產生新的一份。
type Account struct {
	Balance     int64
	Active      *Epoch // nil = 還沒啟用過種子
	Pending     Pending
	Revealed    *[32]byte   // 上一期揭露的 server_seed（ActivateSeed 的冪等重送要帶回）
	Unacked     string      // 未確認的局號；空字串 = 沒有
	Activations []time.Time // 最近一分鐘的換種子時間（速率上限）
	Meter       Meter       // 跨局收集條；沒有收集條的款式永遠是零值（game-rules §9.4）
}

// Meter 是一條跨局收集條（game-rules §9.4）：每（玩家、款式）一份，和種子狀態放在一起、一起寫入，但不屬於任何種子期；
// 換種子、版本切換、換線注、維護都不動它。
type Meter struct {
	Cells  int    // 格數
	Banked int64  // 存量（積分）
	Last   string // 最後一局的局號；還沒玩過是空字串
}

// Win 是一條中獎線。
type Win struct {
	Line       int
	Symbol     string // 符號 id
	Count      int
	Multiplier int64
	Amount     int64
}

// Sub 是免費遊戲的一轉（子局）。
type Sub struct {
	Index  int // 轉次，1 起
	Stops  []int
	Window []string
	Wins   []Win   // 贏分已乘上免費遊戲的倍數
	Values []int64 // 鎖定重轉這一轉結束時每格的面額（線注倍數，與盤面對齊、空格 0）；免費遊戲是 nil（game-rules §9.2）
}

// Round 是局紀錄（game-rules §9）。寫入後不再改變；確認另記為 Ack。
type Round struct {
	ID            string
	Title         string
	Version       Version
	LineBet       int64
	TotalBet      int64
	EpochID       uint64
	Commit        [32]byte
	ClientSeed    string
	Nonce         uint64
	Stops         []int
	Window        []string // 盤面的符號 id：第 1 輪由上到下，再第 2 輪…
	Wins          []Win    // 基本局的贏分（含 scatter 那一筆；鎖定重轉的收集與滿盤獎也在這裡）
	Values        []int64  // 鎖定重轉觸發時每格的面額（線注倍數，與盤面對齊、空格 0）；沒有觸發時是 nil（game-rules §9.2）
	Subs          []Sub    // 免費遊戲或鎖定重轉的每一轉；都沒有時是空的（game-rules §9.1、§9.2）
	TotalWin      int64    // 基本局加全部子局，再加收集條的付出
	BalanceBefore int64
	BalanceAfter  int64
	At            time.Time
	// 收集條（game-rules §9.4）：沒有收集條的款式全是空的。局前的 Last 是上一局的局號，局後的 Last 是這一局。
	MeterBefore *Meter
	MeterAfter  *Meter
	MeterDrops  int   // 盤面上收集符號的格數
	MeterPaid   int64 // 滿格時付出的積分（含在 TotalWin）；沒滿是 0
}

// Entry 是一筆分錄：Amount 從 From 移到 To，恆為正。
type Entry struct {
	From, To string
	Amount   int64
	Round    string    // 局號；開戶發放與記憶體儲存併起來的舊局是空字串
	At       time.Time // 寫入的時刻（局的分錄等於局的時刻）；記憶體儲存併起來的舊局是零值
}

// 帳戶名稱。平台帳戶是發放的來源，它的負餘額就是發出的總積分。
const platformAccount = "platform"

func playerAccount(player string) string { return "player/" + player }
func houseAccount(title string) string   { return "house/" + title }

// Snapshot 是一個操作讀到的狀態。
type Snapshot struct {
	Account *Account // nil = 還沒開戶
	Round   *Round   // 操作指定的局號已有的紀錄
	Unacked *Round   // 未確認的那一局
	// Forgotten：操作指定的局號結算過，但紀錄已經修剪掉（記憶體儲存只留最近的局）。拿不回原結果，結算一律拒絕。
	Forgotten bool
	// Full：這位玩家記住的局號已到儲存的上限，不能再開新局。
	Full bool
}

// Change 是一個操作的全部寫入，由 Store 一次生效。
type Change struct {
	Account *Account // nil = 不改
	Round   *Round
	Entries []Entry
	Ack     string // 要記 Ack 的局號
	Ended   *Epoch // 這次結束、從此揭露 server_seed 的種子期
}

// HistoryRow 是紀錄頁的一列。
type HistoryRow struct {
	Round Round
	Acked bool
	Seed  *[32]byte // 所屬種子期已揭露時的 server_seed
}

// Store 保存一款老虎機的帳戶、局紀錄與分錄。
type Store interface {
	// Update 讀這位玩家的快照、呼叫 fn、把回傳的 Change 一次寫入。同一位玩家的 Update 互斥；
	// fn 回錯誤或寫入失敗時什麼都不改。roundID 空字串代表這個操作不指定局號。
	Update(ctx context.Context, player, roundID string, fn func(Snapshot) (Change, error)) error
	// History 由新到舊回傳最多 limit 局。
	History(ctx context.Context, player string, limit int) ([]HistoryRow, error)
}

// Journal 收下每一次生效寫入的局紀錄與分錄（platform/opsmetrics/SPEC.md §6、§9 第 3 項）：統計只從它算。
// 記憶體儲存會修剪舊局、移除最久沒動的玩家，統計紀錄不跟著刪，所以兩者分開；和帳戶、局紀錄在同一個操作內寫入。
// round 是 nil 表示這次寫入沒有新的局（例如開戶發放）。實作不得保留或修改傳進來的切片。
type Journal interface {
	Record(player string, round *Round, entries []Entry)
}
