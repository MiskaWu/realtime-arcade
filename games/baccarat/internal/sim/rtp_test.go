package sim

import (
	"math"
	"math/big"
	"os"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// counts 是窮舉的組合數，分母是 n × (n − 1) × … × (n − 5)，n 是總張數（八副 416）。
type counts struct {
	total   int64
	outcome [rules.NumOutcomes + 1]int64
	used    [rules.Positions + 1]int64
}

// enumerate 照 game-rules §7.2 列舉 decks 副牌：依發牌順序列舉點數序列，權重是不放回的張數乘積，用掉 k 張的葉子再乘上補到 6 張的延伸數。
// 補不補、誰贏呼叫 sim 的 ResolvePoints；還沒發的位置填 0，它不影響結果由 TestDrawRules 保證。
// 副數是參數（§7.4 用六副與一副交叉檢查列舉程式）；一副 52 張裡 0 點 16 張、1–9 點各 4 張。
func enumerate(decks int64) counts {
	left := [10]int64{16 * decks}
	for p := 1; p < 10; p++ {
		left[p] = 4 * decks
	}
	cards := int64(rules.CardsPerDeck) * decks
	var c counts
	var v [rules.Positions]uint8
	var walk func(k int, weight int64)
	walk = func(k int, weight int64) {
		if k >= rules.InitialCards {
			if r := ResolvePoints(v); int(r.Used) <= k || k == rules.Positions {
				for i := int64(k); i < rules.Positions; i++ {
					weight *= cards - i
				}
				c.total += weight
				c.outcome[r.Outcome] += weight
				c.used[k] += weight
				return
			}
		}
		for p := range uint8(10) {
			w := left[p]
			left[p]--
			v[k] = p
			walk(k+1, weight*w)
			left[p]++
		}
		v[k] = 0
	}
	walk(0, 1)
	return c
}

// 理論 RTP（game-rules §7.3）：八副牌窮舉的組合數逐位等於規格；乘上真正的結算函式，三區的既約分數也逐位相等。
// 用掉 4、5、6 張的組合數一起斷言：三個結果的和等於分母只是必要條件，一漏一重不會改變總和（§7.2）。
func TestRTPExhaustive(t *testing.T) {
	t.Parallel()
	c := enumerate(rules.Decks)
	want := counts{
		total:   4_998_398_275_503_360,
		outcome: [4]int64{rules.PlayerWins: 2_230_518_282_592_256, rules.BankerWins: 2_292_252_566_437_888, rules.Tie: 475_627_426_473_216},
		used:    [7]int64{4: 1_893_735_611_458_560, 5: 1_516_734_808_780_800, 6: 1_587_927_855_264_000},
	}
	if c != want {
		t.Errorf("組合數 %+v，應為 %+v", c, want)
	}
	for area, rtp := range map[rules.Area]string{
		rules.AreaPlayer: "19283843717413/19524993263685",
		rules.AreaBanker: "10732465128097/10847218479825",
		rules.AreaTie:    "619306544887/723147898655",
	} {
		sum, sq := returnMoments(t, c, area)
		if got := sum.RatString(); got != rtp {
			t.Errorf("區 %d 的 RTP %s，應為 %s", area, got, rtp)
		}
		// rules 的理論值（營運統計的 Describe 引用）要等於 §7.3：RTP 是同一個既約分數；
		// 變異數乘 10^12 四捨五入後的整數，和精確值差不到 0.5（全程用分數，不經浮點）。
		th, ok := rules.TheoryOf(area)
		if !ok || big.NewRat(th.RTPNum, th.RTPDen).RatString() != rtp {
			t.Errorf("rules.TheoryOf(%d) 的 RTP %d/%d，應為 %s", area, th.RTPNum, th.RTPDen, rtp)
		}
		scaled := new(big.Rat).Mul(new(big.Rat).Sub(sq, new(big.Rat).Mul(sum, sum)), big.NewRat(1_000_000_000_000, 1))
		if off := new(big.Rat).Sub(scaled, big.NewRat(th.VarianceE12, 1)); new(big.Rat).Abs(off).Cmp(big.NewRat(1, 2)) > 0 {
			t.Errorf("區 %d 的變異數 ×10^12 是 %s，rules 寫 %d", area, scaled.FloatString(3), th.VarianceE12)
		}
	}
	if _, ok := rules.TheoryOf(0); ok {
		t.Error("不合法的區不該有理論值")
	}
}

// returnMoments 回傳 E[R] 與 E[R²]，R 是押 area 每單位押注的回報（含本金），經 sim 真正的結算函式。
func returnMoments(t *testing.T, c counts, area rules.Area) (sum, sq *big.Rat) {
	t.Helper()
	sum, sq = new(big.Rat), new(big.Rat)
	for o := rules.PlayerWins; o <= rules.Tie; o++ {
		s, err := Settle(area, rules.Unit, o)
		if err != nil {
			t.Fatalf("結算區 %d 結果 %d：%v", area, o, err)
		}
		p, r := big.NewRat(c.outcome[o], c.total), big.NewRat(s.Return(), rules.Unit)
		sum.Add(sum, new(big.Rat).Mul(p, r))
		sq.Add(sq, new(big.Rat).Mul(p, new(big.Rat).Mul(r, r)))
	}
	return sum, sq
}

// simulate 由 seed 開始打 n 局，每局三區各押一個單位，走真正的 Deal、Resolve、Settle，回傳三區的回報總和。
func simulate(seed uint64, n int) (ret [rules.NumAreas + 1]int64, err error) {
	r := rng(seed)
	for range n {
		s := r.seed()
		o := Resolve(Deal(&s)).Outcome
		for a := rules.AreaPlayer; a <= rules.AreaTie; a++ {
			settled, err := Settle(a, rules.Unit, o)
			if err != nil {
				return ret, err
			}
			ret[a] += settled.Return()
		}
	}
	return ret, nil
}

// checkConvergence 斷言 n 局的平均回報與宣告的 RTP 相差不超過 sigmas 個標準誤。
// 每局每區押一筆等額，所以標準誤是 √(Var/n)；變異數取自 game-rules §7.3 的表。
func checkConvergence(t *testing.T, ret [rules.NumAreas + 1]int64, n int, sigmas float64) {
	t.Helper()
	spec := [rules.NumAreas + 1]struct{ rtp, variance float64 }{
		rules.AreaPlayer: {19283843717413.0 / 19524993263685.0, 0.904691489387},
		rules.AreaBanker: {10732465128097.0 / 10847218479825.0, 0.860018866805},
		rules.AreaTie:    {619306544887.0 / 723147898655.0, 6.974206091623},
	}
	for a := rules.AreaPlayer; a <= rules.AreaTie; a++ {
		got := float64(ret[a]) / (float64(n) * rules.Unit)
		z := (got - spec[a].rtp) / math.Sqrt(spec[a].variance/float64(n))
		if math.Abs(z) > sigmas {
			t.Errorf("區 %d：%d 局的平均回報 %.6f，與 %.6f 相差 %.2f 個標準誤，超過 %.0f 個", a, n, got, spec[a].rtp, z, sigmas)
		}
	}
}

// 蒙地卡羅收斂（§7.3）：窮舉不經過 Deal，這裡經過。固定種子清單共 10^7 局，容許 4 個標準誤；-short 時 10^6 局。
func TestRTPConvergence(t *testing.T) {
	t.Parallel()
	seeds, each := fixedSeeds(10), 1_000_000
	if testing.Short() {
		each = 100_000
	}
	type batch struct {
		ret [rules.NumAreas + 1]int64
		err error
	}
	done := make(chan batch, len(seeds))
	for _, seed := range seeds {
		go func() {
			ret, err := simulate(seed, each)
			done <- batch{ret, err}
		}()
	}
	var sum [rules.NumAreas + 1]int64
	for range seeds {
		b := <-done
		if b.err != nil {
			t.Fatal(b.err)
		}
		for a := range sum {
			sum[a] += b.ret[a]
		}
	}
	checkConvergence(t, sum, each*len(seeds), 4)
}

// 隨機種子的蒙地卡羅：每次跑都換種子，失敗時印出來，用 BACCARAT_MC_SEED=<十六進位> 重跑同一個。
// 容許 7 個標準誤：三區合計的誤報機率約 8 × 10^-12，只抓粗錯，不會偶發失敗。
func TestRTPRandomSeed(t *testing.T) {
	t.Parallel()
	seed := randomSeed()
	if s := os.Getenv("BACCARAT_MC_SEED"); s != "" {
		v, err := strconv.ParseUint(s, 16, 64)
		if err != nil {
			t.Fatalf("BACCARAT_MC_SEED 要是十六進位：%v", err)
		}
		seed = v
	}
	const n = 100_000
	ret, err := simulate(seed, n)
	if err != nil {
		t.Fatal(err)
	}
	checkConvergence(t, ret, n, 7)
	if t.Failed() {
		t.Logf("重跑：BACCARAT_MC_SEED=%x", seed)
	}
}

// 交叉檢查列舉程式（game-rules §7.4）：同一個窮舉以副數為參數，六副與一副的組合數逐位等於規格的表，
// 三區的莊家優勢（1 − RTP，含和局）取 6 位小數等於公開文獻的回報表。
func TestRTPExhaustiveOtherDecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		decks        int64
		total        int64
		player, bank int64
		tie          int64
		edge         [rules.NumAreas + 1]string // 依區：閒、莊、和
	}{
		{
			6, 878_869_206_895_680, 392_220_492_728_832, 403_095_751_234_560, 83_552_962_932_288,
			[4]string{rules.AreaPlayer: "0.012374", rules.AreaBanker: "0.010558", rules.AreaTie: "0.144382"},
		},
		{
			1, 14_658_134_400, 6_548_674_432, 6_737_232_640, 1_372_227_328,
			[4]string{rules.AreaPlayer: "0.012864", rules.AreaBanker: "0.010117", rules.AreaTie: "0.157461"},
		},
	} {
		c := enumerate(tc.decks)
		want := [rules.NumOutcomes + 1]int64{rules.PlayerWins: tc.player, rules.BankerWins: tc.bank, rules.Tie: tc.tie}
		if c.total != tc.total || c.outcome != want {
			t.Errorf("%d 副：分母 %d、組合數 %v，應為 %d、%v", tc.decks, c.total, c.outcome, tc.total, want)
		}
		for a := rules.AreaPlayer; a <= rules.AreaTie; a++ {
			mean, _ := returnMoments(t, c, a)
			if got := new(big.Rat).Sub(big.NewRat(1, 1), mean).FloatString(6); got != tc.edge[a] {
				t.Errorf("%d 副區 %d 的莊家優勢 %s，文獻是 %s", tc.decks, a, got, tc.edge[a])
			}
		}
	}
}
