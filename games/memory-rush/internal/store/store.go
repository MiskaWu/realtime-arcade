// Package store 是持久層：記憶體版（本機與測試）與 PostgreSQL 版（pgx + sqlc）提供同一組方法（backend.md §5）。
package store

import (
	"errors"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
)

// 錯誤。
var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate")
	// ErrInvalidPlayer：演練與族群只給了一個（兩個要一起給，或都不給）。
	ErrInvalidPlayer = errors.New("玩家的演練與族群要一起給")
)

// Taipei 是排行榜「每日」的時區。台灣沒有日光節約，用固定時區就不依賴系統的 tzdata。
var Taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// Player 是訪客玩家。
type Player struct {
	ID, Name string
	// 演練身分（platform/opsmetrics/SPEC.md §3）：只有演練登入才有，兩個一起給；訪客兩個都是空的。統計靠它分出演練的 bot。
	Drill, Cohort string
}

// MatchPlayer 是一個座位的局終結果；bot 的 PlayerID 為空。
type MatchPlayer struct {
	Seat                           uint8
	PlayerID                       string
	Score, Chips, Wagered, PaidOut uint64
}

// PlayerSeat 是某位玩家在某一局的座位結果（演練對帳用，tools/gameday）。
type PlayerSeat struct {
	MatchID string
	MatchPlayer
}

// Match 是一局要落庫的內容。Replay 與 Result 是已編碼的 protobuf；Replay 為 nil 表示重播被背壓丟棄。
type Match struct {
	ID                 string
	RulesVersion       int
	Seed, Commit       [32]byte
	FinalHash          uint64
	StartedAt, EndedAt time.Time
	Players            [4]MatchPlayer
	Replay, Result     []byte
	Ops                opsrec.Records // 營運統計的逐筆紀錄，和局在同一次寫入落庫
}

// OpsFloorMS 是這一場統計資料最早的歸屬時刻（毫秒）：開局、結束與每一筆營運紀錄的時刻取最早的。
// 寫入守門與水位都用它（fence.go），兩邊的定義一定相同。
func (m *Match) OpsFloorMS() int64 {
	f := min(m.StartedAt.UnixMilli(), m.EndedAt.UnixMilli())
	for _, s := range m.Ops.Settlements {
		f = min(f, s.AtMS)
	}
	for _, r := range m.Ops.Refunds {
		f = min(f, r.AtMS)
	}
	for _, l := range m.Ops.Ledger {
		f = min(f, l.AtMS)
	}
	return f
}

// LeaderRow 是排行榜一列。
type LeaderRow struct {
	PlayerID, Name string
	BestScore      uint64
	MatchesPlayed  uint32
}

// Replay 是重播檔與局終結果（皆為 protobuf 位元組）。
type Replay struct {
	Log, Result []byte
}

// Day 回傳某時刻在台北時區的日期（YYYY-MM-DD）。
func Day(t time.Time) string { return t.In(Taipei).Format(time.DateOnly) }

// check 擋下演練與族群只給一個的玩家（資料庫另有同一條 CHECK）。
func (p Player) check() error {
	if (p.Drill == "") != (p.Cohort == "") {
		return ErrInvalidPlayer
	}
	return nil
}
