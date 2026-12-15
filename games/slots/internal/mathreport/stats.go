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
	// Classes 是追加流程把基本局盤面歸成的類別（engine.md §11 第 3 項，例如鎖定重轉的起始顆數）；沒有這種追加流程時是 nil。
	// 有的時候，上面的欄位只是基本局；RTP、命中頻率、變異數與最大贏分是整局，以複合和合成。
	Classes []Class
	// Banked 是追加流程存起來、之後才付（見 Banked 介面）：類別的追加是存入的值；命中與「贏分 ≥ 總押注」只算基本局，最大入帳用 Class.Pay。
	Banked bool
	// Subs 是「一局有幾個子局 → 組合數」（例如連消的掉落次數，engine.md §5.7）；Later 是子局贏分的總和（線注），已算在 Wins 與 Pays 裡。
	// 追加流程用複合和的款式只窮舉基本局，兩者都只有 0 個子局。
	Subs  []int64
	Later int64
}

// Class 是落在同一個類別的停輪組合：基本局的統計，加上追加流程在這一類的條件分布（單位都是線注）。
type Class struct {
	Count int64 // 組合數
	Sum   int64 // Σ 基本局贏分
	Max   int64 // 最大的基本局贏分；Count 是 0 時不用
	Hits  int64 // 基本局贏分 > 0 的組合數
	GeBet int64 // 基本局贏分 ≥ 總押注的組合數
	// 追加贏分的條件期望值、二階動差、下限與上限；類別 0 是沒觸發，全部是 0。由 Analyze 依追加流程填入。
	Mean, Second *big.Rat
	Low, High    int64
	// Pay 是存起來的追加流程在這一類最多付出多少（線注）；其他時候是 0。
	Pay int64
}

// Exhaust 走過全部停輪組合，每一個都跑真正的判獎。還要抽樣的機制不能窮舉，會得到 sim.ErrNoSource。
func Exhaust(machines Machines, run Runner) (*Stats, error) { return exhaust(machines, nil, run) }

// Classifier 把基本局盤面歸成類別 0 … Classes()−1（見 Compound）。
type Classifier interface {
	Classes() int
	Class(window []sim.Symbol) int
}

// exhaust 同 Exhaust；classify 不是 nil 時另外依類別統計（machines 交出的是只有判獎機制的 Machine）。
func exhaust(machines Machines, classify Classifier, run Runner) (*Stats, error) {
	m, err := machines()
	if err != nil {
		return nil, err
	}
	first := len(m.Strips()[0])
	parts, errs := make([]*Stats, first), make([]error, first)
	run(first, func(stop int) { parts[stop], errs[stop] = exhaustFrom(machines, classify, stop) })
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("窮舉: %w", err)
	}
	total := newStats(m, classify)
	for _, p := range parts {
		total.add(p)
	}
	return total, nil
}

func newStats(m *sim.Machine, classify Classifier) *Stats {
	n := len(m.Title().Symbols)
	s := &Stats{Units: m.Units(), Wins: make(map[int64]int64), Lines: make([][]int64, n), Pays: make([][]int64, n)}
	if classify != nil {
		s.Classes = make([]Class, classify.Classes())
	}
	for i := range n {
		s.Lines[i] = make([]int64, m.Title().Reels+1)
		s.Pays[i] = make([]int64, m.Title().Reels+1)
	}
	return s
}

// exhaustFrom 固定第 1 輪的停點，走過其他輪的全部組合；最後一輪轉得最快。
func exhaustFrom(machines Machines, classify Classifier, stop int) (*Stats, error) {
	m, err := machines()
	if err != nil {
		return nil, err
	}
	strips, st, s := m.Strips(), newStats(m, classify), m.NewSpin(nil)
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
		for _, sub := range s.Subs() {
			for _, w := range sub.Wins {
				st.Lines[w.Symbol][w.Count]++
				st.Pays[w.Symbol][w.Count] += w.Multiplier
				st.Later += w.Multiplier
			}
		}
		st.Subs = tally(st.Subs, len(s.Subs()), 1)
		if classify != nil {
			c := &st.Classes[classify.Class(s.Window())]
			c.add(win, 1, win, b2i(win > 0), b2i(win >= st.Units))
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

func (c *Class) add(sum, count, most, hits, geBet int64) {
	if count > 0 && (c.Count == 0 || most > c.Max) {
		c.Max = most
	}
	c.Sum += sum
	c.Count += count
	c.Hits += hits
	c.GeBet += geBet
}

// tally 把 n 加到 counts[k]，不夠長就補長。
func tally(counts []int64, k int, n int64) []int64 {
	for len(counts) <= k {
		counts = append(counts, 0)
	}
	counts[k] += n
	return counts
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Stats) add(o *Stats) {
	for i := range o.Classes {
		c := o.Classes[i]
		s.Classes[i].add(c.Sum, c.Count, c.Max, c.Hits, c.GeBet)
	}
	s.Cycle += o.Cycle
	s.Later += o.Later
	for k, n := range o.Subs {
		s.Subs = tally(s.Subs, k, n)
	}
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

// WholeSum 是整局贏分的總和（線注，乘上組合數）：基本局的總和，加上每個類別「組合數 × 追加贏分的條件期望值」。
func (s *Stats) WholeSum() *big.Rat {
	out := new(big.Rat).SetInt(s.Sum())
	for _, c := range s.Classes {
		if c.Count > 0 && c.Mean != nil {
			out.Add(out, new(big.Rat).Mul(big.NewRat(c.Count, 1), c.Mean))
		}
	}
	return out
}

// WholeSumSquares 是整局贏分的平方和（線注²，乘上組合數）。X = B + F，F 在同一類別裡與 B 獨立：
// Σ (B + F)² 的期望 = Σ B² + 2 Σ_類別 (Σ B) E[F | 類別] + Σ_類別 組合數 × E[F² | 類別]（第三款規格 §7）。
func (s *Stats) WholeSumSquares() *big.Rat {
	out := new(big.Rat).SetInt(s.SumSquares())
	for _, c := range s.Classes {
		if c.Count == 0 || c.Mean == nil {
			continue
		}
		cross := new(big.Rat).Mul(big.NewRat(2*c.Sum, 1), c.Mean)
		out.Add(out, cross)
		out.Add(out, new(big.Rat).Mul(big.NewRat(c.Count, 1), c.Second))
	}
	return out
}

// RTP 是每單位總押注的期望贏分（整局）。
func (s *Stats) RTP() *big.Rat {
	return new(big.Rat).Quo(s.WholeSum(), big.NewRat(s.Cycle*s.Units, 1))
}

// HitRate 是整局贏分大於 0 的機率。觸發的類別一定有贏分（追加贏分的下限大於 0，Analyze 檢查過）；存起來的追加流程只算基本局。
func (s *Stats) HitRate() *big.Rat {
	return big.NewRat(s.wholeCount(func(c Class) int64 { return c.Hits }, func(win int64) bool { return win > 0 }), s.Cycle)
}

// GeBetRate 是整局贏分 ≥ 總押注的機率。觸發的類別一定算（追加贏分的下限 ≥ 總押注，Analyze 檢查過）；存起來的追加流程只算基本局。
func (s *Stats) GeBetRate() *big.Rat {
	return big.NewRat(s.wholeCount(func(c Class) int64 { return c.GeBet }, func(win int64) bool { return win >= s.Units }), s.Cycle)
}

// TriggerRate 是結果帶面額或子局的機率：追加流程的類別不是 0，或全窮舉帶子局的款式（連消）有子局；兩者都沒有時是 0。
func (s *Stats) TriggerRate() *big.Rat {
	var n int64
	for i, c := range s.Classes {
		if i > 0 {
			n += c.Count
		}
	}
	for k, c := range s.Subs { // 全窮舉帶子局的款式（連消）：有子局的組合；其他款式窮舉裡沒有子局，這一項是 0
		if k > 0 {
			n += c
		}
	}
	return big.NewRat(n, s.Cycle)
}

// wholeCount：沒有類別、或追加流程是存起來的時候，照基本局的分布數；其他時候，類別 0 數基本局，其他類別全部算。
func (s *Stats) wholeCount(base func(Class) int64, match func(win int64) bool) int64 {
	if s.Classes == nil || s.Banked {
		return s.Count(match)
	}
	n := base(s.Classes[0])
	for _, c := range s.Classes[1:] {
		n += c.Count
	}
	return n
}

// Variance 是一局整局贏分的變異數，單位是總押注²。
func (s *Stats) Variance() *big.Rat {
	second := new(big.Rat).Quo(s.WholeSumSquares(), new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(s.Cycle), big.NewInt(s.Units*s.Units)), big.NewInt(1)))
	mean := s.RTP()
	return second.Sub(second, mean.Mul(mean, mean))
}

// Max 是最大的基本局贏分與它的組合數。
func (s *Stats) Max() (win, count int64) {
	for w := range s.Wins {
		win = max(win, w)
	}
	return win, s.Wins[win]
}

// MaxWin 是整局贏分的最大值（線注）：沒有類別時是基本局的最大值；有的時候是每個類別「最大基本局贏分 + 追加贏分上限」的最大值，
// 兩者都碰得到（同一組停點、追加流程走到上限的機率大於 0）。存起來的追加流程是每個類別「最大基本局贏分 + 最多付出」的最大值。
func (s *Stats) MaxWin() int64 {
	win, _ := s.Max()
	for _, c := range s.Classes {
		switch {
		case c.Count == 0:
		case s.Banked:
			win = max(win, c.Max+c.Pay)
		default:
			win = max(win, c.Max+c.High)
		}
	}
	return win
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
