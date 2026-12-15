// Package holdrespin 是鎖定重轉的追加流程（docs/spec/engine.md §5.6）：基本局盤面上的某個 scatter 夠多就觸發，
// 那些格子鎖住並各帶一個面額；之後重轉幾次，每次每個空格各自有機會出一顆新的，出了就鎖住、次數補回；
// 次數用完或盤面全滿時，收下全部面額，全滿再加滿盤獎。
package holdrespin

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 機制的錯誤。
var (
	ErrParams  = errors.New("hold-respin 機制的參數不合規") // engine.md §4 V8
	ErrStrips  = errors.New("輪帶條數與輪數不符")
	ErrUnbound = errors.New("hold-respin 還沒綁定判獎機制")
)

// 參數的範圍（engine.md §5.6）。
const (
	maxRespins = 10
	maxOddsDen = 1 << 32
	maxValues  = 64
	maxValue   = 10_000
	maxFull    = 100_000
)

type params struct {
	Symbol  string  `yaml:"symbol"`
	Trigger int     `yaml:"trigger"`
	Respins int     `yaml:"respins"`
	Odds    string  `yaml:"odds"`
	Values  []int64 `yaml:"values"`
	Full    int64   `yaml:"full"`
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 hold-respin 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "hold-respin" }

// Kind 是追加流程。
func (Mechanic) Kind() mech.Kind { return mech.Feature }

// Compile 檢查參數並綁定這一款（engine.md §5.6 的 V8）。面額要乘判獎機制的 units，所以開獎與算期望值之前要先 Bind。
// 溢位：一格最多 10,000 × 15,625（sim.MaxUnits），格數最多 30（V2），加滿盤獎 100,000 × 15,625，乘上線注上限 1,000 仍在 int64 與 2^53 內。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	cells := t.Reels * t.Rows
	sym, ok := lookup(t, ps.Symbol)
	switch {
	case !ok:
		return nil, fmt.Errorf("%w: symbol %q 不在符號表", ErrParams, ps.Symbol)
	case t.Symbols[sym].Kind != sim.Scatter:
		return nil, fmt.Errorf("%w: symbol %q 不是 scatter", ErrParams, ps.Symbol)
	case slices.ContainsFunc(t.Pays[sym], func(v int64) bool { return v != 0 }):
		return nil, fmt.Errorf("%w: %q 不經判獎付錢，賠付表那一列要全是 0", ErrParams, ps.Symbol)
	case ps.Trigger < 1 || ps.Trigger > cells:
		return nil, fmt.Errorf("%w: trigger = %d，要在 1 到 %d（格數）", ErrParams, ps.Trigger, cells)
	case ps.Respins < 1 || ps.Respins > maxRespins:
		return nil, fmt.Errorf("%w: respins = %d，要在 1 到 %d", ErrParams, ps.Respins, maxRespins)
	case len(ps.Values) < 1 || len(ps.Values) > maxValues:
		return nil, fmt.Errorf("%w: values 有 %d 格，要 1 到 %d 格", ErrParams, len(ps.Values), maxValues)
	case slices.ContainsFunc(ps.Values, func(v int64) bool { return v < 1 || v > maxValue }):
		return nil, fmt.Errorf("%w: values %v 每格要在 1 到 %d", ErrParams, ps.Values, maxValue)
	case ps.Full < 0 || ps.Full > maxFull:
		return nil, fmt.Errorf("%w: full = %d，要在 0 到 %d", ErrParams, ps.Full, maxFull)
	}
	num, den, err := parseOdds(ps.Odds)
	if err != nil {
		return nil, err
	}
	vals := make([]string, len(ps.Values))
	for i, v := range ps.Values {
		vals[i] = strconv.FormatInt(v, 10)
	}
	free := cells - ps.Trigger
	return &compiled{
		reels: t.Reels, rows: t.Rows, symbol: sym, trigger: ps.Trigger, respins: ps.Respins,
		num: num, den: den, values: slices.Clone(ps.Values), full: ps.Full,
		canonical: fmt.Sprintf("symbol=%s;trigger=%d;respins=%d;odds=%d/%d;values=%s;full=%d",
			ps.Symbol, ps.Trigger, ps.Respins, num, den, strings.Join(vals, ","), ps.Full),
		maxDraws: cells + ps.Respins*(free+1)*free,
	}, nil
}

// parseOdds 解 "p/q"：既約、0 < p < q ≤ 2^32。
func parseOdds(s string) (num, den uint64, err error) {
	a, b, ok := strings.Cut(s, "/")
	if ok {
		num, err = strconv.ParseUint(a, 10, 64)
	}
	if ok && err == nil {
		den, err = strconv.ParseUint(b, 10, 64)
	}
	switch {
	case !ok || err != nil:
		return 0, 0, fmt.Errorf("%w: odds %q 要寫成 p/q", ErrParams, s)
	case num == 0 || num >= den || den > maxOddsDen:
		return 0, 0, fmt.Errorf("%w: odds %q 要 0 < p < q ≤ 2^32", ErrParams, s)
	case gcd(num, den) != 1:
		return 0, 0, fmt.Errorf("%w: odds %q 不是既約分數", ErrParams, s)
	}
	return num, den, nil
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// compiled 是綁定某一款的 hold-respin。
type compiled struct {
	reels, rows int
	symbol      sim.Symbol
	trigger     int
	respins     int
	num, den    uint64
	values      []int64 // 總押注的倍數
	full        int64   // 總押注的倍數
	units       int64   // 判獎機制的 units；Bind 之後才有
	canonical   string
	maxDraws    int
}

// Info 見 mech.Info。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, MaxDraws: c.maxDraws, UsesScatter: true}
}

// Bind 記下判獎機制的 units：面額與滿盤獎是總押注的倍數，存成線注的倍數要乘它（engine.md §5.6）。
// 判獎機制只接 ways 或 lines（V8 最後一項）：鎖定重轉只看盤面收集，不呼叫判獎機制，別種判獎的 units 意思未定。
func (c *compiled) Bind(evaluator mech.Compiled) error {
	info := evaluator.Info()
	if !slices.Contains(judges(), info.Judge) {
		return fmt.Errorf("%w: 判獎機制是 %q，只接 %v", ErrParams, info.Judge, judges())
	}
	if info.Units < 1 {
		return fmt.Errorf("%w: 判獎機制沒有 units", ErrParams)
	}
	c.units = info.Units
	return nil
}

// judges 是鎖定重轉接得上的判獎機制（engine.md §5.6 V8）；機制不留套件層狀態，所以寫成函式。
func judges() []string { return []string{"lines", "ways"} }

// Apply 照 engine.md §5.6 的步驟，接在判獎機制之後；亂數照 game-rules §4 接在停點之後。
func (c *compiled) Apply(s *sim.Spin) error {
	if c.units == 0 {
		return ErrUnbound
	}
	window := s.Window()
	k := 0
	for _, x := range window {
		if x == c.symbol {
			k++
		}
	}
	if k < c.trigger { // 第 1 步：沒觸發，不抽亂數
		return nil
	}
	lock := make([]int64, len(window))
	for i, x := range window { // 第 2 步：依格子順序替每一顆抽面額
		if x != c.symbol {
			continue
		}
		v, err := c.drawValue(s)
		if err != nil {
			return err
		}
		lock[i] = v
	}
	s.SetValues(lock)
	locked := k
	for left, turn := c.respins, 1; left > 0 && locked < len(lock); turn++ { // 第 3 步
		fresh := 0
		for i := range lock { // 一轉裡只有正在走的那一格會被鎖住，所以照順序走、跳過已鎖的，走到的就是這一轉開始時的空格
			if lock[i] != 0 {
				continue
			}
			u, err := s.Draw(c.den)
			if err != nil {
				return fmt.Errorf("第 %d 轉第 %d 格: %w", turn, i+1, err)
			}
			if u >= c.num {
				continue
			}
			if lock[i], err = c.drawValue(s); err != nil {
				return fmt.Errorf("第 %d 轉第 %d 格的面額: %w", turn, i+1, err)
			}
			fresh++
		}
		locked += fresh
		if fresh > 0 {
			left = c.respins
		} else {
			left--
		}
		s.AddSub(sim.Sub{Values: slices.Clone(lock)})
	}
	var sum int64
	for _, v := range lock {
		sum += v
	}
	s.AddWin(sim.Win{Symbol: c.symbol, Count: locked, Multiplier: sum}) // 第 4 步：收集
	if locked == len(lock) && c.full > 0 {
		s.AddWin(sim.Win{Symbol: c.symbol, Count: locked, Multiplier: c.full * c.units}) // 滿盤獎
	}
	return nil
}

// drawValue 抽一顆的面額，存成線注的倍數。
func (c *compiled) drawValue(s *sim.Spin) (int64, error) {
	i, err := s.Draw(uint64(len(c.values)))
	if err != nil {
		return 0, fmt.Errorf("抽面額: %w", err)
	}
	return c.values[i] * c.units, nil
}

// Moments 是觸發後結束時的統計：每個起始顆數 k 的 E[L]、E[L²] 與全滿機率（L 是結束時鎖住的格數），
// 由 (鎖住的格數, 剩餘次數) 這條沒有回圈的鏈倒推，全部是精確有理數（engine.md §5.6）。數學報告用二階動差算變異數。
type Moments struct {
	EL, EL2, Full []*big.Rat // 索引是起始顆數 k，0 … 格數；k < trigger 的不用
}

// Chain 算 Moments。
func (c *compiled) Chain() Moments {
	cells := c.reels * c.rows
	p := new(big.Rat).SetFrac(new(big.Int).SetUint64(c.num), new(big.Int).SetUint64(c.den))
	q := new(big.Rat).Sub(big.NewRat(1, 1), p)
	// v[f][r]：鎖住 f 格、還剩 r 次時，結束的 (E[L], E[L²], P(全滿))。f 由大到小算：f 只增不減。
	type state struct{ el, el2, full *big.Rat }
	v := make([][]state, cells+1)
	for f := cells; f >= 0; f-- {
		v[f] = make([]state, c.respins+1)
		for r := 0; r <= c.respins; r++ {
			fl := big.NewRat(int64(f), 1)
			if f == cells || r == 0 {
				full := big.NewRat(0, 1)
				if f == cells {
					full = big.NewRat(1, 1)
				}
				v[f][r] = state{fl, new(big.Rat).Mul(fl, fl), full}
				continue
			}
			n := cells - f
			st := state{new(big.Rat), new(big.Rat), new(big.Rat)}
			for j := 0; j <= n; j++ {
				w := binom(n, j, p, q)
				next := v[f][r-1]
				if j > 0 {
					next = v[f+j][c.respins]
				}
				st.el.Add(st.el, new(big.Rat).Mul(w, next.el))
				st.el2.Add(st.el2, new(big.Rat).Mul(w, next.el2))
				st.full.Add(st.full, new(big.Rat).Mul(w, next.full))
			}
			v[f][r] = st
		}
	}
	m := Moments{EL: make([]*big.Rat, cells+1), EL2: make([]*big.Rat, cells+1), Full: make([]*big.Rat, cells+1)}
	for k := c.trigger; k <= cells; k++ {
		s := v[k][c.respins]
		m.EL[k], m.EL2[k], m.Full[k] = s.el, s.el2, s.full
	}
	return m
}

// binom 是 C(n, j) p^j q^(n−j)。
func binom(n, j int, p, q *big.Rat) *big.Rat {
	out := new(big.Rat).SetInt(new(big.Int).Binomial(int64(n), int64(j)))
	for range j {
		out.Mul(out, p)
	}
	for range n - j {
		out.Mul(out, q)
	}
	return out
}

// Triggers 是每輪停點獨立時，盤面上 symbol 顆數 K 的分布：P(K = k) 的分子（分母是各輪長度的乘積），索引是 k。
// 每一輪逐一走過停點數視窗裡的顆數，再把各輪的分布卷積起來。
func (c *compiled) Triggers(strips [][]sim.Symbol) ([]*big.Int, error) {
	if len(strips) != c.reels {
		return nil, fmt.Errorf("%d 條輪帶、%d 輪: %w", len(strips), c.reels, ErrStrips)
	}
	dist := []*big.Int{big.NewInt(1)}
	for _, strip := range strips {
		per := make([]int64, c.rows+1)
		for stop := range strip {
			n := 0
			for row := range c.rows {
				if strip[(stop+row)%len(strip)] == c.symbol {
					n++
				}
			}
			per[n]++
		}
		next := make([]*big.Int, len(dist)+c.rows)
		for i := range next {
			next[i] = new(big.Int)
		}
		for a, x := range dist {
			for b, y := range per {
				next[a+b].Add(next[a+b], new(big.Int).Mul(x, big.NewInt(y)))
			}
		}
		dist = next
	}
	return dist, nil
}

// ExpectedReturn 是每單位總押注的期望贏分（engine.md §5.6）：Σ_{k ≥ trigger} P(K = k) × (E[L | k] × E[V] + P(全滿 | k) × full)。
// 面額與「出不出新的」用不同次的抽樣，每一次都精確均勻、互相獨立，所以面額總和的期望值是 E[L] × E[V]。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	dist, err := c.Triggers(strips)
	if err != nil {
		return nil, err
	}
	cycle := big.NewInt(1)
	for _, strip := range strips {
		cycle.Mul(cycle, big.NewInt(int64(len(strip))))
	}
	ev, _ := c.valueMoments()
	m := c.Chain()
	out := new(big.Rat)
	for k := c.trigger; k < len(dist); k++ {
		term := new(big.Rat).Mul(m.EL[k], ev)
		term.Add(term, new(big.Rat).Mul(m.Full[k], big.NewRat(c.full, 1)))
		out.Add(out, term.Mul(term, new(big.Rat).SetFrac(dist[k], cycle)))
	}
	return out, nil
}

func lookup(t *sim.Title, id string) (sim.Symbol, bool) {
	for i, s := range t.Symbols {
		if s.ID == id {
			return sim.Symbol(i), true
		}
	}
	return 0, false
}

// 下面是數學報告用的部分（engine.md §11 第 3 項）：盤面先歸成類別（起始顆數 k；沒觸發是 0），
// 同一類別的收集同分布、與基本局的贏分無關，數學報告窮舉基本局後以複合和合成整局。單位是線注。

// Classes 是類別數：0 … 格數。
func (c *compiled) Classes() int { return c.reels*c.rows + 1 }

// Class 是盤面的類別：scatter 格數 k，沒觸發是 0。
func (c *compiled) Class(window []sim.Symbol) int {
	k := 0
	for _, x := range window {
		if x == c.symbol {
			k++
		}
	}
	if k < c.trigger {
		return 0
	}
	return k
}

// Moments 是類別 k 的收集（含滿盤獎）的 E[F] 與 E[F²]（線注、線注²），第三款規格 §7：
// F = units × (S + full × 1{全滿})，S 是面額總和；E[S] = E[L] E[V]，E[S²] = E[L] Var(V) + E[L²] E[V]²，
// 全滿時 L = 格數，所以 E[S × 1{全滿}] = 格數 × E[V] × P(全滿)。
func (c *compiled) Moments(class int) (mean, second *big.Rat) {
	if class < c.trigger { // 類別 0 是沒觸發；1 … trigger−1 不會出現
		return new(big.Rat), new(big.Rat)
	}
	m := c.Chain()
	ev, ev2 := c.valueMoments()
	cells := big.NewRat(int64(c.reels*c.rows), 1)
	full := big.NewRat(c.full, 1)
	pf := m.Full[class]
	mean = new(big.Rat).Mul(m.EL[class], ev)
	mean.Add(mean, new(big.Rat).Mul(full, pf))
	variance := new(big.Rat).Sub(ev2, new(big.Rat).Mul(ev, ev))
	second = new(big.Rat).Mul(m.EL[class], variance)
	second.Add(second, new(big.Rat).Mul(m.EL2[class], new(big.Rat).Mul(ev, ev)))
	cross := new(big.Rat).Mul(big.NewRat(2, 1), full)
	cross.Mul(cross, cells).Mul(cross, ev).Mul(cross, pf)
	second.Add(second, cross)
	second.Add(second, new(big.Rat).Mul(new(big.Rat).Mul(full, full), pf))
	u := big.NewRat(c.units, 1)
	mean.Mul(mean, u)
	second.Mul(second, u).Mul(second, u)
	return mean, second
}

// Bounds 是類別 k 的收集的下限與上限（線注），兩者都碰得到：最少是之後都沒出新的、每顆都是最小面額（一開始就全滿時另加滿盤獎）；
// 最多是全滿、每顆最大面額、加滿盤獎。
func (c *compiled) Bounds(class int) (low, high int64) {
	if class < c.trigger {
		return 0, 0
	}
	cells := c.reels * c.rows
	low = int64(class) * slices.Min(c.values)
	if class == cells {
		low += c.full
	}
	return low * c.units, (int64(cells)*slices.Max(c.values) + c.full) * c.units
}

// valueMoments 是面額（總押注的倍數）的 E[V] 與 E[V²]。
func (c *compiled) valueMoments() (ev, ev2 *big.Rat) {
	var s, s2 int64
	for _, v := range c.values {
		s += v
		s2 += v * v
	}
	n := int64(len(c.values))
	return big.NewRat(s, n), big.NewRat(s2, n)
}

// Describe 是數學報告裡的名稱，與每個起始顆數 k 多列的三欄：E[L]、E[L²]、全滿機率（第三款規格 §6.3）。
func (c *compiled) Describe() (name string, columns []string, values func(class int) []*big.Rat) {
	m := c.Chain()
	return "鎖定重轉", []string{"E[L]", "E[L²]", "P(全滿)"}, func(k int) []*big.Rat { return []*big.Rat{m.EL[k], m.EL2[k], m.Full[k]} }
}
