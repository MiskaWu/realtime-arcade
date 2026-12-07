// Package rules 是 games/memory-rush/docs/spec/game-rules.md 數值表的程式版。規格是唯一來源：
// 改這裡之前先走 /spec-change（改規格 → 改常數 → 重產黃金重播），並把 RulesVersion 加一。
package rules

// RulesVersion 見 game-rules §13。
const RulesVersion = 1

// 時間與一局流程（§2）。
const (
	TickRateHz       = 20
	TickMillis       = 50
	RoundTicks       = 1800
	BossTick         = 1200
	CountdownTicks   = 60
	SnapshotInterval = 20
)

// 座位與帳本（§4、§10）。
const (
	Seats         = 4
	StartingChips = 1000
	TotalChips    = Seats * StartingChips
)

// 座標與定點（§3）。
const (
	FP         = 256
	FieldWPx   = 1600
	FieldHPx   = 900
	FieldW     = FieldWPx * FP
	FieldH     = FieldHPx * FP
	AngleUnits = 4096
	TrigScale  = 16384
)

// 子彈（§4）。
const (
	BulletSpeed    = 45 * FP // 子單位／tick
	BulletLifetime = 160
	BulletHitPadPx = 6
	FireCooldown   = 4
)

// 路徑（§5）。
const (
	PathSegments = 32 // K
	NormalPaths  = 24
	BossPaths    = 4
	TotalPaths   = NormalPaths + BossPaths
	WaveInterval = 10
)

// RefurbFakePPM 是翻新貨為假貨的機率（§7）。
const RefurbFakePPM = 200_000

// Kind 是目標種類；數值與 proto TargetKind 相同，索引 = Kind - 1。
type Kind uint8

// 目標種類（§5）。
const (
	KindMemoryCard   Kind = 1
	KindMemoryModule Kind = 2
	KindSSD          Kind = 3
	KindRefurb       Kind = 4
	KindGPUBoss      Kind = 5
	NumKinds              = 5
)

// KindSpec 是 §5 表格的一列。
type KindSpec struct {
	Multiplier uint64 // 標示倍率 M
	KillPPM    uint64 // 擊殺門檻
	RadiusPx   int64
	PathTicks  int64 // 路徑時長 D
	Weight     uint64
	MinCount   uint64
	MaxCount   uint64
	Interval   uint32 // 成員間隔（tick）
}

// Kinds 以 Kind 為索引（0 不用）。
var Kinds = [NumKinds + 1]KindSpec{
	{},
	{Multiplier: 2, KillPPM: 480_000, RadiusPx: 22, PathTicks: 280, Weight: 40, MinCount: 3, MaxCount: 5, Interval: 6},
	{Multiplier: 5, KillPPM: 192_000, RadiusPx: 30, PathTicks: 240, Weight: 30, MinCount: 1, MaxCount: 2, Interval: 12},
	{Multiplier: 10, KillPPM: 96_000, RadiusPx: 26, PathTicks: 120, Weight: 18, MinCount: 1, MaxCount: 1},
	{Multiplier: 30, KillPPM: 40_000, RadiusPx: 28, PathTicks: 200, Weight: 12, MinCount: 1, MaxCount: 1},
	{Multiplier: 100, KillPPM: 9_600, RadiusPx: 70, PathTicks: 400, MinCount: 1, MaxCount: 1},
}

// BossTicks 是 Boss 固定進場的 tick（§5）。
var BossTicks = [3]uint32{1200, 1400, 1600}

// MaxMemberOffset 是一般波次成員最晚的進場偏移（記憶卡 4 × 6）。
const MaxMemberOffset = 24

// ValidBet 回報押注是否合法（§4）。
func ValidBet(bet uint32) bool { return bet == 1 || bet == 2 || bet == 5 }

// Muzzle 是座位砲口（像素，§4）。
var Muzzle = [Seats][2]int64{{400, 870}, {1200, 870}, {400, 30}, {1200, 30}}

// AngleRange 是座位合法角度範圍（含兩端，§4）。
var AngleRange = [Seats][2]uint32{{2162, 3982}, {2162, 3982}, {114, 1934}, {114, 1934}}

// PRF 串流（§6）。
const (
	StreamSpawn       byte = 1
	StreamFake        byte = 2
	StreamRoll        byte = 3
	StreamMarketNoise byte = 4
	StreamMarketEvent byte = 5
	StreamBoss        byte = 6
)

// 行情（§8）。
const (
	MarketBase       = 100_000_000
	MarketRampTicks  = 40
	PriceMin         = 2000
	PriceMax         = 80000
	PriceOne         = 10000
	MarketMinEvents  = 3
	MarketEventSpan  = 3 // E = 3 + uniform(·, 3)
	EventStartMin    = 200
	EventStartSpan   = 1400
	EventCutPPM      = 600_000
	CutMagnitudeMin  = 3000
	CutMagnitudeSpan = 5001
	CxlMagnitudeMin  = 2000
	CxlMagnitudeSpan = 2001
)

// MarketDrift 與 MarketAmp 以 Kind - 1 為索引（ppm／tick）。
var (
	MarketDrift = [NumKinds]int64{150, 320, 260, 80, 380}
	MarketAmp   = [NumKinds]int64{1000, 1500, 2000, 4000, 1200}
)

// Phase 與 proto RoomPhase 數值相同。
type Phase uint8

// 房間階段（§2）。
const (
	PhaseWaiting   Phase = 1
	PhaseCountdown Phase = 2
	PhasePlaying   Phase = 3
	PhaseBoss      Phase = 4
	PhaseSettling  Phase = 5
	PhaseClosed    Phase = 6
)

// RejectReason 與 proto RejectReason 數值相同。
type RejectReason uint8

// 開火被拒原因。
const (
	RejectRateLimited       RejectReason = 1
	RejectInsufficientChips RejectReason = 2
	RejectInvalidBet        RejectReason = 3
	RejectInvalidAngle      RejectReason = 4
	RejectNotPlaying        RejectReason = 5
	RejectStaleSeq          RejectReason = 6
)

// NewsKind 與 proto NewsKind 數值相同。
type NewsKind uint8

// 行情事件種類。
const (
	NewsProductionCut NewsKind = 1
	NewsOrderCancel   NewsKind = 2
)
