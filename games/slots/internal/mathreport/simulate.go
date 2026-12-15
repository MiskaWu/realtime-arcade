package mathreport

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
)

const (
	// MinSpins 是蒙地卡羅每個種子最少的局數（neon-orchard §10）。
	MinSpins = 1_000_000
	// MaxSpins 是每個種子最多的局數：變異數再大也不超過，免得資料寫錯就跑不完。
	MaxSpins = 100_000_000

	batch = 50_000
)

// SpinsFor 是每個種子的局數（engine.md §7）：讓 RTP 的容許半寬（5 個標準差）不超過 2 個百分點的最小 10 的次方，
// 介於 MinSpins 與 MaxSpins。半寬 = 5 × √(變異數 / n) ≤ 2/100，也就是 n ≥ 62,500 × 變異數（變異數的單位是總押注²）。
func SpinsFor(variance *big.Rat) int64 {
	need := new(big.Rat).Mul(variance, big.NewRat(62_500, 1))
	n := int64(MinSpins)
	for n < MaxSpins && big.NewRat(n, 1).Cmp(need) < 0 {
		n *= 10
	}
	return n
}

// fixedSeeds 是報告用的種子清單。改了報告就會變。
func fixedSeeds() []string { return []string{"mathreport-1", "mathreport-2"} }

// Sample 是一次蒙地卡羅的結果。
type Sample struct {
	Seed  string
	Spins int64
	Won   int64 // 贏分總和，單位是線注
	Hits  int64 // 贏分大於 0 的局數
	// Triggers 是觸發追加流程的局數：結果帶面額或子局（第三款規格 §9 的觸發頻率）。
	// 前提是沒觸發的局面額是 nil、子局是空的（engine.md §5.6 第 1 步不抽亂數也不記面額）；沒有追加流程的款式一定是 0。
	Triggers int64
}

// Simulate 以真實的開獎路徑（金鑰、每局的亂數序列、拒絕取樣、判獎）跑 n 局，線注 1。同一個 seed 的結果永遠相同。
func Simulate(machines Machines, seed string, n int64, run Runner) (Sample, error) {
	key, err := fair.NewKey(sha256.Sum256([]byte("slots/mathreport/"+seed)), "mathreport")
	if err != nil {
		return Sample{}, fmt.Errorf("蒙地卡羅的金鑰: %w", err)
	}
	jobs := int((n + batch - 1) / batch)
	parts, errs := make([]Sample, jobs), make([]error, jobs)
	run(jobs, func(i int) {
		from := int64(i) * batch
		parts[i], errs[i] = simulate(machines, key, from, min(from+batch, n))
	})
	if err := errors.Join(errs...); err != nil {
		return Sample{}, fmt.Errorf("蒙地卡羅，種子 %q: %w", seed, err)
	}
	total := Sample{Seed: seed}
	for _, p := range parts {
		total.Spins += p.Spins
		total.Won += p.Won
		total.Hits += p.Hits
		total.Triggers += p.Triggers
	}
	return total, nil
}

func simulate(machines Machines, key fair.Key, from, to int64) (Sample, error) {
	var s Sample
	m, err := machines()
	if err != nil {
		return s, err
	}
	for nonce := from; nonce < to; nonce++ {
		stream, err := key.Stream(uint64(nonce))
		if err != nil {
			return s, fmt.Errorf("序號 %d: %w", nonce, err)
		}
		r, err := m.Spin(stream, 1)
		if err != nil {
			return s, fmt.Errorf("序號 %d: %w", nonce, err)
		}
		s.Spins++
		s.Won += r.TotalWin
		if r.TotalWin > 0 {
			s.Hits++
		}
		if r.Values != nil || r.Subs != nil {
			s.Triggers++
		}
	}
	return s, nil
}

// zSquared 是容許範圍 z = 5 的平方（雙尾約 5.7 × 10⁻⁷ 的誤判機率）。
const zSquared = 25

// Check 回答樣本的 RTP 與命中頻率是否落在窮舉結果的容許範圍；全部用有理數比，不開根號（neon-orchard §10）。
func (s Sample) Check(st *Stats) (rtp, hit bool) {
	n, h := new(big.Rat).SetInt64(s.Spins), st.HitRate()
	one := big.NewRat(1, 1)
	hitVariance := new(big.Rat).Mul(h, one.Sub(one, h))
	return within(big.NewRat(s.Won, st.Units), n, st.RTP(), st.Variance()), within(big.NewRat(s.Hits, 1), n, h, hitVariance)
}

// CheckTriggers 回答樣本的觸發頻率（結果帶面額或子局的局）是否落在容許範圍（第三款規格 §9、第四款規格 §9）；
// 沒有追加流程也沒有連消的款式，觸發局數要是 0。
func (s Sample) CheckTriggers(st *Stats) bool {
	t := st.TriggerRate()
	one := big.NewRat(1, 1)
	return within(big.NewRat(s.Triggers, 1), new(big.Rat).SetInt64(s.Spins), t, new(big.Rat).Mul(t, one.Sub(one, t)))
}

// within：(sum − n × mean)² ≤ z² × n × variance。
func within(sum, n, mean, variance *big.Rat) bool {
	d := new(big.Rat).Sub(sum, new(big.Rat).Mul(n, mean))
	limit := new(big.Rat).Mul(n, variance)
	return d.Mul(d, d).Cmp(limit.Mul(limit, big.NewRat(zSquared, 1))) <= 0
}
