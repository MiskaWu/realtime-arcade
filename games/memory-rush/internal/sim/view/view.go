// Package view 是一個座位看得到的公開資訊（game-rules §11）：等同用戶端收到的內容，沒有種子、沒有真假。
// games/memory-rush/internal/botai 只能 import 本套件（depguard botai-public-only），所以 bot 需要的規則與幾何都從這裡轉出。
package view

import (
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// 以下別名轉出給 bot 使用，bot 不必 import sim 的內部套件。
type (
	// Kind 是目標種類。
	Kind = rules.Kind
	// Point 是定點數座標。
	Point = geom.Point
	// Phase 是對局階段。
	Phase = rules.Phase
)

// Target 是場上目標的公開資訊。
type Target struct {
	ID        uint32
	Kind      Kind
	PathID    uint16
	SpawnTick uint32
}

// View 是座位 Seat 在 Tick 的公開視圖。Targets 由產生者重複使用，呼叫端不可保留。
type View struct {
	Tick          uint32
	Phase         Phase
	Seat          uint8
	Chips         uint64
	NextFireTick  uint32
	LastClientSeq uint32
	Prices        [rules.NumKinds]uint32
	Targets       []Target
}

// 公開規則常數。
const (
	FP           = rules.FP
	FieldW       = rules.FieldW
	FieldH       = rules.FieldH
	FireCooldown = rules.FireCooldown
	PriceOne     = rules.PriceOne
	KindGPUBoss  = rules.KindGPUBoss
	KindRefurb   = rules.KindRefurb

	PhaseCountdown = rules.PhaseCountdown
	PhasePlaying   = rules.PhasePlaying
	PhaseBoss      = rules.PhaseBoss
)

// Playing 回報該階段是否可開火。
func Playing(p Phase) bool { return p == rules.PhasePlaying || p == rules.PhaseBoss }

// KindInfo 是一種目標的公開規格。
type KindInfo struct {
	Multiplier uint64
	KillPPM    uint64
	RadiusPx   int64
	PathTicks  int64
}

// Info 回傳種類 k 的公開規格。
func Info(k Kind) KindInfo {
	s := rules.Kinds[k]
	return KindInfo{Multiplier: s.Multiplier, KillPPM: s.KillPPM, RadiusPx: s.RadiusPx, PathTicks: s.PathTicks}
}

// TargetPos 是目標在 tick 的位置（子單位）。
func TargetPos(t *Target, tick int64) Point {
	return geom.TargetPos(t.PathID, t.Kind, tick-int64(t.SpawnTick))
}

// Alive 回報目標在 tick 是否還在路徑上。
func Alive(t *Target, tick int64) bool {
	age := tick - int64(t.SpawnTick)
	return age >= 0 && age < rules.Kinds[t.Kind].PathTicks
}

// Muzzle 是座位砲口（子單位）。
func Muzzle(seat uint8) Point { return geom.MuzzleSub(seat) }

// BulletPos 是座位以角度 angle 開火、年齡 n tick 的子彈位置（子單位，已摺疊）。
func BulletPos(seat uint8, angle uint32, n int64) Point { return geom.BulletPos(seat, angle, n) }

// Velocity 是角度的每 tick 位移（子單位）。
func Velocity(angle uint32) (int64, int64) { return geom.Velocity(angle) }

// AngleRange 回傳座位合法角度（含兩端）。
func AngleRange(seat uint8) (lo, hi uint32) {
	r := rules.AngleRange[seat]
	return r[0], r[1]
}

// AngleUnits 是一圈的角度單位數。
const AngleUnits = rules.AngleUnits

// Cos 是 Q14 的餘弦查表（Sin 同理）。
func Cos(a uint32) int64 { return int64(geom.CosQ14[a%rules.AngleUnits]) }

// Sin 是 Q14 查表。
func Sin(a uint32) int64 { return int64(geom.SinQ14[a%rules.AngleUnits]) }
