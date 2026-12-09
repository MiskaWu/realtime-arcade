package sim

import (
	"errors"
	"math"
	"math/bits"
	"testing"
)

// fixedSource 依序給出固定的亂數；draw 超出清單時重複最後一個。
type fixedSource []uint64

func (f fixedSource) Uint64(draw uint16) uint64 { return f[min(int(draw), len(f)-1)] }

// game-rules §4：u ≥ 2^64 − (2^64 mod n) 時丟棄重抽。真實種子下幾乎不會發生，用注入的亂數強制走到。
func TestDrawRejectsBiasedValues(t *testing.T) {
	t.Parallel()
	const top = math.MaxUint64 // 2^64 − 1
	for _, tc := range []struct {
		name string
		src  fixedSource
		n    uint64
		want uint64
		used int
	}{
		// 2^64 mod 30 = 16：2^64 − 16 起的 16 個值要丟。
		{"n=30 第一個就接受", fixedSource{59}, 30, 29, 1},
		{"n=30 接受區間的最後一個值", fixedSource{top - 16}, 30, 29, 1},
		{"n=30 丟棄區間的第一個值", fixedSource{top - 15, 31}, 30, 1, 2},
		{"n=30 連續丟棄", fixedSource{top, top - 7, top - 15, top - 16}, 30, 29, 4},
		// n 是 2 的冪時 rem = 0，任何值都接受。
		{"n=32 最大值也接受", fixedSource{top}, 32, 31, 1},
		{"n=1", fixedSource{top}, 1, 0, 1},
		{"n=2^32", fixedSource{top}, 1 << 32, 1<<32 - 1, 1},
	} {
		d := NewDrawer(tc.src)
		got, err := d.Draw(tc.n)
		if err != nil || got != tc.want || d.Used() != tc.used {
			t.Errorf("%s：Draw(%d) = %d, %v（用掉 %d 次），應為 %d（用掉 %d 次）", tc.name, tc.n, got, err, d.Used(), tc.want, tc.used)
		}
	}
}

// 接受區間的長度 2^64 − rem 是 n 的倍數，所以每個結果的機率恰為 1/n；rem 以 128 位元除法另算一次。
func TestRemainderMatchesWideDivision(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{1, 2, 3, 7, 29, 30, 31, 32, 1000, 1<<31 - 1, 1<<32 - 5, 1 << 32} {
		want := uint64(0)
		if n > 1 {
			_, want = bits.Div64(1, 0, n)
		}
		if got := wrapRemainder(n); got != want {
			t.Errorf("2^64 mod %d = %d，應為 %d", n, got, want)
		}
	}
}

func TestDrawOutOfRange(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{0, 1<<32 + 1, math.MaxUint64} {
		d := NewDrawer(fixedSource{0})
		if _, err := d.Draw(n); !errors.Is(err, ErrDrawRange) {
			t.Errorf("Draw(%d) 的錯誤是 %v，應為 ErrDrawRange", n, err)
		}
		if d.Used() != 0 {
			t.Errorf("Draw(%d) 被拒卻用掉了 %d 次抽樣", n, d.Used())
		}
	}
	d := NewDrawer(nil)
	if _, err := d.Draw(30); !errors.Is(err, ErrNoSource) {
		t.Errorf("沒有亂數來源時的錯誤是 %v，應為 ErrNoSource", err)
	}
}

// game-rules §4「抽樣次數用完」：一局最多 2^16 次，一直被拒絕時回報錯誤，不會繞回 0 重用亂數。
func TestDrawBudget(t *testing.T) {
	t.Parallel()
	d := NewDrawer(fixedSource{math.MaxUint64})
	if _, err := d.Draw(30); !errors.Is(err, ErrDrawBudget) {
		t.Fatalf("錯誤是 %v，應為 ErrDrawBudget", err)
	}
	if d.Used() != MaxDraws {
		t.Errorf("用掉 %d 次，應為 %d", d.Used(), MaxDraws)
	}
	if _, err := d.Draw(1); !errors.Is(err, ErrDrawBudget) {
		t.Errorf("用完之後再抽的錯誤是 %v，應為 ErrDrawBudget", err)
	}

	// 剛好用完：第 2^16 次（索引 65535）仍然合法。
	ok := NewDrawer(fixedSource{7})
	for range MaxDraws {
		if _, err := ok.Draw(30); err != nil {
			t.Fatalf("第 %d 次抽樣：%v", ok.Used(), err)
		}
	}
	if _, err := ok.Draw(30); !errors.Is(err, ErrDrawBudget) {
		t.Errorf("第 %d 次之後的錯誤是 %v，應為 ErrDrawBudget", MaxDraws, err)
	}
}
