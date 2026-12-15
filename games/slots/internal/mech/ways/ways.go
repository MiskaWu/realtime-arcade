// Package ways 是路數的判獎機制（docs/spec/engine.md §5.4）：從第 1 輪起連續幾輪都有同一個符號（wild 代替）就算，
// 不看在哪一列；每一輪有幾格，路數就乘幾。不同符號各自成立、相加。
package ways

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 機制的錯誤。
var (
	ErrParams = errors.New("ways 機制的參數不合規") // engine.md §4 V8
	ErrStrips = errors.New("輪帶條數與輪數不符")
)

type params struct {
	MinCount int   `yaml:"min_count"`
	Units    int64 `yaml:"units"`
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 ways 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "ways" }

// Kind 是判獎機制。
func (Mechanic) Kind() mech.Kind { return mech.Evaluator }

// Compile 檢查參數並綁定這一款。
// 溢位：路數最多 5^6（V2 的盤面上限），倍數上限 sim.MaxPay，符號最多 255 種，所以一局的倍數總和 × 線注上限在 int64 內。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	if ps.MinCount < 2 || ps.MinCount > t.Reels {
		return nil, fmt.Errorf("%w: min_count = %d，要在 2 到 %d", ErrParams, ps.MinCount, t.Reels)
	}
	if ps.Units < 1 || ps.Units > sim.MaxUnits {
		return nil, fmt.Errorf("%w: units = %d，要在 1 到 %d", ErrParams, ps.Units, sim.MaxUnits)
	}
	c := &compiled{
		reels:     t.Reels,
		rows:      t.Rows,
		minCount:  ps.MinCount,
		units:     ps.Units,
		wild:      t.Wild(),
		pays:      t.Pays,
		canonical: "min_count=" + strconv.Itoa(ps.MinCount) + ";units=" + strconv.FormatInt(ps.Units, 10),
	}
	for s, row := range t.Pays {
		switch t.Symbols[s].Kind {
		case sim.Wild:
			for n, pay := range row {
				if pay != 0 {
					return nil, fmt.Errorf("%w: wild 沒有自己的賠付，賠付表的 %s %d 連是 %d", ErrParams, t.Symbols[s].ID, n, pay)
				}
			}
		case sim.Normal:
			for n := range ps.MinCount {
				if row[n] != 0 {
					return nil, fmt.Errorf("%w: 賠付表的 %s %d 連有賠付，小於 min_count = %d 的要是 0", ErrParams, t.Symbols[s].ID, n, ps.MinCount)
				}
			}
			c.normal = append(c.normal, sim.Symbol(s))
		case sim.Scatter: // scatter 那一列由追加流程解讀（engine.md §5.5），不參與路數
		}
	}
	return c, nil
}

// compiled 是綁定某一款的 ways 機制。
type compiled struct {
	reels, rows int
	minCount    int
	units       int64
	wild        sim.Symbol
	normal      []sim.Symbol // 一般符號，照符號表的順序
	pays        [][]int64    // pays[符號][連線數]
	canonical   string
}

// Info 見 mech.Info：總押注 = units × 線注，不再抽樣。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, Units: c.units, Judge: Mechanic{}.ID()}
}

// Apply 對目前的盤面判獎，贏分照 Judge 的順序追加。
func (c *compiled) Apply(s *sim.Spin) error {
	for _, w := range c.Judge(s.Window(), nil, nil) {
		s.AddWin(w)
	}
	return nil
}

// Anchor 見 mech.Judge：付錢的符號從 min_count 連起每一種連線數都有賠付時是 min_count，否則是輪數（engine.md §5.7）。
// 理由：那時符號成立 ⇔ 前 min_count 輪都有它或 wild；成立的符號連到的輪數 ≥ min_count，所以前 min_count 輪的中獎格子
// 就是「是成立的符號或 wild」的格子。有某個連線數沒有賠付時，成立與否要看它實際連到哪一輪，就說不出來了。
func (c *compiled) Anchor() int {
	for _, x := range c.normal {
		row := c.pays[x][c.minCount:]
		if slices.Contains(row, 0) && slices.ContainsFunc(row, func(v int64) bool { return v > 0 }) {
			return c.reels
		}
	}
	return c.minCount
}

// Judge 對每個一般符號判獎（engine.md §5.4 第 1–3 步），照符號順序輸出；線號一律 0。
// 中獎的格子（engine.md §5.7 第 2 步）：成立的符號在它連到的那幾輪裡，是它或 wild 的格子。
func (c *compiled) Judge(window []sim.Symbol, hit []bool, wins []sim.Win) []sim.Win {
	for _, x := range c.normal {
		ways, n := int64(1), 0
		for reel := range c.reels {
			k := c.count(window[reel*c.rows:(reel+1)*c.rows], x)
			if k == 0 {
				break
			}
			ways *= k
			n++
		}
		if n < c.minCount || c.pays[x][n] == 0 {
			continue
		}
		wins = append(wins, sim.Win{Symbol: x, Count: n, Multiplier: c.pays[x][n] * ways})
		if hit == nil {
			continue
		}
		for i, s := range window[:n*c.rows] {
			if s == x || s == c.wild {
				hit[i] = true
			}
		}
	}
	return wins
}

// count 是一輪的格子裡是 x 或 wild 的格數。
func (c *compiled) count(cells []sim.Symbol, x sim.Symbol) int64 {
	var k int64
	for _, s := range cells {
		if s == x || s == c.wild {
			k++
		}
	}
	return k
}

// ExpectedReturn 是每單位總押注的期望贏分（engine.md §5.4）：
// Σ_s Σ_n pay(s,n) × Π_{r≤n} E[c_r(s)] × P(c_{n+1}(s) = 0)。各輪停點獨立，所以乘積的期望值是期望值的乘積；
// E[c_r] 只看符號數，P(c_r = 0) 逐一走過停點計數。與 Apply 是兩種算法，測試以窮舉互相驗證。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	if len(strips) != c.reels {
		return nil, fmt.Errorf("%d 條輪帶、%d 輪: %w", len(strips), c.reels, ErrStrips)
	}
	cycle := big.NewInt(1)
	for _, strip := range strips {
		cycle.Mul(cycle, big.NewInt(int64(len(strip))))
	}
	sum := new(big.Int)
	for _, x := range c.normal {
		total, zero := make([]int64, c.reels), make([]int64, c.reels) // Σ_停點 c_r、c_r = 0 的停點數
		for reel, strip := range strips {
			for stop := range strip {
				k := c.countAt(strip, stop, x)
				total[reel] += k
				if k == 0 {
					zero[reel]++
				}
			}
		}
		for n := c.minCount; n <= c.reels; n++ {
			if c.pays[x][n] == 0 {
				continue
			}
			term := big.NewInt(c.pays[x][n])
			for reel := range c.reels {
				switch {
				case reel < n:
					term.Mul(term, big.NewInt(total[reel]))
				case reel == n:
					term.Mul(term, big.NewInt(zero[reel]))
				default:
					term.Mul(term, big.NewInt(int64(len(strips[reel]))))
				}
			}
			sum.Add(sum, term)
		}
	}
	return new(big.Rat).SetFrac(sum, cycle.Mul(cycle, big.NewInt(c.units))), nil
}

// countAt 是停在 stop 時，這一輪的視窗裡是 x 或 wild 的格數。
func (c *compiled) countAt(strip []sim.Symbol, stop int, x sim.Symbol) int64 {
	var k int64
	for row := range c.rows {
		if s := strip[(stop+row)%len(strip)]; s == x || s == c.wild {
			k++
		}
	}
	return k
}
