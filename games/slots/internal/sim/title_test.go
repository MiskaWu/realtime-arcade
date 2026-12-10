package sim

import (
	"math"
	"testing"
)

// engine.md V2 的盤面上限：最多 6 輪、每輪最多 5 列。
const (
	gridMaxReels = 6
	gridMaxRows  = 5
)

// MaxUnits 等於 lines 的線數上限：每條線在每一輪選一列、線兩兩不同，所以最多 rows^reels 條（engine.md §5.4 V8）。
func TestMaxUnitsIsTheLineCountCap(t *testing.T) {
	t.Parallel()
	lines := 1
	for range gridMaxReels {
		lines *= gridMaxRows
	}
	if MaxUnits != lines {
		t.Errorf("MaxUnits 是 %d；最大盤面 %d 輪 %d 列的線數上限是 %d，兩者要相等（5^6 = 15,625）", MaxUnits, gridMaxReels, gridMaxRows, lines)
	}
}

// 溢位論證（title.go 的數值上限）：單一組合最多 MaxPay 線注、單位數最多 MaxUnits、線注最多 MaxLineBet，
// 三者相乘仍在 int64 內；總押注 = 單位數 × 線注也一樣。用除法比較，比較本身不會溢位。
func TestLimitsFitInInt64(t *testing.T) {
	t.Parallel()
	if MaxUnits*MaxLineBet > math.MaxInt64/MaxPay {
		t.Errorf("MaxPay × MaxUnits × MaxLineBet = %d × %d × %d 超過 int64", MaxPay, MaxUnits, MaxLineBet)
	}
	if MaxUnits > math.MaxInt64/MaxLineBet {
		t.Errorf("總押注上限 %d × %d 超過 int64", MaxUnits, MaxLineBet)
	}
}
