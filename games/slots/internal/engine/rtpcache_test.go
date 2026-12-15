package engine_test

import (
	"errors"
	"fmt"
	"math/big"
	"sync/atomic"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// tally 是會數自己被算了幾次期望值的追加流程（期望值 0，不改 RTP）。
type tally struct {
	stub
	n *atomic.Int64
}

func (c tally) Compile(*sim.Title, mech.Params) (mech.Compiled, error) { return c, nil }
func (c tally) ExpectedReturn([][]sim.Symbol) (*big.Rat, error) {
	c.n.Add(1)
	return new(big.Rat), nil
}

// tally2 是另一個實作，id 相同：換掉機制的實作不能拿到別的實作算的值。
type tally2 struct{ tally }

func (c tally2) Compile(*sim.Title, mech.Params) (mech.Compiled, error) { return c, nil }

// runs 讓每次執行用沒用過的款式 id：-count=N 在同一個行程裡跑 N 次，快取還在。
var runs atomic.Int64

// tallyFS 是第一款資料的副本（3 個版本），款式 id 每次不同，多一個 tally 機制；回傳載入它的函式。
func tallyFS(t *testing.T) func(*engine.Registry) error {
	t.Helper()
	id := fmt.Sprintf("tally-%d", runs.Add(1))
	f := neonFS(t, id)
	replace(t, f, id+"/title.yaml", "id: neon-orchard", "id: "+id)
	replace(t, f, id+"/title.yaml", "paytable: paytable.yaml", "  - id: tally\npaytable: paytable.yaml")
	return func(reg *engine.Registry) error {
		_, err := engine.Load(f, id, reg)
		return err
	}
}

// V12 的期望值依版本雜湊與機制實作快取（engine.md §8）：同一份資料在同一個行程載入多次，每個版本只算一次；
// 資料不同（雜湊不同）或實作不同就重算。
func TestExpectedReturnOncePerVersion(t *testing.T) {
	t.Parallel()
	const versions = 3
	var n atomic.Int64
	reg := registry(t, tally{stub: stub{id: "tally", kind: mech.Feature}, n: &n})
	load := tallyFS(t)
	for range 3 {
		if err := load(reg); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.Load(); got != versions {
		t.Fatalf("同一份資料（%d 個版本）載入 3 次，期望值算了 %d 次，應為 %d 次", versions, got, versions)
	}
	// 新的註冊表、同一個實作：還是同一份資料，不重算（伺服器、bot 與工具各自建註冊表）。
	again := registry(t, tally{stub: stub{id: "tally", kind: mech.Feature}, n: &n})
	if err := load(again); err != nil || n.Load() != versions {
		t.Fatalf("新的註冊表載入同一份資料：錯誤 %v，期望值共算了 %d 次，應為 %d 次", err, n.Load(), versions)
	}
	// 另一份資料（款式 id 不同，雜湊不同）要重算。
	if err := tallyFS(t)(reg); err != nil || n.Load() != 2*versions {
		t.Fatalf("另一份資料：錯誤 %v，期望值共算了 %d 次，應為 %d 次", err, n.Load(), 2*versions)
	}
	// 同一份資料、同一個 id 換成另一個實作，要重算。
	var m atomic.Int64
	swapped := registry(t, tally2{tally{stub: stub{id: "tally", kind: mech.Feature}, n: &m}})
	if err := load(swapped); err != nil || m.Load() != versions {
		t.Fatalf("換了實作：錯誤 %v，新實作算了 %d 次，應為 %d 次", err, m.Load(), versions)
	}
}

// 快取不會讓宣告錯的版本通過：宣告值在雜湊裡，改了就是另一個鍵，照樣算、照樣比。
func TestCachedRTPStillChecksDeclared(t *testing.T) {
	t.Parallel()
	id := fmt.Sprintf("tally-%d", runs.Add(1))
	f := neonFS(t, id)
	replace(t, f, id+"/title.yaml", "id: neon-orchard", "id: "+id)
	reg := registry(t)
	if _, err := engine.Load(f, id, reg); err != nil {
		t.Fatal(err)
	}
	replace(t, f, id+"/title.yaml", `rtp: "24/25"`, `rtp: "12/25"`)
	if _, err := engine.Load(f, id, reg); !errors.Is(err, engine.ErrRTPMismatch) {
		t.Errorf("宣告值改錯的錯誤是 %v，應為 ErrRTPMismatch", err)
	}
}
