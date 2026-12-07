// Package geom 是 sim 的純函式幾何：三角查表、子彈位置（鏡射摺疊）、目標路徑。
// 公式與 game-rules §3–§5 一字不差；前端 games/memory-rush/web/src/state 有逐位元相同的實作，以共用向量測試。
package geom

import (
	"encoding/json"
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/shared"
)

//go:generate go run ../../../cmd/gentables -trig trig_table.go -paths ../../../shared/paths.json -trigjson ../../../shared/trig.json

// Point 是子單位座標（1 px = 256）。
type Point struct{ X, Y int64 }

// Fold 是鏡射摺疊：m = u mod 2L（歐幾里得餘數）；m ≤ L ? m : 2L − m。
func Fold(u, l int64) int64 {
	m := u % (2 * l)
	if m < 0 {
		m += 2 * l
	}
	if m <= l {
		return m
	}
	return 2*l - m
}

// Velocity 是角度 a 的子彈每 tick 位移（向零截斷）。
func Velocity(angle uint32) (vx, vy int64) {
	a := angle % rules.AngleUnits
	vx = rules.BulletSpeed * int64(CosQ14[a]) / rules.TrigScale
	vy = rules.BulletSpeed * int64(SinQ14[a]) / rules.TrigScale
	return vx, vy
}

// MuzzleSub 是座位砲口（子單位）。
func MuzzleSub(seat uint8) Point {
	m := rules.Muzzle[seat]
	return Point{m[0] * rules.FP, m[1] * rules.FP}
}

// BulletUnfolded 是未摺疊的子彈位置（年齡 n tick）。
func BulletUnfolded(seat uint8, angle uint32, n int64) Point {
	vx, vy := Velocity(angle)
	m := MuzzleSub(seat)
	return Point{m.X + vx*n, m.Y + vy*n}
}

// BulletPos 是年齡 n tick 的子彈位置（場內，已摺疊）。
func BulletPos(seat uint8, angle uint32, n int64) Point {
	u := BulletUnfolded(seat, angle, n)
	return Point{Fold(u.X, rules.FieldW), Fold(u.Y, rules.FieldH)}
}

// AngleValid 回報角度是否在座位合法範圍內。
func AngleValid(seat uint8, angle uint32) bool {
	r := rules.AngleRange[seat]
	return angle >= r[0] && angle <= r[1]
}

// Paths 是 shared/paths.json 的解析結果：28 條路徑，各 K+1 個航點。
var Paths [rules.TotalPaths][rules.PathSegments + 1]Point

func init() {
	if err := loadPaths(shared.PathsJSON); err != nil {
		panic(err)
	}
}

func loadPaths(data []byte) error {
	var pf struct {
		Segments int          `json:"segments"`
		Paths    [][][2]int64 `json:"paths"`
	}
	if err := json.Unmarshal(data, &pf); err != nil {
		return fmt.Errorf("parse paths.json: %w", err)
	}
	if pf.Segments != rules.PathSegments || len(pf.Paths) != rules.TotalPaths {
		return fmt.Errorf("paths.json: segments=%d paths=%d: %w", pf.Segments, len(pf.Paths), errBadPaths)
	}
	for i, p := range pf.Paths {
		if len(p) != rules.PathSegments+1 {
			return fmt.Errorf("paths.json: path %d has %d waypoints: %w", i, len(p), errBadPaths)
		}
		for j, wp := range p {
			Paths[i][j] = Point{wp[0], wp[1]}
		}
	}
	return nil
}

var errBadPaths = errorString("路徑檔格式不符")

type errorString string

func (e errorString) Error() string { return string(e) }

// TargetPos 是年齡 n tick 的目標位置（§5）；n 可等於 D（最後一個航點）。
func TargetPos(pathID uint16, kind rules.Kind, n int64) Point {
	d := rules.Kinds[kind].PathTicks
	if n < 0 {
		n = 0
	}
	if n > d {
		n = d
	}
	s := n * rules.PathSegments
	i := s / d
	r := s % d
	wp := &Paths[pathID]
	if r == 0 {
		return wp[i]
	}
	a, b := wp[i], wp[i+1]
	return Point{a.X + (b.X-a.X)*r/d, a.Y + (b.Y-a.Y)*r/d}
}
