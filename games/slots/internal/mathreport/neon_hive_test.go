package mathreport_test

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

const hive = "neon-hive"

// neon-hive §6–§8：路數的全窮舉、花蜜數的分布、回報的 RTP 與變異數、滿格的節奏，每一個數字（驗收 H7）。
func TestNeonHiveExhaustive(t *testing.T) {
	t.Parallel()
	v := report(t, hive).Versions[0]
	s := v.Stats
	win, n := s.Max()
	got := fmt.Sprintln(s.Cycle, s.Sum(), s.SumSquares(),
		s.Count(func(w int64) bool { return w > 0 }), s.Count(func(w int64) bool { return w >= s.Units }), win, n,
		s.TriggerRate().RatString(), s.HitRate().RatString(), s.GeBetRate().RatString(), s.MaxWin(), s.RTP().Cmp(v.RTP) == 0)
	want := fmt.Sprintln(int64(24_300_000), "486183222", "600205004302", int64(12_474_900), int64(4_989_401), int64(68_040), int64(1),
		"40951/100000", "13861/27000", "4989401/24300000", int64(68_040), true)
	if got != want {
		t.Errorf("窮舉\n得到 %s\n要   %s", got, want)
	}
	// §7 的兩個變異數（總押注²）：路數贏分的由窮舉的和與平方和算，回報的是報告的變異數。
	cycle := big.NewRat(s.Cycle, 1)
	mean := new(big.Rat).Quo(new(big.Rat).SetInt(s.Sum()), new(big.Rat).Mul(cycle, big.NewRat(25, 1)))
	base := new(big.Rat).Quo(new(big.Rat).SetInt(s.SumSquares()), new(big.Rat).Mul(cycle, big.NewRat(625, 1)))
	base.Sub(base, new(big.Rat).Mul(mean, mean))
	for _, c := range []struct {
		name string
		got  *big.Rat
		want string
	}{
		{"路數 RTP", mean, "1000377/1250000"},
		{"路數的變異數", base, "14761941851012653/379687500000000"},
		{"回報的變異數", s.Variance(), "14787006361412653/379687500000000"},
		{"每局平均存入（線注）", v.Stored(), "4"},
	} {
		if c.got.RatString() != c.want {
			t.Errorf("%s %s，應為 %s", c.name, c.got.RatString(), c.want)
		}
	}
	// §6.2：花蜜數 d ~ B(5, 1/10)。
	classes := s.Classes
	if len(classes) != 16 {
		t.Fatalf("收集符號數的類別 %d 個，應為 0–15 共 16 個", len(classes))
	}
	for d, want := range []int64{14_348_907, 7_971_615, 1_771_470, 196_830, 10_935, 243} {
		if classes[d].Count != want {
			t.Errorf("%d 顆花蜜的組合 %d，應為 %d", d, classes[d].Count, want)
		}
	}
	// §7：有花蜜的局路數最大 22,680 線注；一局最多入帳（最大整局贏分）是路數最大、沒有花蜜的那一組，68,040 線注。
	nectarMax, wholeMax := int64(0), int64(0)
	for d, c := range classes {
		if d >= 1 && c.Count > 0 {
			nectarMax = max(nectarMax, c.Max)
			wholeMax = max(wholeMax, c.Max+c.Pay)
		}
	}
	if nectarMax != 22_680 || wholeMax > 68_040 || s.MaxWin() != 68_040 {
		t.Errorf("有花蜜的局路數最大 %d（規格 22,680）、有花蜜的局最多入帳 %d（不得超過 68,040）、最大整局贏分 %d（規格 68,040）", nectarMax, wholeMax, s.MaxWin())
	}
	// §8：每局滿格的精確值（分子 88 位、分母 90 位，約 1/38.4）；更新過程的恆等式「滿格機率 × 滿格時平均格數 = E[d]」；滿格時總格數的比例。
	if num, den := v.Fill.Num().String(), v.Fill.Denom().String(); len(num) != 88 || len(den) != 90 {
		t.Errorf("每局滿格的分子 %d 位、分母 %d 位，規格是 88 與 90", len(num), len(den))
	}
	if f, _ := v.Fill.Float64(); f < 1/38.4-1e-6 || f > 1/38.4+1e-6 {
		t.Errorf("每局滿格 %v，規格約 1/38.4", f)
	}
	cells := new(big.Rat)
	for k, p := range v.AtFill {
		cells.Add(cells, new(big.Rat).Mul(big.NewRat(int64(k), 1), p))
	}
	if got := new(big.Rat).Mul(v.Fill, cells); got.Cmp(big.NewRat(1, 2)) != 0 {
		t.Errorf("滿格機率 × 滿格時平均格數 = %s，應為 E[d] = 1/2", got.RatString())
	}
	for k, want := range map[int]float64{19: 0.81902, 20: 0.16292, 21: 0.01712, 22: 0.00092, 23: 0.00002} {
		if f, _ := v.AtFill[k].Float64(); f < want-5e-6 || f > want+5e-6 {
			t.Errorf("滿格時 %d 格的比例 %v，規格約 %v", k, f, want)
		}
	}
	// 各符號（路數）加收集條的貢獻，加總等於理論 RTP。
	total := v.FeatureShare()
	for _, r := range v.Shares() {
		total = new(big.Rat).Add(total, r)
	}
	if total.Cmp(v.Analytic) != 0 || v.FeatureShare().Cmp(big.NewRat(4, 25)) != 0 {
		t.Errorf("各項貢獻加總 %s（收集條 %s），應為理論 RTP %s（收集條 4/25）", total.RatString(), v.FeatureShare().RatString(), v.Analytic.RatString())
	}
}

// neon-hive §9（驗收 H8）：回報的變異數約 39 總押注²，每個種子一千萬局；回報 RTP、路數命中與花蜜數都落在容許範圍。
// 固定種子在報告裡；這裡另加一個隨機種子，失敗時印出來。
func TestNeonHiveConvergence(t *testing.T) {
	t.Parallel()
	random := randomSeed()
	v := report(t, hive).Versions[0]
	if n := mathreport.SpinsFor(v.Stats.Variance()); n != 10_000_000 {
		t.Fatalf("每個種子 %d 局，規格是一千萬", n)
	}
	extra, err := mathreport.Simulate(reloadTitle(t, hive, v.ID), random, 10_000_000, parallel)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(slices.Clone(v.Samples), extra) {
		rtp, hit := s.Check(v.Stats)
		if !rtp || !hit || !s.CheckCollected(v.Stats) || !s.CheckTriggers(v.Stats) {
			t.Errorf("種子 %q：%d 局，路數贏 %d 線注、命中 %d 局、有花蜜 %d 局、各格數的局數 %v；回報 RTP %v、命中 %v、花蜜數 %v、有花蜜 %v",
				s.Seed, s.Spins, s.Won, s.Hits, s.Triggers, s.Collected, rtp, hit, s.CheckCollected(v.Stats), s.CheckTriggers(v.Stats))
		}
	}
}

// neon-hive §9 的逐局恆等式（驗收 H8）：真實開獎路徑上從空蜂巢開始連續結算、每局線注隨機，每一局之後
// Σ 入帳 + 目前存量 = Σ 回報，存量等於目前各格存入值的和，滿格付出的正好是那些格的值加上這一局存入的。
// 一千萬局分成 10 條各自從空蜂巢開始的鏈；固定種子加一個隨機種子，失敗時印出種子、鏈與局號。
func TestNeonHiveLedgerIdentity(t *testing.T) {
	t.Parallel()
	heavy(t, hive)
	const chains, rounds = 10, 1_000_000
	for _, seed := range []string{"hive-ledger-1", randomSeed()} {
		key, err := fair.NewKey(sha256.Sum256([]byte("slots/neon-hive/ledger/"+seed)), "ledger")
		if err != nil {
			t.Fatal(err)
		}
		errs := make([]error, chains)
		parallel(chains, func(c int) {
			errs[c] = ledgerChain(reloadTitle(t, hive, "rtp96"), key, uint64(c)*rounds, rounds)
		})
		for c, err := range errs {
			if err != nil {
				t.Errorf("種子 %q 第 %d 條鏈：%v", seed, c, err)
			}
		}
	}
}

// ledgerChain 從局號 from 起連續結算 n 局：開獎走真實路徑，收集條照結算用的同一個轉移（meter.Rule.Next）。
func ledgerChain(machines mathreport.Machines, key fair.Key, from, n uint64) error {
	m, err := machines()
	if err != nil {
		return err
	}
	rule, ok := meterRule(m)
	if !ok || rule != (meter.Rule{Cells: 19, Value: 8}) {
		return fmt.Errorf("收集條 %+v（有 %v），規格是 19 格、每顆 8 倍線注", rule, ok)
	}
	bets := []int64{1, 2, 5, 10} // title.yaml 的 line_bet_options
	var st meter.State
	var cells []int64 // 目前每一格存入的值（積分）
	var credited, returned int64
	for nonce := from; nonce < from+n; nonce++ {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], nonce)
		pick := sha256.Sum256(append([]byte("bet"), b[:]...))
		bet := bets[pick[0]%4]
		stream, err := key.Stream(nonce)
		if err != nil {
			return err
		}
		r, err := m.Spin(stream, bet)
		if err != nil {
			return err
		}
		stored := int64(r.Collected) * rule.Value * bet
		next, paid := rule.Next(st, r.Collected, bet)
		for range r.Collected {
			cells = append(cells, rule.Value*bet)
		}
		if full := len(cells) >= 19; full != (paid > 0) {
			return fmt.Errorf("局 %d：存到 %d 格，付出 %d（§4.2：到 19 格才滿、一滿就付）", nonce, len(cells), paid)
		}
		if paid > 0 {
			if sum := sumOf(cells); paid != sum || next != (meter.State{}) {
				return fmt.Errorf("局 %d 滿格付出 %d、局後 %+v，各格存入的和是 %d", nonce, paid, next, sum)
			}
			cells = cells[:0]
		}
		st = next
		credited += r.TotalWin + paid
		returned += r.TotalWin + stored
		if st.Cells != len(cells) || st.Banked != sumOf(cells) || credited+st.Banked != returned {
			return fmt.Errorf("局 %d（線注 %d、花蜜 %d）之後：格數 %d／%d、存量 %d／%d，入帳 %d + 存量 ≠ 回報 %d",
				nonce, bet, r.Collected, st.Cells, len(cells), st.Banked, sumOf(cells), credited, returned)
		}
	}
	return nil
}

func meterRule(m *sim.Machine) (meter.Rule, bool) {
	for _, step := range m.Steps() {
		if r, ok := step.(interface{ Rule() meter.Rule }); ok {
			return r.Rule(), true
		}
	}
	return meter.Rule{}, false
}

func sumOf(xs []int64) int64 {
	var s int64
	for _, x := range xs {
		s += x
	}
	return s
}
