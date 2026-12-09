package mathreport

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
)

const (
	// Spins 是蒙地卡羅每個種子的局數（neon-orchard §10）。
	Spins = 1_000_000

	batch = 50_000
)

// fixedSeeds 是報告用的種子清單。改了報告就會變。
func fixedSeeds() []string { return []string{"mathreport-1", "mathreport-2"} }

// Sample 是一次蒙地卡羅的結果。
type Sample struct {
	Seed  string
	Spins int64
	Won   int64 // 贏分總和，單位是線注
	Hits  int64 // 贏分大於 0 的局數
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

// within：(sum − n × mean)² ≤ z² × n × variance。
func within(sum, n, mean, variance *big.Rat) bool {
	d := new(big.Rat).Sub(sum, new(big.Rat).Mul(n, mean))
	limit := new(big.Rat).Mul(n, variance)
	return d.Mul(d, d).Cmp(limit.Mul(limit, big.NewRat(zSquared, 1))) <= 0
}
