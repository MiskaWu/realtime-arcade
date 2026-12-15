package mechset_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
)

// 清單裡的機制都能一起註冊（id 不重複），而且固定線、路數、鎖定重轉、連消與收集條都在：款式資料寫 `id: hold-respin`、`id: cascade`、`id: meter` 時載入得到。
func TestAllRegisters(t *testing.T) {
	if _, err := engine.NewRegistry(mechset.All()...); err != nil {
		t.Fatalf("註冊全部機制: %v", err)
	}
	got := map[string]bool{}
	for _, m := range mechset.All() {
		got[m.ID()] = true
	}
	for _, id := range []string{"lines", "ways", "hold-respin", "cascade", "meter"} {
		if !got[id] {
			t.Errorf("清單裡沒有 %s", id)
		}
	}
}
