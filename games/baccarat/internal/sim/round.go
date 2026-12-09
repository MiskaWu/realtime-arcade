package sim

import "github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"

// Result 是一局的補牌與勝負（§3）。
type Result struct {
	Used        uint8 // 用掉幾張牌：4、5 或 6
	PlayerDrew  bool
	BankerDrew  bool
	PlayerPoint uint8
	BankerPoint uint8
	Outcome     rules.Outcome
}

// Resolve 由 6 個位置的牌決定補牌與勝負。
func Resolve(cards [rules.Positions]Card) Result {
	var points [rules.Positions]uint8
	for i, c := range cards {
		points[i] = c.Point()
	}
	return ResolvePoints(points)
}

// ResolvePoints 和 Resolve 相同，輸入是 6 個位置的點數（0–9）：0、2 給閒，1、3 給莊，4、5 依序是補牌。
func ResolvePoints(v [rules.Positions]uint8) Result {
	r := Result{
		Used:        rules.InitialCards,
		PlayerPoint: (v[0] + v[2]) % rules.PointModulo,
		BankerPoint: (v[1] + v[3]) % rules.PointModulo,
	}
	draw := func(point *uint8) uint8 {
		third := v[r.Used]
		r.Used++
		*point = (*point + third) % rules.PointModulo
		return third
	}
	if r.PlayerPoint < rules.NaturalMin && r.BankerPoint < rules.NaturalMin {
		if r.PlayerPoint <= rules.DrawMax {
			r.PlayerDrew = true
			third := draw(&r.PlayerPoint)
			r.BankerDrew = rules.BankerDraws(r.BankerPoint, third)
		} else {
			r.BankerDrew = r.BankerPoint <= rules.DrawMax
		}
		if r.BankerDrew {
			draw(&r.BankerPoint)
		}
	}
	switch {
	case r.PlayerPoint > r.BankerPoint:
		r.Outcome = rules.PlayerWins
	case r.PlayerPoint < r.BankerPoint:
		r.Outcome = rules.BankerWins
	default:
		r.Outcome = rules.Tie
	}
	return r
}
