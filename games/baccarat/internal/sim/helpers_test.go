package sim

import (
	"crypto/rand"
	"encoding/binary"

	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// rng 是測試用的 splitmix64（sim 不得 import math/rand）。
type rng uint64

func (r *rng) next() uint64 {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *rng) n(k uint64) uint64 { return fairness.Uniform(r.next(), k) }

// seed 產生下一局的種子。
func (r *rng) seed() fairness.Seed {
	var s fairness.Seed
	for i := 0; i < len(s); i += 8 {
		binary.BigEndian.PutUint64(s[i:], r.next())
	}
	return s
}

// fixedSeeds 是固定的種子清單：CI 的結果可以重現。
func fixedSeeds(n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = uint64(i)*0x51ed27 + 1
	}
	return out
}

// randomSeed 每次都不同；用它的測試失敗時要印出來。
func randomSeed() uint64 {
	var b [8]byte
	_, _ = rand.Read(b[:]) // Go 1.24 起不會回錯誤
	return binary.BigEndian.Uint64(b[:])
}
