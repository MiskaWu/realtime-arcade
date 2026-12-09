package gameday

// rng 是 bot 行為用的決定性亂數（splitmix64，和另兩款的演練 bot 同一個做法）：repo 不准用 math/rand（depguard），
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

// IntN 是 [0, n) 的均勻抽樣；n 要大於 0。拒絕取樣，和 game-rules §4 的抽法相同：
// 丟掉 [2^64 − rem, 2^64) 的值（rem = 2^64 mod n），留下的長度是 n 的倍數。
func (r *rng) IntN(n int) int {
	m := uint64(n)
	rem := (^uint64(0)%m + 1) % m
	for {
		u := r.next()
		if rem == 0 || u <= ^uint64(0)-rem {
			return int(u % m)
		}
	}
}

// between 是 [lo, hi] 的均勻抽樣（含兩端）；hi < lo 時回 lo。
func (r *rng) between(lo, hi int) int {
	if hi <= lo {
		return lo
	}
	return lo + r.IntN(hi-lo+1)
}
