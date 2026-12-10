package sim

import (
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// Deal 由種子算出 6 個位置的牌（§5.2）：部分 Fisher–Yates，只做前 6 個位置。
func Deal(seed *fairness.Seed) [rules.Positions]Card {
	// 概念上是 a[c] = c 的 416 張。第 i 步只改位置 i 與 j，而位置 i 之後不會再被讀，所以只記寫進位置 j 的牌。
	var out, at, card [rules.Positions]Card
	read := func(written int, pos Card) Card {
		for k := written - 1; k >= 0; k-- { // 同一個位置寫過兩次時，以後寫的為準
			if at[k] == pos {
				return card[k]
			}
		}
		return pos
	}
	for i := range rules.Positions {
		j := Card(i) + Card(fairness.Uniform(fairness.PRF(seed, rules.StreamDeal, uint64(i)), uint64(rules.Cards-i)))
		out[i] = read(i, j)
		at[i], card[i] = j, read(i, Card(i))
	}
	return out
}
