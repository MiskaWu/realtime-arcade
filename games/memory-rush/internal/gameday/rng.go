package gameday

import "github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"

// rng 是 bot 行為用的決定性亂數（splitmix64，和 botai 同一個做法）：repo 不准用 math/rand（depguard），
// 這裡也不需要密碼學亂數；同一個種子抽出同一串，演練可以重跑。
type rng struct{ s uint64 }

func newRNG(seed, stream uint64) *rng { return &rng{s: seed ^ stream*0x9e3779b97f4a7c15} }

func (r *rng) next() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z := r.s
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

// IntN 是 [0, n) 的均勻抽樣；n 要大於 0。
func (r *rng) IntN(n int) int { return int(prf.Uniform(r.next(), uint64(n))) }

// Int64N 是 [0, n) 的均勻抽樣；n 要大於 0。
func (r *rng) Int64N(n int64) int64 { return int64(prf.Uniform(r.next(), uint64(n))) }
