package backoffice

import (
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// GameStatus 是一款遊戲在公開頁上的狀態（SPEC §4「後台的顯示狀態」加上 §11 的開關）。
// 不是 StatusOK 的遊戲在公開頁上沒有任何數字。
type GameStatus int

// 公開頁上的遊戲狀態。
const (
	StatusOK              GameStatus = iota // 可公開，顯示數字
	StatusClosed                            // 公開演練列的開關關閉（預設）
	StatusVersionMismatch                   // 介面版本不符
	StatusRegressed                         // 界線倒退，等人工清除
	StatusConfigError                       // 設定錯誤：上線日晚於開放時刻，或上線日之前有資料
	StatusUnavailable                       // 這次刷新有查詢失敗，不沿用上一次的判斷
	StatusNotYet                            // 完整界線不晚於開放時刻（含遊戲回 0：不提供界線）
)

// RangeKey 是訪客能挑的時間範圍（白名單，SPEC §11「查詢形狀用白名單」）。
type RangeKey string

// 三個時間範圍：近 24 小時、近 7 天、開放以來（最多 366 天）。
const (
	Range24h RangeKey = "24h"
	Range7d  RangeKey = "7d"
	RangeAll RangeKey = "all"
)

// Ranges 是白名單，依頁面上的順序。
var Ranges = []RangeKey{Range24h, Range7d, RangeAll}

// View 是一次刷新的結果；公開頁只從這裡讀。
type View struct {
	GeneratedAt time.Time
	Games       []GameView
	// Demo 是這次刷新至少有一款的資料來自示範用的用戶端（statsapi.Synthetic），頁面要標明不是實際營運數字。
	Demo bool
	// DeployedBuild 是預備環境用「本次部署的版本」當允許版本時的那個版本（SPEC §11 預備環境的寫法）；頁面照實寫明。手填清單時是空字串。
	DeployedBuild string
}

// GameView 是一款遊戲。
type GameView struct {
	ID            string
	Name          string
	Status        GameStatus
	CompleteUntil int64 // 這次刷新用的 C（SPEC §11）；Status 不是 OK 時為 0
	Ranges        map[RangeKey]*RangeView
	Sources       map[string][]*opsv1.MetricSource // 只放公開頁用到的欄位；鍵是「訊息名.欄位名」，同一欄位可以列多筆
	MemoryStore   bool                             // 統計只在伺服器記憶體裡（GameConfig.MemoryStore）；頁面寫明重啟後從零重算
}

// RangeView 是一個時間範圍。
type RangeView struct {
	FromUnixMs, ToUnixMs int64
	EconQuery, OpsQuery  string // 後台送出的查詢（protojson），點開數字時顯示（F1）
	Drills               []DrillView
}

// DrillView 是一次公開的演練（只有 bot，SPEC §11）。
type DrillView struct {
	DrillID     string
	WagerTotal  int64
	PayoutTotal int64
	RefundTotal int64
	HasOps      bool
	Rounds      uint64
	OnlinePeak  uint32
	OnlineAvg   float64
	SampleCount uint64
	RTP         []RTPRow
}

// RTPRow 是一個（RTP 版本, 下注種類）。
type RTPRow struct {
	RTPVersion  string
	BetType     string
	WagerTotal  int64
	PayoutTotal int64
	ReturnTotal int64 // 回報總額（SPEC §6.1）：遊戲沒帶時等於派彩
	ByReturn    bool  // 遊戲帶了回報總額：實際 RTP 以回報計，畫面註明
	Settlements uint64
	Actual      float64 // 回報 ÷ 押注
	Theoretical *opsv1.TheoreticalRtp
	Band        *Band
	Verdict     Verdict
	Missing     string // 判定是 VerdictNotProvided 時，遊戲標沒提供的那一欄（「訊息名.欄位名」）
}
