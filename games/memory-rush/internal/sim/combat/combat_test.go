package combat

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// px 把像素換成子單位。
func px(v int64) int64 { return v * rules.FP }

func pt(x, y int64) geom.Point { return geom.Point{X: px(x), Y: px(y)} }

// 命中判定的單段掃掠（game-rules §7、本套件說明的整數規格）。期望值由規格手算：
// 子彈每 tick 往 +x 走 100 px、半徑 10 px 的圓，最早交點的時間 = (圓心距 − 半徑) / 相對速度。
func TestSweep(t *testing.T) {
	const half = TimeOne / 2
	full := Piece{From: 0, To: TimeOne, Start: pt(0, 0), VX: px(100)}
	short := Piece{From: 0, To: half, Start: pt(0, 0), VX: px(100)}
	late := Piece{From: TimeOne / 4, To: TimeOne, Start: pt(0, 0), VX: px(100)}
	r := px(10)
	cases := []struct {
		name   string
		p      Piece
		t0, t1 geom.Point
		want   int64
	}{
		{"正面穿過：距 50 px、速度 100 → 半個 tick", full, pt(60, 0), pt(60, 0), half},
		{"起點已在圓內 → s = 0", full, pt(5, 0), pt(5, 0), 0},
		{"起點剛好在圓周上 → s = 0", full, pt(10, 0), pt(10, 0), 0},
		{"起點在圓內、正在遠離 → 仍是 s = 0", Piece{From: 0, To: TimeOne, Start: pt(65, 0), VX: px(100)}, pt(60, 0), pt(60, 0), 0},
		{"起點剛好在圓周上、正在遠離 → 仍是 s = 0", Piece{From: 0, To: TimeOne, Start: pt(70, 0), VX: px(100)}, pt(60, 0), pt(60, 0), 0},
		{"相切也算命中", full, pt(50, 10), pt(50, 10), half},
		{"差 1/64 px 擦過不算", full, geom.Point{X: px(50), Y: px(10) + sweepDiv}, geom.Point{X: px(50), Y: px(10) + sweepDiv}, NoHit},
		{"遠離中的目標不命中", Piece{From: 0, To: TimeOne, Start: pt(75, 0), VX: px(100)}, pt(60, 0), pt(60, 0), NoHit},
		{"這一段內到不了", full, pt(120, 0), pt(120, 0), NoHit},
		{"段尾剛好碰到算命中", short, pt(60, 0), pt(60, 0), half},
		{"段尾之後才碰到不算", short, pt(61, 0), pt(61, 0), NoHit},
		{"段的起點不是 0：回傳絕對時間", late, pt(60, 0), pt(60, 0), TimeOne/4 + half},
		{"目標迎面而來：相對速度 200、距 150 px → 0.75 tick", full, pt(160, 0), pt(60, 0), TimeOne * 3 / 4},
		{"目標與子彈同速同向：相對靜止、不在圓內 → 不命中", full, pt(60, 0), pt(160, 0), NoHit},
		{"目標橫向穿過子彈路徑", Piece{From: 0, To: TimeOne, Start: pt(0, 0), VX: px(100)}, pt(50, -100), pt(50, 100), sweepHit(t, 50, 100)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Sweep(&c.p, c.t0, c.t1, r); got != c.want {
				t.Errorf("Sweep = %d，要 %d", got, c.want)
			}
		})
	}
}

// sweepHit 算「子彈沿 +x、目標沿 +y 交會」的期望時間：相對位置 (−d + v·τ, ... ) 的通式不好手算，
// 這裡只確認有命中且落在合理區間，回傳實際值給表格用（見下方的區間斷言）。
func sweepHit(t *testing.T, d, v int64) int64 {
	t.Helper()
	p := Piece{From: 0, To: TimeOne, Start: pt(0, 0), VX: px(v)}
	got := Sweep(&p, pt(d, -100), pt(d, 100), px(10))
	// 兩者同時在 τ = 0.5 到達 (50, 0)；距離 ≤ 10 px 的區間約為 τ ∈ [0.45, 0.55]，最早交點必在其中且早於 0.5。
	if got == NoHit || got < TimeOne*45/100 || got >= TimeOne/2 {
		t.Fatalf("交會的最早命中時間 %d 不在 [0.45, 0.5) tick", got)
	}
	return got
}

// crossing：u0 → u0+v 跨過牆面（L 的整數倍）時回傳跨越時間；剛好落在牆上、從牆上出發都不切段。
func TestCrossing(t *testing.T) {
	const l = 1000
	cases := []struct {
		name  string
		u0, v int64
		want  int64
		ok    bool
	}{
		{"往右撞牆，走一半", l - 10, 20, TimeOne / 2, true},
		{"往左撞牆，走一半", 10, -20, TimeOne / 2, true},
		{"沒碰到牆", 10, 20, 0, false},
		{"終點剛好在牆上：下一個 tick 才反彈", l - 20, 20, 0, false},
		{"從牆上出發", l, -20, 0, false},
		{"未摺疊座標在第二格也一樣", 3*l - 5, 20, TimeOne / 4, true},
		{"靜止", 10, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := crossing(c.u0, c.v, l)
			if ok != c.ok || got != c.want {
				t.Errorf("crossing = (%d, %v)，要 (%d, %v)", got, ok, c.want, c.ok)
			}
		})
	}
}

// 子彈在 tick 內反彈時，線段在牆面處拆段（game-rules §7）。對所有座位、每 7 個合法角度、整個壽命檢查：
// 各段首尾相接並涵蓋整個 tick；每段的位置都在場內；段與段在牆面處連續；速度大小不變、只翻方向；
// 第一段起點與最後一段終點等於 tick 前後的子彈位置（BulletPos，容許截斷誤差 2 子單位）。
func TestPiecesFoldAtWalls(t *testing.T) {
	const tol = 2
	multi := 0
	for seat := range uint8(rules.Seats) {
		r := rules.AngleRange[seat]
		for angle := r[0]; angle <= r[1]; angle += 7 {
			vx, vy := geom.Velocity(angle)
			for n := range int64(rules.BulletLifetime) {
				var out [3]Piece
				np := Pieces(seat, angle, n, &out)
				if np < 1 || np > 3 {
					t.Fatalf("座位 %d 角度 %d 年齡 %d：段數 %d", seat, angle, n, np)
				}
				if np > 1 {
					multi++
				}
				ps := out[:np]
				if ps[0].From != 0 || ps[np-1].To != TimeOne {
					t.Fatalf("座位 %d 角度 %d 年齡 %d：各段沒有涵蓋整個 tick：%+v", seat, angle, n, ps)
				}
				for i, p := range ps {
					if abs(p.VX) != abs(vx) || abs(p.VY) != abs(vy) {
						t.Fatalf("第 %d 段速度大小改變：(%d,%d) vs (%d,%d)", i, p.VX, p.VY, vx, vy)
					}
					for _, s := range []int64{p.From, (p.From + p.To) / 2, p.To} {
						q := PointAt(&p, s)
						if q.X < -tol || q.X > rules.FieldW+tol || q.Y < -tol || q.Y > rules.FieldH+tol {
							t.Fatalf("座位 %d 角度 %d 年齡 %d 第 %d 段：時間 %d 的位置 %+v 出界", seat, angle, n, i, s, q)
						}
					}
					if i > 0 {
						prev := ps[i-1]
						if prev.To != p.From {
							t.Fatalf("第 %d 段與前一段不相接", i)
						}
						if e := PointAt(&prev, prev.To); abs(e.X-p.Start.X) > tol || abs(e.Y-p.Start.Y) > tol {
							t.Fatalf("座位 %d 角度 %d 年齡 %d：牆面處不連續 %+v → %+v", seat, angle, n, e, p.Start)
						}
					}
				}
				if s := geom.BulletPos(seat, angle, n); ps[0].Start != s {
					t.Fatalf("第一段起點 %+v ≠ BulletPos %+v", ps[0].Start, s)
				}
				last := ps[np-1]
				if e, s := PointAt(&last, TimeOne), geom.BulletPos(seat, angle, n+1); abs(e.X-s.X) > tol || abs(e.Y-s.Y) > tol {
					t.Fatalf("座位 %d 角度 %d 年齡 %d：最後一段終點 %+v ≠ 下一 tick 的位置 %+v", seat, angle, n, e, s)
				}
			}
		}
	}
	if multi == 0 {
		t.Fatal("沒有任何一個 tick 碰到牆，測試沒有涵蓋反彈")
	}
}
