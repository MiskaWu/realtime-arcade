package gmapi_test

import (
	"crypto/sha256"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// testMachine 是最小的一款：1 輪 1 列、一種符號、不付錢。GM 調整的測試只開戶與調整，不轉。
func testMachine(t *testing.T) *sim.Machine {
	t.Helper()
	title := &sim.Title{
		ID: "test", Name: "測試", Reels: 1, Rows: 1,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}},
		Pays:    [][]int64{{0, 0}},
	}
	m, err := sim.NewMachine(sim.Config{Title: title, Version: "v1", Strips: [][]sim.Symbol{{0}}, Units: 1})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fair 是不會被用到亂數的承諾與種子（只開戶、不轉）。
type fair struct{}

func (fair) NewSeed() [32]byte { return sha256.Sum256([]byte("seed")) }

func (fair) Commit(seed, hash [32]byte, _ uint32) [32]byte {
	return sha256.Sum256(append(seed[:], hash[:]...))
}

func (fair) Source([32]byte, string, uint64) (sim.Source, error) { return nil, nil }
