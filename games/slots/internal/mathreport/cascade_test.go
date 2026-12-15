package mathreport_test

import (
	"errors"
	"math/big"
	"slices"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mathreport"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/cascade"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// census 是連消機制的剪枝窮舉。
type census interface {
	Census(strips [][]sim.Symbol) (cascade.Census, error)
}

// tampered 交出改過的剪枝窮舉；開獎照舊用原本的連消。
type tampered struct {
	mech.Compiled
	edit func(*cascade.Census)
}

func (t tampered) Census(strips [][]sim.Symbol) (cascade.Census, error) {
	c, err := t.Compiled.(census).Census(strips)
	t.edit(&c)
	return c, err
}

// loadGlacier 只載入第四款一次（載入時要窮舉一次連消，-race 之下約 9 秒）；機制編譯後不再改，幾份小款式共用。
var loadGlacier = sync.OnceValues(func() (*engine.Title, error) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		return nil, err
	}
	return engine.Load(titles.FS, "neon-glacier", reg)
})

// smallGlacier 是第四款的規則（路數加連消）配上每輪 4 格的小輪帶，窮舉只有 4^5 組；edit 不是 nil 時，報告拿到的剪枝窮舉被改過。
func smallGlacier(tb testing.TB, edit func(*cascade.Census)) *engine.Title {
	tb.Helper()
	t, err := loadGlacier()
	if err != nil {
		tb.Fatal(err)
	}
	code := func(s string) []sim.Symbol {
		out := make([]sim.Symbol, len(s))
		for i := range s {
			out[i] = sim.Symbol(slices.IndexFunc(t.Model.Symbols, func(d sim.SymbolDef) bool { return d.Code == s[i:i+1] }))
		}
		return out
	}
	strips := [][]sim.Symbol{code("JQII"), code("IJQI"), code("QIJI"), code("JIIQ"), code("IQIJ")} // 變異數約 1.9 總押注²，蒙地卡羅只跑最少的局數
	m, err := sim.NewMachine(sim.Config{
		Title: t.Model, Version: "small", Strips: strips,
		Units: t.Mechanics[0].Info().Units, Steps: []sim.Step{t.Mechanics[0], t.Mechanics[1]},
	})
	if err != nil {
		tb.Fatal(err)
	}
	mechanics := slices.Clone(t.Mechanics)
	if edit != nil {
		mechanics[1] = tampered{mechanics[1], edit}
	}
	v := &engine.Version{ID: "small", RTP: new(big.Rat), Machine: m}
	return &engine.Title{Model: t.Model, LineBets: t.LineBets, Mechanics: mechanics, Versions: []*engine.Version{v}, Default: v}
}

// 連消的款式整局全窮舉（每一組開到停），再和連消載入時的剪枝窮舉逐項核對：組合數、掉落次數的分布、掉落後的贏分，
// 任何一項不同，報告就產不出來（驗收 G7）。對照是沒改過的同一款：產得出來，而且真的有掉落 2 次以上的組合。
func TestCascadeCrossCheckBites(t *testing.T) {
	t.Parallel()
	r, err := mathreport.Analyze(func() (*engine.Title, error) { return smallGlacier(t, nil), nil }, parallel)
	if err != nil {
		t.Fatalf("沒改過的：%v", err)
	}
	v := r.Versions[0]
	if v.Cascade == nil || len(v.Stats.Subs) < 3 || v.Stats.Later == 0 || !slices.Equal(v.Cascade.Drops, v.Stats.Subs) {
		t.Fatalf("對照組要有掉落 2 次以上的組合：剪枝 %+v、全窮舉 %v、掉落後 %d", v.Cascade, v.Stats.Subs, v.Stats.Later)
	}
	for _, tc := range []struct {
		name string
		edit func(*cascade.Census)
	}{
		{"掉落次數的分布", func(c *cascade.Census) { c.Drops[1]--; c.Drops[2]++ }},
		{"掉落後的贏分", func(c *cascade.Census) { c.Extra.Add(c.Extra, big.NewInt(1)) }},
		{"組合數", func(c *cascade.Census) { c.Combos++ }},
	} {
		_, err := mathreport.Analyze(func() (*engine.Title, error) { return smallGlacier(t, tc.edit), nil }, parallel)
		if !errors.Is(err, mathreport.ErrCrossCheck) {
			t.Errorf("%s不同：錯誤是 %v，應為 ErrCrossCheck", tc.name, err)
		}
	}
}
