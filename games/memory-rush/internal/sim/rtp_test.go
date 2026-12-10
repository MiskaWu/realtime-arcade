package sim

import (
	"fmt"
	"math"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/combat"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

const ppmSpace = 1_000_000

// payoutMultiplier 走真正的帳本：押 1 擊殺種類 k 的派彩。
func payoutMultiplier(k rules.Kind) uint64 {
	l := ledger.New()
	l.Fire(0, 1, 1)
	return l.Kill(0, 1, 1, k)
}

// game-rules §10 定理 3：每一次命中的期望派彩恰為 0.96 × bet。
// 對全部 10^6 個擲骰 ppm 值逐一走真正的結算函式（combat.Settle）與帳本；翻新貨再乘上真假的 10^6 個 ppm 值。
// 以整數比較，沒有捨入：Σ派彩 = 0.96 × 10^12。改了任何一種的門檻或倍率（Go 與 TS 一起改也一樣）都會失敗。
func TestRTPExhaustive(t *testing.T) {
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		var kills uint64
		first, last := uint64(ppmSpace), uint64(0)
		for r := range uint64(ppmSpace) {
			lo, hi := combat.Settle(r, 0, k), combat.Settle(r, ppmSpace-1, k)
			if (lo == combat.Miss) != (hi == combat.Miss) {
				t.Fatalf("kind %d：擲骰 %d 擊殺與否不應取決於真假", k, r)
			}
			if lo != combat.Miss {
				kills++
				first, last = min(first, r), max(last, r)
			}
		}
		if kills == 0 {
			t.Fatalf("kind %d：沒有任何擲骰值會擊殺", k)
		}
		// 真假在擊殺之後才揭曉、與擲骰獨立：第一個與最後一個擊殺擲骰各列舉一次真假，兩者必須相同。
		var genuine [2]uint64
		for i, r := range [2]uint64{first, last} {
			for f := range uint64(ppmSpace) {
				if combat.Settle(r, f, k) == combat.Kill {
					genuine[i]++
				}
			}
		}
		if genuine[0] != genuine[1] {
			t.Fatalf("kind %d：真品的比例隨擲骰值改變（%d ≠ %d）", k, genuine[0], genuine[1])
		}
		m := payoutMultiplier(k)
		got := kills * genuine[0] * m
		const want = 960_000 * ppmSpace // 0.96 × 10^12
		if got != want {
			t.Errorf("kind %d：Σ派彩 = %d × %d × %d = %d，應為 %d（RTP %.6f）",
				k, kills, genuine[0], m, got, uint64(want), float64(got)/1e12)
		}
	}
}

// game-rules §10 的變異數表（bet = 1）；收斂測試的容許誤差由此推導。
var specVariance = [rules.NumKinds + 1]float64{
	rules.KindMemoryCard:   0.9984,
	rules.KindMemoryModule: 3.8784,
	rules.KindSSD:          8.6784,
	rules.KindRefurb:       27.8784,
	rules.KindGPUBoss:      95.0784,
}

// 定理 3 的統計面：大量命中後 RTP 收斂到 96%。擲骰與真假都走真正的 PRF 串流與結算函式，
// 每種目標 2 個固定種子 × 10^6 次命中（五種共 10^7 次）；容許誤差 4σ，σ² = n × Var，Var 取自 §10 的表，
// 並先確認表上的數字等於 M² × p_派彩 − 0.96²。種子固定，結果確定，不會偶發失敗。
func TestRTPConvergence(t *testing.T) {
	t.Parallel()
	seeds := []fairness.Seed{{1}, {0xa5, 0x5a, 7}}
	const hits = 1_000_000
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		t.Run(fmt.Sprintf("kind%d", k), func(t *testing.T) {
			t.Parallel()
			m := float64(payoutMultiplier(k))
			p := 0.96 / m // 定理 3：P(派彩) × M = 0.96（TestRTPExhaustive 以整數鎖定）
			if v := m*m*p - 0.96*0.96; math.Abs(v-specVariance[k]) > 1e-9 {
				t.Fatalf("§10 變異數表的值 %.4f 與 M² × p − 0.96² = %.6f 不符", specVariance[k], v)
			}
			for _, seed := range seeds {
				var paid uint64
				for i := range uint64(hits) {
					roll := fairness.PPM(fairness.PRF(&seed, rules.StreamRoll, i))
					var fake uint64
					if k == rules.KindRefurb {
						fake = fairness.PPM(fairness.PRF(&seed, rules.StreamFake, i))
					}
					if combat.Settle(roll, fake, k) == combat.Kill {
						paid += uint64(m)
					}
				}
				n := float64(hits)
				dev := float64(paid) - 0.96*n
				sigma := math.Sqrt(n * specVariance[k])
				if math.Abs(dev) > 4*sigma {
					t.Errorf("種子 %x：RTP %.5f 偏離 0.96 達 %.2fσ（容許 4σ）", seed[:3], float64(paid)/n, dev/sigma)
				}
			}
		})
	}
}
