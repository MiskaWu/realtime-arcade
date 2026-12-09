// Package mathreport 產生一款老虎機的數學報告（docs/spec/engine.md §7）：理論 RTP、賠付組合表、全窮舉、蒙地卡羅。
// 這裡沒有 goroutine；窮舉怎麼分給多個核心由呼叫端的 Runner 決定，結果與分工方式無關。
package mathreport

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// Runner 對 0 … n−1 各呼叫一次 job，全部做完才返回；可以同時呼叫。
type Runner func(n int, job func(i int))

// Machines 交出同一個版本的 Machine。每個工作各要一份：共用也算得對，但在 -race 之下，
// 很多 goroutine 讀同一份資料會互相拖慢，核心越多越慢；要快就每次交出新載入的一份。
type Machines func() (*sim.Machine, error)

// Stats 是走過全部停輪組合的結果。贏分的單位是線注；有免費遊戲時是基本局的贏分（含 scatter），不含免費遊戲。
type Stats struct {
	Cycle     int64             // 停輪組合數
	Units     int64             // 總押注是線注的幾倍
	Wins      map[int64]int64   // 一局的贏分 → 組合數；含 0
	Lines     [][]int64         // [符號][連線數] → 付錢的筆數，全部線加總
	Paid      []int64           // [符號] → 贏分合計
	Awarded   int64             // 其中由追加流程在基本局盤面上付的（scatter）
	Triggered map[Trigger]int64 // 觸發免費遊戲的組合：基本局贏分、轉數 → 組合數
}

// Trigger 是觸發免費遊戲的一種結果。
type Trigger struct {
	Win   int64 // 基本局贏分（線注）
	Spins int   // 給幾轉
}

// exhaustSource 交出窮舉一個工作要用的 Machine（只跑判獎機制）與免費遊戲（沒有時是 nil）。
type exhaustSource func() (*sim.Machine, Feature, error)

// Exhaust 走過全部停輪組合，每一個都跑真正的判獎。還要抽樣的機制不能窮舉，會得到 sim.ErrNoSource。
func Exhaust(machines Machines, run Runner) (*Stats, error) {
	return exhaust(func() (*sim.Machine, Feature, error) {
		m, err := machines()
		return m, nil, err
	}, run)
}

// exhaust 同 Exhaust；有免費遊戲時，每個組合判獎後再呼叫它的 Award，記下基本局贏分與給幾轉。
func exhaust(machines exhaustSource, run Runner) (*Stats, error) {
	m, _, err := machines()
	if err != nil {
		return nil, err
	}
	first := len(m.Strips()[0])
	parts, errs := make([]*Stats, first), make([]error, first)
	run(first, func(stop int) { parts[stop], errs[stop] = exhaustFrom(machines, stop) })
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("窮舉: %w", err)
	}
	total := newStats(m)
	for _, p := range parts {
		total.add(p)
	}
	return total, nil
}

func newStats(m *sim.Machine) *Stats {
	n := len(m.Title().Symbols)
	s := &Stats{Units: m.Units(), Wins: make(map[int64]int64), Lines: make([][]int64, n), Paid: make([]int64, n), Triggered: make(map[Trigger]int64)}
	for i := range s.Lines {
		s.Lines[i] = make([]int64, m.Title().Reels+1)
	}
	return s
}

// exhaustFrom 固定第 1 輪的停點，走過其他輪的全部組合；最後一輪轉得最快。
func exhaustFrom(machines exhaustSource, stop int) (*Stats, error) {
	m, feature, err := machines()
	if err != nil {
		return nil, err
	}
	strips, st, s := m.Strips(), newStats(m), m.NewSpin(nil)
	stops := make([]int, len(strips))
	s.SetStop(0, stop)
	for reel := 1; reel < len(strips); reel++ {
		s.SetStop(reel, 0)
	}
	for {
		win, err := s.Evaluate()
		if err != nil {
			return nil, fmt.Errorf("第 1 輪停在 %d: %w", stop, err)
		}
		spins := 0
		if feature != nil {
			before := len(s.Wins())
			if spins, err = feature.Award(s); err != nil {
				return nil, fmt.Errorf("第 1 輪停在 %d: %w", stop, err)
			}
			for _, w := range s.Wins()[before:] {
				win += w.Multiplier
				st.Awarded += w.Multiplier
			}
		}
		st.Cycle++
		st.Wins[win]++
		if spins > 0 {
			st.Triggered[Trigger{win, spins}]++
		}
		for _, w := range s.Wins() {
			st.Lines[w.Symbol][w.Count]++
			st.Paid[w.Symbol] += w.Multiplier
		}
		reel := len(strips) - 1
		for ; reel > 0; reel-- { // 進位
			stops[reel] = (stops[reel] + 1) % len(strips[reel])
			s.SetStop(reel, stops[reel])
			if stops[reel] != 0 {
				break
			}
		}
		if reel == 0 {
			return st, nil
		}
	}
}

func (s *Stats) add(o *Stats) {
	s.Cycle += o.Cycle
	s.Awarded += o.Awarded
	for win, n := range o.Wins {
		s.Wins[win] += n
	}
	for tr, n := range o.Triggered {
		s.Triggered[tr] += n
	}
	for i, n := range o.Paid {
		s.Paid[i] += n
	}
	for i, row := range o.Lines {
		for j, n := range row {
			s.Lines[i][j] += n
		}
	}
}

// Sum 是全部組合的贏分總和。
func (s *Stats) Sum() *big.Int { return s.moment(1) }

// SumSquares 是全部組合的贏分平方和。
func (s *Stats) SumSquares() *big.Int { return s.moment(2) }

func (s *Stats) moment(power int64) *big.Int {
	sum := new(big.Int)
	for win, n := range s.Wins {
		t := new(big.Int).Exp(big.NewInt(win), big.NewInt(power), nil)
		sum.Add(sum, t.Mul(t, big.NewInt(n)))
	}
	return sum
}

// Count 數贏分符合條件的組合。
func (s *Stats) Count(match func(win int64) bool) int64 {
	var total int64
	for win, n := range s.Wins {
		if match(win) {
			total += n
		}
	}
	return total
}

// RTP 是每單位總押注的期望贏分。
func (s *Stats) RTP() *big.Rat {
	return new(big.Rat).SetFrac(s.Sum(), big.NewInt(s.Cycle*s.Units))
}

// HitRate 是贏分大於 0 的機率。
func (s *Stats) HitRate() *big.Rat {
	return big.NewRat(s.Count(func(win int64) bool { return win > 0 }), s.Cycle)
}

// Variance 是一局贏分的變異數，單位是總押注²。
func (s *Stats) Variance() *big.Rat {
	second := new(big.Rat).SetFrac(s.SumSquares(), new(big.Int).Mul(big.NewInt(s.Cycle), big.NewInt(s.Units*s.Units)))
	mean := s.RTP()
	return second.Sub(second, mean.Mul(mean, mean))
}

// Shares 是每個符號對 RTP 的貢獻（每單位總押注），照符號的順序。
func (s *Stats) Shares() []*big.Rat {
	out := make([]*big.Rat, len(s.Paid))
	for i, n := range s.Paid {
		out[i] = big.NewRat(n, s.Cycle*s.Units)
	}
	return out
}

// Awards 是觸發的組合加總的轉數 ΣN、轉數平方 ΣN² 與基本局贏分乘轉數 Σb·N（沒觸發的組合 N = 0）。
func (s *Stats) Awards() (n, n2, winN *big.Int) {
	n, n2, winN = new(big.Int), new(big.Int), new(big.Int)
	for tr, count := range s.Triggered {
		c, spins := big.NewInt(count), big.NewInt(int64(tr.Spins))
		n.Add(n, new(big.Int).Mul(c, spins))
		n2.Add(n2, new(big.Int).Mul(c, new(big.Int).Mul(spins, spins)))
		winN.Add(winN, new(big.Int).Mul(c, new(big.Int).Mul(spins, big.NewInt(tr.Win))))
	}
	return n, n2, winN
}

// TriggerRate 是觸發免費遊戲的機率。
func (s *Stats) TriggerRate() *big.Rat {
	var n int64
	for _, count := range s.Triggered {
		n += count
	}
	return big.NewRat(n, s.Cycle)
}

// Model 是只有基本局（沒有免費遊戲）時，蒙地卡羅比對用的精確值。
func (s *Stats) Model() Model {
	return Model{Units: s.Units, RTP: s.RTP(), Variance: s.Variance(), HitRate: s.HitRate(), TriggerRate: s.TriggerRate()}
}

// Max 是最大的贏分與它的組合數。
func (s *Stats) Max() (win, count int64) {
	for w := range s.Wins {
		win = max(win, w)
	}
	return win, s.Wins[win]
}

// Bucket 是贏分分布的一段。
type Bucket struct {
	Label string // 單位是總押注
	Count int64
}

// Buckets 是贏分分布：0、(0, 1)、[1, 2)、[2, 5) … ≥ 100 總押注。
func (s *Stats) Buckets() []Bucket {
	out := []Bucket{{Label: "0", Count: s.Wins[0]}}
	low := int64(0)
	for _, high := range []int64{1, 2, 5, 10, 20, 50, 100} {
		label := fmt.Sprintf("[%d, %d)", low, high)
		if low == 0 {
			label = fmt.Sprintf("(0, %d)", high)
		}
		from, to := low*s.Units, high*s.Units
		out = append(out, Bucket{Label: label, Count: s.Count(func(win int64) bool { return win > 0 && win >= from && win < to })})
		low = high
	}
	from := low * s.Units
	return append(out, Bucket{Label: fmt.Sprintf("≥ %d", low), Count: s.Count(func(win int64) bool { return win >= from })})
}
