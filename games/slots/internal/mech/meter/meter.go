// Package meter 是跨局收集條的追加流程（docs/spec/engine.md §5.8）：盤面上每一顆收集符號存「固定倍數 × 這一局的線注」積分，
// 格數到門檻就把存量一次付出、歸零。機制本身只數盤面、不抽亂數；跨局的狀態由結算保存，轉移規則是這個套件的純函式 Rule.Next。
package meter

import (
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 機制的錯誤。
var (
	ErrParams  = errors.New("meter 機制的參數不合規") // engine.md §4 V8
	ErrStrips  = errors.New("輪帶條數與輪數不符")
	ErrUnbound = errors.New("meter 還沒綁定判獎機制")
	// ErrChain 是收集條的節奏算不出來：每局存入格數的機率不合（長度、和不是 1、有負的），或收集符號永遠不出現（永遠不會滿）。
	ErrChain = errors.New("收集條的節奏算不出來")
)

// 參數的範圍（engine.md §5.8）。MaxCells、MaxValue 匯出給要靠上界的地方：營運統計把一局的存量變化存成 int32
// （opsstats 的 rec），存量的上界 (MaxCells − 1) × MaxValue × sim.MaxLineBet 要放得進去，它在編譯時檢查。
const (
	minCells = 2
	MaxCells = 100
	MaxValue = 10_000
)

type params struct {
	Symbol string `yaml:"symbol"`
	Cells  int    `yaml:"cells"`
	Value  int64  `yaml:"value"`
}

// Rule 是一款收集條的規則：滿格的門檻與每一顆存入的值（線注的倍數）。
type Rule struct {
	Cells int
	Value int64
}

// State 是一條收集條：目前的格數與存量（積分）。
type State struct {
	Cells  int
	Banked int64
}

// Next 是 engine.md §5.8 的狀態轉移：存入 d 顆、每顆 Value × 線注；格數到門檻就付出全部存量（含這一局存入的）並歸零，溢出的格數不留。
// 溢位：存量上界 (Cells − 1) × Value × 線注，付出上界 (Cells − 1 + 盤面格數) × Value × 線注，最大約 1.3 × 10⁹，遠小於 int64 與 2^53。
func (r Rule) Next(s State, d int, lineBet int64) (State, int64) {
	next := State{Cells: s.Cells + d, Banked: s.Banked + int64(d)*r.Value*lineBet}
	if next.Cells >= r.Cells {
		return State{}, next.Banked
	}
	return next, 0
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 meter 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "meter" }

// Kind 是追加流程。
func (Mechanic) Kind() mech.Kind { return mech.Feature }

// Compile 檢查參數並綁定這一款（engine.md §5.8 的 V8）。期望值要除以判獎機制的 units，所以算期望值之前要先 Bind。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	sym := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.ID == ps.Symbol })
	switch {
	case sym < 0:
		return nil, fmt.Errorf("%w: symbol %q 不在符號表", ErrParams, ps.Symbol)
	case t.Symbols[sym].Kind != sim.Scatter:
		return nil, fmt.Errorf("%w: symbol %q 不是 scatter", ErrParams, ps.Symbol)
	case slices.ContainsFunc(t.Pays[sym], func(v int64) bool { return v != 0 }):
		return nil, fmt.Errorf("%w: %q 不經判獎付錢，賠付表那一列要全是 0", ErrParams, ps.Symbol)
	case ps.Cells < minCells || ps.Cells > MaxCells:
		return nil, fmt.Errorf("%w: cells = %d，要在 %d 到 %d", ErrParams, ps.Cells, minCells, MaxCells)
	case ps.Value < 1 || ps.Value > MaxValue:
		return nil, fmt.Errorf("%w: value = %d，要在 1 到 %d", ErrParams, ps.Value, MaxValue)
	}
	return &compiled{
		reels: t.Reels, rows: t.Rows, symbol: sim.Symbol(sym), rule: Rule{Cells: ps.Cells, Value: ps.Value},
		canonical: fmt.Sprintf("symbol=%s;cells=%d;value=%d", ps.Symbol, ps.Cells, ps.Value),
	}, nil
}

// compiled 是綁定某一款的 meter。
type compiled struct {
	reels, rows int
	symbol      sim.Symbol
	rule        Rule
	units       int64 // 判獎機制的 units；Bind 之後才有
	canonical   string
}

// Info 見 mech.Info：不抽亂數（V13 = 0）。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, UsesScatter: true}
}

// Rule 是這一款收集條的規則；結算用它轉移收集條（game-rules §6 第 8 步、§9.4）。
func (c *compiled) Rule() Rule { return c.rule }

// Bind 記下判獎機制的 units。判獎機制只接 ways 或 lines（V8 最後一項）：收集條只看基本局盤面，別種判獎的盤面與 units 意思未定。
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

// judges 是收集條接得上的判獎機制；機制不留套件層狀態，所以寫成函式。
func judges() []string { return []string{"lines", "ways"} }

// Apply 數基本局盤面上收集符號的格數，記成存入格數；不產生贏分、不抽亂數。
func (c *compiled) Apply(s *sim.Spin) error {
	n := 0
	for _, x := range s.Window() {
		if x == c.symbol {
			n++
		}
	}
	s.SetCollected(n)
	return nil
}

// ExpectedReturn = E[d] × value / units，E[d] = Σ_r rows × count_r / L_r：視窗的每一列都是均勻停點的平移（engine.md §5.8）。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	if c.units == 0 {
		return nil, ErrUnbound
	}
	if len(strips) != c.reels {
		return nil, fmt.Errorf("%d 條，要 %d 條: %w", len(strips), c.reels, ErrStrips)
	}
	ed := new(big.Rat)
	for _, strip := range strips {
		n := 0
		for _, x := range strip {
			if x == c.symbol {
				n++
			}
		}
		ed.Add(ed, big.NewRat(int64(c.rows*n), int64(len(strip))))
	}
	return ed.Mul(ed, big.NewRat(c.rule.Value, c.units)), nil
}

// 以下給數學報告（engine.md §13 第 3 項）：收集條是「存起來、之後才付」的追加流程，基本局的盤面依收集符號數 d 歸類，
// 這一類的「追加」是存入的 d × value 線注，固定不隨機。

// Classes 是類別數：盤面上收集符號的顆數 0 … 格數。
func (c *compiled) Classes() int { return c.reels*c.rows + 1 }

// Class 是盤面上收集符號的顆數，和 Apply 記的存入格數相同。
func (c *compiled) Class(window []sim.Symbol) int {
	n := 0
	for _, x := range window {
		if x == c.symbol {
			n++
		}
	}
	return n
}

// Moments 是存入值的條件期望值與二階動差（線注）；固定，所以是 d × value 與它的平方。
func (c *compiled) Moments(class int) (mean, second *big.Rat) {
	v := int64(class) * c.rule.Value
	return big.NewRat(v, 1), big.NewRat(v*v, 1)
}

// Bounds 是存入值的上下限，兩者相同。
func (c *compiled) Bounds(class int) (low, high int64) {
	v := int64(class) * c.rule.Value
	return v, v
}

// Describe 是報告裡的名稱；每個類別沒有另外的欄。
func (c *compiled) Describe() (name string, columns []string, values func(class int) []*big.Rat) {
	return "收集條", nil, func(int) []*big.Rat { return nil }
}

// Paid 是這一類的局最多付出多少線注（全程同線注）：局前差一格就滿（格數 − 1 格的存量），這一局再存 d 格就滿格付出全部。
// 沒有收集符號的局不會滿。是上限：局前要能停在差一格（有 1 顆的局，就停得到）。
func (c *compiled) Paid(class int) int64 {
	if class == 0 {
		return 0
	}
	return int64(c.rule.Cells-1+class) * c.rule.Value
}

// Fill 是收集條的節奏：p[d] 是一局存入 d 格的機率（d = 0 … 格數上限，長度是 Classes()），
// 回答長期下每局滿格的機率，以及滿格時總格數 j 的分布 at[j]（長度是門檻 + 格數上限；j 小於門檻的位置是 0）。
func (c *compiled) Fill(p []*big.Rat) (rate *big.Rat, at []*big.Rat, err error) {
	if len(p) != c.Classes() {
		return nil, nil, fmt.Errorf("%w: %d 個機率，要 %d 個", ErrChain, len(p), c.Classes())
	}
	return c.rule.Fill(p)
}

// Fill 同上，p 的長度不限（至少 2）。每次滿格後歸零，所以兩次滿格之間是獨立同分布的一輪（更新過程）：
// 每局滿格的機率是「從 0 格起到滿格（含那一局）平均幾局」的倒數，滿格時的格數分布就是一輪結束時的分布。
// 從 m 格起平均還要 T(m) 局：T(m) = 1 + Σ_{d, m+d < 門檻} p[d] T(m + d)；d = 0 那一項移到左邊除掉，從門檻 − 1 往下算；
// 結束時的格數分布同理。全部是有理數，結果精確。
func (r Rule) Fill(p []*big.Rat) (rate *big.Rat, at []*big.Rat, err error) {
	sum := new(big.Rat)
	for d, x := range p {
		if x.Sign() < 0 {
			return nil, nil, fmt.Errorf("%w: p[%d] = %s 是負的", ErrChain, d, x)
		}
		sum.Add(sum, x)
	}
	one := big.NewRat(1, 1)
	if len(p) < 2 || sum.Cmp(one) != 0 {
		return nil, nil, fmt.Errorf("%w: %d 個機率，和是 %s", ErrChain, len(p), sum)
	}
	stay := new(big.Rat).Sub(one, p[0])
	if stay.Sign() == 0 {
		return nil, nil, fmt.Errorf("%w: 收集符號永遠不出現", ErrChain)
	}
	span := len(p) - 1 // 滿格時的總格數是門檻 … 門檻 + span − 1
	rounds := make([]*big.Rat, r.Cells)
	ends := make([][]*big.Rat, r.Cells)
	for m := r.Cells - 1; m >= 0; m-- {
		t := big.NewRat(1, 1)
		end := make([]*big.Rat, span)
		for i := range end {
			end[i] = new(big.Rat)
		}
		for d := 1; d < len(p); d++ {
			if p[d].Sign() == 0 {
				continue
			}
			if m+d >= r.Cells {
				end[m+d-r.Cells].Add(end[m+d-r.Cells], p[d])
				continue
			}
			t.Add(t, new(big.Rat).Mul(p[d], rounds[m+d]))
			for i, x := range ends[m+d] {
				end[i].Add(end[i], new(big.Rat).Mul(p[d], x))
			}
		}
		rounds[m] = t.Quo(t, stay)
		for i := range end {
			end[i].Quo(end[i], stay)
		}
		ends[m] = end
	}
	at = make([]*big.Rat, r.Cells+span)
	for j := range at {
		at[j] = new(big.Rat)
		if j >= r.Cells {
			at[j] = ends[0][j-r.Cells]
		}
	}
	return new(big.Rat).Inv(rounds[0]), at, nil
}
