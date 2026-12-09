// Package freegames 是免費遊戲的追加流程（docs/spec/engine.md §5.5）：基本局盤面上的 scatter 個數決定付多少、給幾轉；
// 每一轉從同一局的亂數序列接著抽停點、用專屬輪帶組盤面、交給款式的判獎機制，贏分乘上倍數，記成一轉子局。
package freegames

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
	ErrParams  = errors.New("free-games 機制的參數不合規") // engine.md §4 V8
	ErrStrips  = errors.New("基本局輪帶上的 scatter 太近")  // V8：每一輪的視窗最多一個
	ErrUnbound = errors.New("free-games 還沒有接上判獎機制")
)

// maxStrip 與 V10 相同：免費輪帶每條最多幾格。
const maxStrip = 1000

type params struct {
	Scatter    string `yaml:"scatter"`
	Awards     awards `yaml:"awards"`
	Multiplier int64  `yaml:"multiplier"`
	StripsFile string `yaml:"strips_file"`
}

// awards 是 {個數: 次數}。盤面最多 6 輪（V2），個數只會是 1–6，所以寫成六個欄位；
// 不用 map：機制套件不走訪 map（mech 的 TestMechanicsArePure）。多出來的個數由嚴格解碼擋下。
type awards struct {
	N1 int `yaml:"1"`
	N2 int `yaml:"2"`
	N3 int `yaml:"3"`
	N4 int `yaml:"4"`
	N5 int `yaml:"5"`
	N6 int `yaml:"6"`
}

func (a awards) list() [7]int { return [7]int{0, a.N1, a.N2, a.N3, a.N4, a.N5, a.N6} }

type stripsFile struct {
	Strips []string `yaml:"strips"`
}

// Mechanic 實作 mech.Mechanic。
type Mechanic struct{}

// New 建立 free-games 機制。
func New() Mechanic { return Mechanic{} }

// ID 對應資料檔的 mechanics[].id。
func (Mechanic) ID() string { return "free-games" }

// Kind 是追加流程。
func (Mechanic) Kind() mech.Kind { return mech.Feature }

// Compile 檢查參數與免費輪帶（V8）。判獎機制在 Bind 時才接上。
func (Mechanic) Compile(t *sim.Title, p mech.Params) (mech.Compiled, error) {
	var ps params
	if err := p.Decode(&ps); err != nil {
		return nil, fmt.Errorf("%w: params: %w", ErrParams, err)
	}
	scatter := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.ID == ps.Scatter })
	if scatter < 0 || t.Symbols[scatter].Kind != sim.Scatter {
		return nil, fmt.Errorf("%w: scatter %q 要是已宣告、種類是 scatter 的符號", ErrParams, ps.Scatter)
	}
	if ps.Multiplier < 1 {
		return nil, fmt.Errorf("%w: multiplier = %d，要是正整數", ErrParams, ps.Multiplier)
	}
	c := &compiled{t: t, scatter: sim.Symbol(scatter), multiplier: ps.Multiplier, pays: t.Pays[scatter], awards: make([]int, t.Reels+1)}
	for k, n := range ps.Awards.list() {
		switch {
		case n < 0:
			return nil, fmt.Errorf("%w: awards 的 %d 個是 %d 轉，要是非負整數", ErrParams, k, n)
		case n > 0 && k > t.Reels:
			return nil, fmt.Errorf("%w: awards 的個數 %d 超過輪數 %d", ErrParams, k, t.Reels)
		case n > 0:
			c.awards[k] = n
		}
	}
	var file stripsFile
	if err := p.DecodeFile(ps.StripsFile, &file); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrParams, ps.StripsFile, err)
	}
	var err error
	if c.strips, err = parseStrips(t, c.scatter, file.Strips); err != nil {
		return nil, fmt.Errorf("%w: %s 的 %w", ErrParams, ps.StripsFile, err)
	}
	c.canonical = canonical(ps.Scatter, c.awards, ps.Multiplier, file.Strips)
	return c, nil
}

var errStrip = errors.New("免費輪帶不合規")

// parseStrips：條數等於輪數，每條 rows–1000 格、代碼之間恰好一個空白、只用已宣告的代碼、不含 scatter。
func parseStrips(t *sim.Title, scatter sim.Symbol, raw []string) ([][]sim.Symbol, error) {
	if len(raw) != t.Reels {
		return nil, fmt.Errorf("strips 有 %d 條，要 %d: %w", len(raw), t.Reels, errStrip)
	}
	out := make([][]sim.Symbol, len(raw))
	for reel, text := range raw {
		codes := strings.Split(text, " ")
		if len(codes) < t.Rows || len(codes) > maxStrip {
			return nil, fmt.Errorf("strips[%d] 有 %d 格，要在 %d 到 %d: %w", reel, len(codes), t.Rows, maxStrip, errStrip)
		}
		for pos, code := range codes {
			s := slices.IndexFunc(t.Symbols, func(d sim.SymbolDef) bool { return d.Code == code })
			switch {
			case s < 0:
				return nil, fmt.Errorf("strips[%d] 索引 %d 的 %q 不是已宣告的代碼（代碼之間恰好一個空白）: %w", reel, pos, code, errStrip)
			case sim.Symbol(s) == scatter:
				return nil, fmt.Errorf("strips[%d] 索引 %d 是 scatter，免費遊戲裡不能再觸發: %w", reel, pos, errStrip)
			}
			out[reel] = append(out[reel], sim.Symbol(s))
		}
	}
	return out, nil
}

// canonical 是進版本雜湊的標準參數（engine.md §5.5）：個數由小到大、次數為 0 的不列。
func canonical(scatter string, awards []int, multiplier int64, strips []string) string {
	var list []string
	for k, n := range awards {
		if n > 0 {
			list = append(list, strconv.Itoa(k)+":"+strconv.Itoa(n))
		}
	}
	return "scatter=" + scatter + ";awards=" + strings.Join(list, ",") + ";multiplier=" + strconv.FormatInt(multiplier, 10) +
		";strips=" + strings.Join(strips, "/")
}

// compiled 是綁定某一款的 free-games 機制。
type compiled struct {
	t          *sim.Title
	scatter    sim.Symbol
	multiplier int64
	pays       []int64        // 賠付表 scatter 那一列：pays[個數]
	awards     []int          // awards[個數] = 幾轉
	strips     [][]sim.Symbol // 免費輪帶
	canonical  string
	eval       mech.Compiled // 款式的判獎機制；Bind 之後才有
	free       *sim.Machine  // 免費輪帶加判獎機制；子局在它的工作區算
}

// Info 見 mech.Info：名目抽樣 = 輪數 × 最多幾轉（V13）。
func (c *compiled) Info() mech.Info {
	return mech.Info{Canonical: c.canonical, MaxDraws: c.t.Reels * slices.Max(c.awards), UsesScatter: true}
}

// Bind 接上款式的判獎機制（engine.md §10 第 1 項），之後才能開獎與算期望值。
func (c *compiled) Bind(eval mech.Compiled) error {
	free, err := sim.NewMachine(sim.Config{Title: c.t, Units: eval.Info().Units, Strips: c.strips, Steps: []sim.Step{eval}})
	if err != nil {
		return fmt.Errorf("免費輪帶: %w", err)
	}
	c.eval, c.free = eval, free
	return nil
}

// Free 是免費遊戲用的 Machine：免費輪帶加判獎機制；Bind 之前是 nil。數學報告拿它窮舉免費輪帶。
func (c *compiled) Free() *sim.Machine { return c.free }

// Multiplier 是免費遊戲贏分的倍數。
func (c *compiled) Multiplier() int64 { return c.multiplier }

// Award 是 engine.md §5.5 的步驟 1、2：數基本局盤面的 scatter、付 scatter 的贏分，回傳要給幾轉。
// 不抽亂數，所以數學報告的全窮舉也用它。
func (c *compiled) Award(s *sim.Spin) (int, error) {
	k := 0
	for _, x := range s.Window() {
		if x == c.scatter {
			k++
		}
	}
	if k >= len(c.pays) { // V8 的間距保證每輪最多一個，不會發生
		return 0, fmt.Errorf("盤面上有 %d 個 scatter，超過輪數: %w", k, ErrStrips)
	}
	if c.pays[k] > 0 {
		s.AddWin(sim.Win{Symbol: c.scatter, Count: k, Multiplier: c.pays[k]})
	}
	return c.awards[k], nil
}

// Apply 是 engine.md §5.5 的步驟 1–3。
func (c *compiled) Apply(s *sim.Spin) error {
	if c.free == nil {
		return ErrUnbound
	}
	spins, err := c.Award(s)
	if err != nil {
		return err
	}
	sub := c.free.NewSpin(nil)
	for range spins {
		stops := make([]int, len(c.strips))
		for reel, strip := range c.strips {
			v, err := s.Draw(uint64(len(strip)))
			if err != nil {
				return fmt.Errorf("免費遊戲第 %d 輪的停點: %w", reel+1, err)
			}
			stops[reel] = int(v)
			sub.SetStop(reel, int(v))
		}
		if _, err := sub.Evaluate(); err != nil {
			return fmt.Errorf("免費遊戲判獎: %w", err)
		}
		wins := slices.Clone(sub.Wins())
		for i := range wins {
			wins[i].Multiplier *= c.multiplier
		}
		s.AddSub(sim.Sub{Stops: stops, Window: slices.Clone(sub.Window()), Wins: wins})
	}
	return nil
}

// ExpectedReturn 是 scatter 賠付加免費遊戲的期望贏分（每單位總押注，engine.md §5.5）：
// Σ_k P(K = k) × (pay(k) / units + awards[k] × multiplier × 判獎機制對免費輪帶的期望值)。
// P(K = k) 是各輪「視窗裡 scatter 格數」分布的卷積；同時檢查 V8 的 scatter 間距。
func (c *compiled) ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error) {
	if c.eval == nil {
		return nil, ErrUnbound
	}
	if len(strips) != c.t.Reels {
		return nil, fmt.Errorf("%d 條輪帶、%d 輪: %w", len(strips), c.t.Reels, ErrStrips)
	}
	dist := []*big.Int{big.NewInt(1)} // dist[k] = 前幾輪合計 k 個 scatter 的停點組合數
	cycle := big.NewInt(1)
	for reel, strip := range strips {
		perReel, err := c.scatterCounts(reel, strip)
		if err != nil {
			return nil, err
		}
		next := make([]*big.Int, len(dist)+1)
		for i := range next {
			next[i] = new(big.Int)
		}
		for k, n := range dist {
			next[k].Add(next[k], new(big.Int).Mul(n, big.NewInt(perReel[0])))
			next[k+1].Add(next[k+1], new(big.Int).Mul(n, big.NewInt(perReel[1])))
		}
		dist = next
		cycle.Mul(cycle, big.NewInt(int64(len(strip))))
	}
	perSpin, err := c.eval.ExpectedReturn(c.strips)
	if err != nil {
		return nil, fmt.Errorf("免費輪帶的期望值: %w", err)
	}
	units := big.NewRat(c.eval.Info().Units, 1)
	sum := new(big.Rat)
	for k, n := range dist {
		value := new(big.Rat).Quo(big.NewRat(c.pays[k], 1), units)
		value.Add(value, new(big.Rat).Mul(perSpin, big.NewRat(int64(c.awards[k])*c.multiplier, 1)))
		sum.Add(sum, value.Mul(value, new(big.Rat).SetInt(n)))
	}
	return sum.Quo(sum, new(big.Rat).SetInt(cycle)), nil
}

// scatterCounts 是一輪停在各個位置時，視窗裡沒有、有一個 scatter 的停點數。任兩個 scatter 的循環距離至少 rows（V8），所以不會有兩個。
func (c *compiled) scatterCounts(reel int, strip []sim.Symbol) ([2]int64, error) {
	var at []int
	for i, s := range strip {
		if s == c.scatter {
			at = append(at, i)
		}
	}
	for i := range at {
		for j := range i {
			if d := at[i] - at[j]; min(d, len(strip)-d) < c.t.Rows {
				return [2]int64{}, fmt.Errorf("第 %d 輪索引 %d 與 %d 的 scatter 相距不到 %d 格: %w", reel+1, at[j], at[i], c.t.Rows, ErrStrips)
			}
		}
	}
	with := int64(len(at) * c.t.Rows) // 每個 scatter 出現在 rows 個停點的視窗裡，互不重疊
	return [2]int64{int64(len(strip)) - with, with}, nil
}
