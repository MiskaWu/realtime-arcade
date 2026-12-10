// Package spawn 是生成排程（game-rules §5）：只依 (seed, tick)，與玩家行為無關。
package spawn

import (
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// Wave 是一波的參數。
type Wave struct {
	Tick     uint32 // 波次 tick（t mod 10 == 0）
	Kind     rules.Kind
	PathID   uint16
	Count    uint32
	Interval uint32
}

// WaveAt 回傳 tick tw（必須是 10 的倍數）的波次參數。
func WaveAt(seed *fairness.Seed, tw uint32) Wave {
	w := uint64(tw / rules.WaveInterval)
	u := fairness.Uniform(fairness.PRF(seed, rules.StreamSpawn, w*8+0), 100)
	kind := rules.KindMemoryCard
	var acc uint64
	for k := rules.KindMemoryCard; k <= rules.KindRefurb; k++ {
		acc += rules.Kinds[k].Weight
		if u < acc {
			kind = k
			break
		}
	}
	spec := rules.Kinds[kind]
	path := fairness.Uniform(fairness.PRF(seed, rules.StreamSpawn, w*8+1), rules.NormalPaths)
	span := spec.MaxCount - spec.MinCount + 1
	count := spec.MinCount + fairness.Uniform(fairness.PRF(seed, rules.StreamSpawn, w*8+2), span)
	return Wave{Tick: tw, Kind: kind, PathID: uint16(path), Count: uint32(count), Interval: spec.Interval}
}

// BossPath 回傳第 b 隻 Boss 的路徑（24–27）。
func BossPath(seed *fairness.Seed, b uint64) uint16 {
	return uint16(rules.NormalPaths + fairness.Uniform(fairness.PRF(seed, rules.StreamBoss, b), rules.BossPaths))
}

// Spawn 是一個在某 tick 進場的目標（尚未編號）。
type Spawn struct {
	Kind   rules.Kind
	PathID uint16
}

// At 依規範順序（波次遞增、成員遞增，最後 Boss）把 spawn_tick == t 的目標寫進 out，回傳寫入數。
// out 至少要有 MaxPerTick 個空間；不配置記憶體。
func At(seed *fairness.Seed, t uint32, out *[MaxPerTick]Spawn) int {
	n := 0
	first := int64(t) - rules.MaxMemberOffset
	if first < 0 {
		first = 0
	}
	// 第一個 ≥ first 的 10 的倍數
	tw := uint32((first + rules.WaveInterval - 1) / rules.WaveInterval * rules.WaveInterval)
	for ; tw <= t; tw += rules.WaveInterval {
		wv := WaveAt(seed, tw)
		for j := range wv.Count {
			if tw+j*wv.Interval == t {
				out[n] = Spawn{Kind: wv.Kind, PathID: wv.PathID}
				n++
			}
		}
	}
	for b, bt := range rules.BossTicks {
		if bt == t {
			out[n] = Spawn{Kind: rules.KindGPUBoss, PathID: BossPath(seed, uint64(b))}
			n++
		}
	}
	return n
}

// MaxPerTick 是單一 tick 最多進場數的上界（3 個波次各 1 名成員 + 1 Boss）。
const MaxPerTick = 8
