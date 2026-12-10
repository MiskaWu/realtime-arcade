package sim

import (
	"encoding/binary"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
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

// seedFor 由編號產生固定種子。
func seedFor(i uint64) fairness.Seed {
	var s fairness.Seed
	r := rng(i * 0x51ed27)
	for j := range 4 {
		binary.LittleEndian.PutUint64(s[j*8:], r.next())
	}
	return s
}

// fixedSeeds 是性質測試的固定種子清單；隨機種子另外由 FuzzStep 涵蓋。
func fixedSeeds(n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = uint64(i) + 1
	}
	return out
}

// player 是隨機輸入產生器的每座位狀態。
type inputGen struct {
	r        rng
	seq      [rules.Seats]uint32
	fireP    uint64 // 每 tick 每座位開火機率（千分比）
	badP     uint64 // 產生不合法輸入的機率（千分比）
	maxBurst uint64
}

func newInputGen(seed, fireP, badP uint64) *inputGen {
	return &inputGen{r: rng(seed), fireP: fireP, badP: badP, maxBurst: 2}
}

// gen 產生 tick t 的輸入（附加到 buf[:0]）。
func (g *inputGen) gen(buf []FireInput) []FireInput {
	buf = buf[:0]
	for seat := range uint8(rules.Seats) {
		if g.r.n(1000) >= g.fireP {
			continue
		}
		burst := 1 + g.r.n(g.maxBurst)
		for range burst {
			g.seq[seat]++
			in := FireInput{Seat: seat, ClientSeq: g.seq[seat], Bet: [3]uint32{1, 2, 5}[g.r.n(3)]}
			r := rules.AngleRange[seat]
			in.Angle = r[0] + uint32(g.r.n(uint64(r[1]-r[0]+1)))
			if g.r.n(1000) < g.badP {
				switch g.r.n(4) {
				case 0:
					in.Bet = 3
				case 1:
					in.Angle = (r[1] + 1 + uint32(g.r.n(100))) % rules.AngleUnits
				case 2:
					in.ClientSeq = g.seq[seat] - 1 - uint32(g.r.n(3))
				default:
					in.Angle = rules.AngleUnits + uint32(g.r.n(1000))
				}
			}
			buf = append(buf, in)
		}
	}
	return buf
}

// newPlaying 建立一局並進入 PLAYING。
func newPlaying(tb testing.TB, seed fairness.Seed) *State {
	tb.Helper()
	s := New(seed, [rules.Seats]bool{false, true, false, true})
	if _, err := s.Begin(); err != nil {
		tb.Fatalf("Begin: %v", err)
	}
	return s
}

// runGame 跑完整局，每 tick 後呼叫 onTick；回傳最終狀態。
func runGame(tb testing.TB, seed fairness.Seed, g *inputGen, onTick func(s *State, res StepResult)) *State {
	tb.Helper()
	s := newPlaying(tb, seed)
	buf := make([]FireInput, 0, 16)
	for !s.Done() {
		var in []FireInput
		if g != nil {
			in = g.gen(buf)
		}
		res, err := s.Step(in)
		if err != nil {
			tb.Fatalf("Step(t=%d): %v", s.Tick, err)
		}
		if onTick != nil {
			onTick(s, res)
		}
	}
	return s
}
