package sim

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// 卡方適合度檢定的臨界值：顯著水準 10^-6 的上尾分位數，以 scipy.stats.chi2.isf(1e-6, 自由度) 算出（2026-12-15）。
// game-rules §7.3 寫的是近似值（約 566.6、約 44.8），實作以函式庫算的為準；TestChiSquareCritical 另用自己寫的
// 不完全 gamma 函數回算上尾機率，兩邊互相核對。
const (
	critCards  = 566.6083115026671 // 牌編號：416 格，自由度 415
	critPoints = 44.81093787068782 // 點數：10 格，自由度 9
)

// game-rules §7.3「只看 deal 輸出的檢查」：窮舉不經過 Deal，這裡只看 Deal 的輸出。固定種子清單共 10^6 局（-short 時 10^5 局）：
// 每局 6 個位置的牌在 [0, 416) 且互不相同；每個位置各自對牌編號與點數做卡方適合度檢定，顯著水準各 10^-6。
// 六副與八副的點數比例相同（96/312 = 128/416），只看點數抓不到副數錯，所以也檢定牌編號。
func TestDealOutputChiSquare(t *testing.T) {
	t.Parallel()
	seeds, each := fixedSeeds(4), 250_000
	if testing.Short() {
		each = 25_000
	}
	type tally struct {
		cards  [rules.Positions][rules.Cards]int64
		points [rules.Positions][10]int64
		bad    []string
	}
	done := make(chan *tally, len(seeds))
	for _, start := range seeds {
		go func() {
			tl := new(tally)
			r := rng(start)
			for range each {
				s := r.seed()
				cards := Deal(&s)
				for i, c := range cards {
					if int(c) >= rules.Cards || slices.Contains(cards[:i], c) {
						if len(tl.bad) < 3 {
							tl.bad = append(tl.bad, fmt.Sprintf("種子 %x：牌 %v", s, cards))
						}
						break
					}
					tl.cards[i][c]++
					tl.points[i][c.Point()]++
				}
			}
			done <- tl
		}()
	}
	var sum tally
	for range seeds {
		tl := <-done
		sum.bad = append(sum.bad, tl.bad...)
		for i := range rules.Positions {
			for c, k := range tl.cards[i] {
				sum.cards[i][c] += k
			}
			for p, k := range tl.points[i] {
				sum.points[i][p] += k
			}
		}
	}
	if len(sum.bad) > 0 {
		t.Fatalf("有牌超出 [0, 416) 或同一局重複：%v", sum.bad)
	}
	n := float64(each * len(seeds))
	pointShare := [10]float64{128.0 / 416}
	for p := 1; p < 10; p++ {
		pointShare[p] = 32.0 / 416
	}
	for i := range rules.Positions {
		var cardChi, pointChi float64
		for _, k := range sum.cards[i] {
			e := n / rules.Cards
			cardChi += (float64(k) - e) * (float64(k) - e) / e
		}
		for p, k := range sum.points[i] {
			e := n * pointShare[p]
			pointChi += (float64(k) - e) * (float64(k) - e) / e
		}
		t.Logf("位置 %d：牌編號卡方 %.1f、點數卡方 %.1f（%.0f 局）", i, cardChi, pointChi, n)
		if cardChi > critCards {
			t.Errorf("位置 %d 的牌編號：卡方 %.1f，超過臨界值 %.1f（%.0f 局）", i, cardChi, critCards, n)
		}
		if pointChi > critPoints {
			t.Errorf("位置 %d 的點數：卡方 %.1f，超過臨界值 %.1f（%.0f 局）", i, pointChi, critPoints, n)
		}
	}
}

// 臨界值核對：上尾機率 Q(自由度/2, 臨界值/2) 等於 10^-6。Q(1, x) = e^-x 先核對 gammaQ 本身。
func TestChiSquareCritical(t *testing.T) {
	t.Parallel()
	if got, want := gammaQ(1, 5), math.Exp(-5); math.Abs(got-want) > 1e-15 {
		t.Fatalf("gammaQ(1, 5) = %g，應為 %g", got, want)
	}
	for _, tc := range []struct{ df, crit float64 }{{415, critCards}, {9, critPoints}} {
		if p := gammaQ(tc.df/2, tc.crit/2); math.Abs(p-1e-6) > 1e-6*1e-9 {
			t.Errorf("自由度 %.0f、臨界值 %v 的上尾機率 %g，應為 10^-6", tc.df, tc.crit, p)
		}
	}
}

// gammaQ 是正則化的上不完全 gamma 函數 Q(a, x)，用連分式（Lentz 法），只在 x > a + 1 時用（收斂快）。
func gammaQ(a, x float64) float64 {
	if x <= a+1 {
		panic(fmt.Sprintf("gammaQ(%g, %g)：連分式只用在 x > a + 1", a, x))
	}
	const tiny = 1e-300
	b := x + 1 - a
	c, d := 1/tiny, 1/b
	h := d
	for i := 1.0; i < 10_000; i++ {
		an := -i * (i - a)
		b += 2
		if d = an*d + b; math.Abs(d) < tiny {
			d = tiny
		}
		if c = b + an/c; math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		step := d * c
		h *= step
		if math.Abs(step-1) < 1e-16 {
			break
		}
	}
	lg, _ := math.Lgamma(a)
	return math.Exp(-x+a*math.Log(x)-lg) * h
}
