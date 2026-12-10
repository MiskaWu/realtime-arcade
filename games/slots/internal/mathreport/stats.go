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

// Stats 是走過全部停輪組合的結果。贏分的單位是線注。
type Stats struct {
	Cycle int64           // 停輪組合數
	Units int64           // 總押注是線注的幾倍
	Wins  map[int64]int64 // 一局的贏分 → 組合數；含 0
	Lines [][]int64       // [符號][連線數] → 付錢的筆數，全部線加總
	Pays  [][]int64       // [符號][連線數] → 那些筆的倍數總和（線注）；路數的一筆是賠付 × 路數
}

// Exhaust 走過全部停輪組合，每一個都跑真正的判獎。還要抽樣的機制不能窮舉，會得到 sim.ErrNoSource。
func Exhaust(machines Machines, run Runner) (*Stats, error) {
	m, err := machines()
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
	s := &Stats{Units: m.Units(), Wins: make(map[int64]int64), Lines: make([][]int64, n), Pays: make([][]int64, n)}
	for i := range n {
		s.Lines[i] = make([]int64, m.Title().Reels+1)
		s.Pays[i] = make([]int64, m.Title().Reels+1)
	}
	return s
}

// exhaustFrom 固定第 1 輪的停點，走過其他輪的全部組合；最後一輪轉得最快。
func exhaustFrom(machines Machines, stop int) (*Stats, error) {
	m, err := machines()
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
		st.Cycle++
		st.Wins[win]++
		for _, w := range s.Wins() {
			st.Lines[w.Symbol][w.Count]++
			st.Pays[w.Symbol][w.Count] += w.Multiplier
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
	for win, n := range o.Wins {
		s.Wins[win] += n
	}
	for i, row := range o.Lines {
		for j, n := range row {
			s.Lines[i][j] += n
			s.Pays[i][j] += o.Pays[i][j]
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
