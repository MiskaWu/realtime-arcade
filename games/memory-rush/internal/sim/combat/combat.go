// Package combat 是命中判定與擲骰（game-rules §7）。它不得 import sim/market（定理 4，depguard 強制）。
//
// 命中判定是「相對運動的線段對圓掃掠」：以 [t, t+1] 內子彈位移 − 目標位移為線段，
// 對以目標在 tick 起點位置為圓心、半徑 = 目標半徑 + 6 px 的圓求最早交點。子彈在 tick 內碰牆反彈時，
// 依牆面把線段拆段（每軸一 tick 最多反彈一次，最多三段）。
//
// 整數規格（本套件定義，L2 黃金重播鎖定）：
//   - 時間以 1/65536 tick 為單位（TimeOne）。
//   - 掃掠以 1/64 px 為長度單位（子單位 ÷ 4，向零截斷），二次式的係數都在 int64 範圍內。
//   - 最早交點 s = (−b − isqrt(b² − a·c)) · 65536 / a（向零截斷）；起點已在圓內時 s = 0。
//
// 只有伺服器做碰撞（netcode §1），所以這份實作只需要在 Go 內確定，不需要前端逐位元一致。
package combat

import (
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// TimeOne 是一個 tick 的時間單位數。
const TimeOne = 1 << 16

// sweepShift 把子單位（1/256 px）轉成掃掠單位（1/64 px）。
const sweepDiv = 4

// NoHit 表示沒有命中。
const NoHit = int64(-1)

// Piece 是 tick 內子彈的一段直線運動（場內座標）。
type Piece struct {
	From, To int64      // 時間區間 [From, To]（1/65536 tick）
	Start    geom.Point // 子單位
	VX, VY   int64      // 每 tick 位移（子單位，已含反彈方向）
}

// Pieces 把年齡 n → n+1 的子彈運動拆成 1–3 段，寫進 out，回傳段數。
func Pieces(seat uint8, angle uint32, n int64, out *[3]Piece) int {
	vx, vy := geom.Velocity(angle)
	u0 := geom.BulletUnfolded(seat, angle, n)
	cuts := [4]int64{0, TimeOne, TimeOne, TimeOne}
	nc := 1
	if c, ok := crossing(u0.X, vx, rules.FieldW); ok {
		cuts[nc] = c
		nc++
	}
	if c, ok := crossing(u0.Y, vy, rules.FieldH); ok {
		cuts[nc] = c
		nc++
	}
	if nc == 3 && cuts[2] < cuts[1] {
		cuts[1], cuts[2] = cuts[2], cuts[1]
	}
	cuts[nc] = TimeOne
	count := 0
	for i := range nc {
		from, to := cuts[i], cuts[i+1]
		if to <= from {
			continue
		}
		mid := (from + to) / 2
		start := geom.Point{
			X: geom.Fold(u0.X+vx*from/TimeOne, rules.FieldW),
			Y: geom.Fold(u0.Y+vy*from/TimeOne, rules.FieldH),
		}
		out[count] = Piece{
			From: from, To: to, Start: start,
			VX: vx * foldDir(u0.X+vx*mid/TimeOne, rules.FieldW),
			VY: vy * foldDir(u0.Y+vy*mid/TimeOne, rules.FieldH),
		}
		count++
	}
	return count
}

// crossing 回傳 u0 → u0+v 跨過 L 的整數倍（牆面）的時間；沒有跨過回傳 false。
func crossing(u0, v, l int64) (int64, bool) {
	if v == 0 {
		return 0, false
	}
	u1 := u0 + v
	k0, k1 := floorDiv(u0, l), floorDiv(u1, l)
	if k0 == k1 {
		return 0, false
	}
	wall := k1 * l
	if v < 0 {
		wall = k0 * l
	}
	c := (wall - u0) * TimeOne / v
	if c <= 0 || c >= TimeOne {
		return 0, false
	}
	return c, true
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// foldDir 是摺疊座標對未摺疊座標的導數方向：m = u mod 2L，m < L 為 +1，否則 −1。
func foldDir(u, l int64) int64 {
	m := u % (2 * l)
	if m < 0 {
		m += 2 * l
	}
	if m < l {
		return 1
	}
	return -1
}

// Sweep 求一段子彈運動對一個目標的最早命中時間（1/65536 tick，絕對時間），沒有命中回傳 NoHit。
// t0、t1 是目標在 tick 起點與終點的位置；radius 是命中半徑（子單位）。
func Sweep(p *Piece, t0, t1 geom.Point, radius int64) int64 {
	tvx, tvy := t1.X-t0.X, t1.Y-t0.Y
	// 段起點時的目標位置
	tx := t0.X + tvx*p.From/TimeOne
	ty := t0.Y + tvy*p.From/TimeOne
	dx := (p.Start.X - tx) / sweepDiv
	dy := (p.Start.Y - ty) / sweepDiv
	wx := (p.VX - tvx) / sweepDiv
	wy := (p.VY - tvy) / sweepDiv
	r := radius / sweepDiv
	// 粗篩：段內相對位移有限，離太遠的直接略過，同時保證下面的乘積不溢位。
	if abs(dx) > r+abs(wx)+1 || abs(dy) > r+abs(wy)+1 {
		return NoHit
	}
	c := dx*dx + dy*dy - r*r
	if c <= 0 {
		return p.From
	}
	b := dx*wx + dy*wy
	if b >= 0 {
		return NoHit
	}
	a := wx*wx + wy*wy
	disc := b*b - a*c
	if disc < 0 || a == 0 {
		return NoHit
	}
	s := (-b - isqrt(disc)) * TimeOne / a
	if s > p.To-p.From {
		return NoHit
	}
	return p.From + s
}

// PointAt 是段內絕對時間 s 的子彈位置（子單位）。
func PointAt(p *Piece, s int64) geom.Point {
	dt := s - p.From
	return geom.Point{X: p.Start.X + p.VX*dt/TimeOne, Y: p.Start.Y + p.VY*dt/TimeOne}
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// isqrt 是 floor(√n)，n ≥ 0。
func isqrt(n int64) int64 {
	if n < 2 {
		return n
	}
	x := n
	y := (x + 1) / 2
	for y < x {
		x = y
		y = (x + n/x) / 2
	}
	return x
}

// HitRadius 是種類 k 的命中半徑（子單位）。
func HitRadius(k rules.Kind) int64 {
	return (rules.Kinds[k].RadiusPx + rules.BulletHitPadPx) * rules.FP
}

// Outcome 是一次命中的結算（game-rules §7）。
type Outcome uint8

// 命中結算的三種結果。
const (
	Miss Outcome = iota // 未擊殺：押注歸莊家
	Fake                // 擊殺翻新貨但是假貨：押注歸莊家
	Kill                // 真擊殺：派彩 bet × M
)

// Settle 是命中結算的唯一判定（sim 與 TestRTPExhaustive 共用）：
// rollPPM 低於該種的擊殺門檻才擊殺；翻新貨擊殺時再看 fakePPM，低於 200 000 為假貨。其他種類不看 fakePPM。
func Settle(rollPPM, fakePPM uint64, k rules.Kind) Outcome {
	switch {
	case rollPPM >= rules.Kinds[k].KillPPM:
		return Miss
	case k == rules.KindRefurb && fakePPM < rules.RefurbFakePPM:
		return Fake
	default:
		return Kill
	}
}

// RollPPM 是擊殺擲骰 ppm(prf(ROLL, bullet_id))（§6）。
func RollPPM(seed *fairness.Seed, bulletID uint32) uint64 {
	return fairness.PPM(fairness.PRF(seed, rules.StreamRoll, uint64(bulletID)))
}

// FakePPM 是翻新貨真假 ppm(prf(FAKE, target_id))（§6）；只由目標決定，擊殺時才揭曉。
func FakePPM(seed *fairness.Seed, targetID uint32) uint64 {
	return fairness.PPM(fairness.PRF(seed, rules.StreamFake, uint64(targetID)))
}
