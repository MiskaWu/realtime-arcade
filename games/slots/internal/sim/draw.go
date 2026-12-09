package sim

import (
	"errors"
	"fmt"
)

// MaxDraws 是一局最多抽幾次（game-rules §4：counter = nonce × 2^16 + draw，draw < 2^16）。
const MaxDraws = 1 << 16

const maxRange = 1 << 32 // 一次抽樣的 n 上限

// 抽樣的錯誤。
var (
	ErrDrawBudget = errors.New("一局的抽樣次數用完")
	ErrDrawRange  = errors.New("抽樣範圍要在 1 到 2^32")
	ErrNoSource   = errors.New("沒有亂數來源")
)

// Source 給出一局的第 draw 個 64 位元亂數（0 起）。真正的來源是 internal/fair 的 PRF；測試可以注入任意序列。
type Source interface {
	Uint64(draw uint16) uint64
}

// Drawer 依序消耗 Source，以拒絕取樣抽出精確均勻的整數（game-rules §4）。
type Drawer struct {
	src  Source
	used int
}

// NewDrawer 從 draw = 0 開始抽。
func NewDrawer(src Source) Drawer { return Drawer{src: src} }

// Used 是已經用掉幾次抽樣，含被丟棄的。
func (d *Drawer) Used() int { return d.used }

// Draw 抽一個 0 … n−1 的整數。接受區間 [0, 2^64 − rem) 的長度是 n 的倍數，所以每個結果的機率恰為 1/n。
func (d *Drawer) Draw(n uint64) (uint64, error) {
	if d.src == nil {
		return 0, ErrNoSource
	}
	if n < 1 || n > maxRange {
		return 0, fmt.Errorf("n = %d: %w", n, ErrDrawRange)
	}
	rem := wrapRemainder(n)
	for d.used < MaxDraws {
		u := d.src.Uint64(uint16(d.used))
		d.used++
		if rem == 0 || u < -rem { // −rem 在 uint64 就是 2^64 − rem
			return u % n, nil
		}
	}
	return 0, ErrDrawBudget
}

// wrapRemainder 是 2^64 mod n：−n 在 uint64 是 2^64 − n，對 n 同餘。
func wrapRemainder(n uint64) uint64 { return -n % n }
