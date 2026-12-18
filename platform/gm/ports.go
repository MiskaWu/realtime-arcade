package gm

import "context"

// GameID 是遊戲代號，例如 baccarat。
type GameID string

// PlayerID 是玩家在某款遊戲裡的識別碼。
type PlayerID string

// OperatorID 是 GM 帳號。
type OperatorID string

// CommandID 是呼叫端替每一道指令產生的冪等鍵：同一個編號只生效一次。
type CommandID string

// RequestID 是一筆待核准的申請；就是提出它的那一道指令的編號。
type RequestID string

// Audit 是稽核紀錄：只能附加、只能讀。沒有修改與刪除的方法，這是刻意的（驗收 G3）。
type Audit interface {
	// Append 附加一筆，回傳存下來的樣子（Seq、Prev、Hash 由它依 Chain 填）。
	// 同一個指令編號最多兩筆：一筆意圖（Outcome 為 OutcomeApplying，只能是第一筆）與一筆結果。
	// 違反時回 ErrDuplicateCommand，不附加：意圖之前已經有紀錄、或這個編號已經有結果。
	// r.Seq 不是 0 時，是「這一筆只能是第 Seq 筆」：已經有別的紀錄先寫進來就回 ErrStale、不附加。照讀到的紀錄做了判斷的人帶著它，
	// 判斷與寫入之間插進別的紀錄時（換版時兩份服務同時在跑）就知道要重新判斷。
	Append(ctx context.Context, r Record) (Record, error)
	// List 依 Seq 由小到大列出符合條件的紀錄；回的是副本。別份服務寫進同一份紀錄的也看得到。
	List(ctx context.Context, f Filter) ([]Record, error)
}

// Filter 是列稽核紀錄的條件；零值的欄位不過濾。
type Filter struct {
	Command  CommandID
	Request  RequestID
	Player   PlayerID
	Actor    OperatorID // 只列這個帳號做的
	Action   Action     // 只列這個動作
	Requests bool       // 只列申請的進展：提出、核准、駁回與套用的紀錄（Event 不是空的）
	Dangling bool       // 只列懸著的意圖：決定要記帳、同一個指令編號還沒有結果的那一筆
	After    uint64     // 只列 Seq 大於它的
	Limit    int        // 0 是不限
	Last     int        // 只看最後幾筆（其他條件在這幾筆裡過濾）；0 是全部
}
