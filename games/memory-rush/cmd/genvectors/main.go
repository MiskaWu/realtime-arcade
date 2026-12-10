// Command genvectors 產生 Go 與前端共用的測試向量（games/memory-rush/shared/testdata/*_vectors.json，docs/verification.md L1）。
// 向量由目前的 sim 實作算出；Go 端的 TestVectors 鎖定它們不變，前端的 Vitest 用同一份檔案驗證 TS 實作逐位元相同。
// 規則改變（rules_version 加一）時才重產：go run ./games/memory-rush/cmd/genvectors -out games/memory-rush/shared/testdata
package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/market"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/spawn"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// splitmix 是產生測試輸入用的小亂數（全專案禁止 math/rand）。
type splitmix uint64

func (r *splitmix) next() uint64 {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func (r *splitmix) n(k uint64) uint64 { return fairness.Uniform(r.next(), k) }

func seedFor(i uint64) fairness.Seed {
	var s fairness.Seed
	r := splitmix(i * 0x9e37)
	for j := range 4 {
		binary.LittleEndian.PutUint64(s[j*8:], r.next())
	}
	return s
}

type prfVector struct {
	Seed    string `json:"seed"`
	Stream  byte   `json:"stream"`
	Counter string `json:"counter"`
	Out     string `json:"out"`
	N       string `json:"n"`
	Uniform string `json:"uniform"`
	PPM     uint64 `json:"ppm"`
}

type pointVector struct {
	PathID uint16 `json:"path_id,omitempty"`
	Kind   uint8  `json:"kind,omitempty"`
	Seat   uint8  `json:"seat,omitempty"`
	Angle  uint32 `json:"angle,omitempty"`
	N      int64  `json:"n"`
	X      int64  `json:"x"`
	Y      int64  `json:"y"`
}

type marketVector struct {
	Seed   string `json:"seed"`
	Commit string `json:"commit"`
	Events []struct {
		Start     uint32 `json:"start"`
		Kind      uint8  `json:"kind"`
		News      uint8  `json:"news"`
		Magnitude int64  `json:"magnitude"`
	} `json:"events"`
	// Prices[i] 是 tick = 100·i 的行情（i = 0..18），最後一筆是 tick 1800；失敗時好讀。
	Prices [][rules.NumKinds]uint32 `json:"prices"`
	// PricesSHA256 是整條曲線（每一 tick）的指紋（market.Curve.Digest），鎖住抽樣之間的事件漸變。
	PricesSHA256 string `json:"prices_sha256"`
	// Spawns 是整局的生成序列（依 netcode §2 的順序）。
	Spawns [][3]uint32 `json:"spawns"` // [tick, kind, path_id]
	// Rolls：[bullet_id, kind, killed(0/1)]；Fakes：[target_id, fake(0/1)]
	Rolls [][3]uint32 `json:"rolls"`
	Fakes [][2]uint32 `json:"fakes"`
}

type seatJSON struct {
	Chips         uint64                 `json:"chips"`
	Wagered       uint64                 `json:"wagered"`
	PaidOut       uint64                 `json:"paid_out"`
	Inventory     [rules.NumKinds]uint32 `json:"inventory"`
	LastClientSeq uint32                 `json:"last_client_seq"`
	NextFireTick  uint32                 `json:"next_fire_tick"`
	IsBot         bool                   `json:"is_bot"`
}

type stateJSON struct {
	Tick         uint32                 `json:"tick"`
	Phase        uint8                  `json:"phase"`
	Seats        [rules.Seats]seatJSON  `json:"seats"`
	Targets      [][4]uint32            `json:"targets"` // [id, kind, path_id, spawn_tick]
	Bullets      [][6]uint32            `json:"bullets"` // [id, seat, bet, angle, fire_tick, client_seq]
	Prices       [rules.NumKinds]uint32 `json:"prices"`
	NextTargetID uint32                 `json:"next_target_id"`
	NextBulletID uint32                 `json:"next_bullet_id"`
}

type hashVector struct {
	State stateJSON `json:"state"`
	Hash  string    `json:"hash"`
}

func main() {
	out := flag.String("out", "games/memory-rush/shared/testdata", "輸出目錄")
	flag.Parse()
	files := map[string]any{
		"prf_vectors.json":    prfVectors(),
		"path_vectors.json":   pathVectors(),
		"bullet_vectors.json": bulletVectors(),
		"market_vectors.json": marketVectors(),
		"hash_vectors.json":   hashVectors(),
	}
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	for name, v := range files {
		if err := write(filepath.Join(*out, name), v); err != nil {
			logger.ErrorContext(ctx, "寫入向量失敗", "file", name, "err", err)
			os.Exit(1)
		}
	}
}

func write(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(path, b, 0o644); err != nil { //nolint:gosec // 共用的測試資料檔
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func prfVectors() []prfVector {
	out := make([]prfVector, 0, 40)
	r := splitmix(1)
	ns := []uint64{1, 2, 3, 5, 24, 100, 1_000_000, 1<<32 + 7, 1<<63 + 5, ^uint64(0)}
	for i := range 40 {
		seed := seedFor(uint64(i))
		stream := byte(1 + i%6)
		counter := r.next() >> (i % 64)
		if i < 6 {
			counter = uint64(i)
		}
		u := fairness.PRF(&seed, stream, counter)
		n := ns[i%len(ns)]
		out = append(out, prfVector{
			Seed: hex.EncodeToString(seed[:]), Stream: stream,
			Counter: strconv.FormatUint(counter, 10), Out: strconv.FormatUint(u, 10),
			N: strconv.FormatUint(n, 10), Uniform: strconv.FormatUint(fairness.Uniform(u, n), 10), PPM: fairness.PPM(u),
		})
	}
	return out
}

func pathVectors() []pointVector {
	var out []pointVector
	for p := range uint16(rules.TotalPaths) {
		kinds := []rules.Kind{rules.KindMemoryCard, rules.KindMemoryModule, rules.KindSSD, rules.KindRefurb}
		if p >= rules.NormalPaths {
			kinds = []rules.Kind{rules.KindGPUBoss}
		}
		for _, k := range kinds {
			d := rules.Kinds[k].PathTicks
			for _, n := range []int64{-3, 0, 1, 7, d / 3, d/2 + 1, d - 1, d, d + 5} {
				pt := geom.TargetPos(p, k, n)
				out = append(out, pointVector{PathID: p, Kind: uint8(k), N: n, X: pt.X, Y: pt.Y})
			}
		}
	}
	return out
}

func bulletVectors() []pointVector {
	var out []pointVector
	r := splitmix(2)
	for seat := range uint8(rules.Seats) {
		lo, hi := rules.AngleRange[seat][0], rules.AngleRange[seat][1]
		angles := make([]uint32, 0, 8)
		angles = append(angles, lo, hi, (lo+hi)/2)
		for range 5 {
			angles = append(angles, lo+uint32(r.n(uint64(hi-lo+1))))
		}
		for _, a := range angles {
			for _, n := range []int64{0, 1, 13, 40, 77, 120, 159, 160} {
				pt := geom.BulletPos(seat, a, n)
				out = append(out, pointVector{Seat: seat, Angle: a, N: n, X: pt.X, Y: pt.Y})
			}
		}
	}
	return out
}

func marketVectors() []marketVector {
	out := make([]marketVector, 0, 4)
	for i := range uint64(4) {
		seed := seedFor(100 + i)
		c := market.Build(&seed)
		commit := fairness.Commit(&seed)
		mv := marketVector{Seed: hex.EncodeToString(seed[:]), Commit: hex.EncodeToString(commit[:])}
		for _, e := range c.Events {
			mv.Events = append(mv.Events, struct {
				Start     uint32 `json:"start"`
				Kind      uint8  `json:"kind"`
				News      uint8  `json:"news"`
				Magnitude int64  `json:"magnitude"`
			}{e.Start, uint8(e.Kind), uint8(e.News), e.Magnitude})
		}
		for t := 0; t <= rules.RoundTicks; t += 100 {
			mv.Prices = append(mv.Prices, c.Prices[t])
		}
		d := c.Digest()
		mv.PricesSHA256 = hex.EncodeToString(d[:])
		var buf [spawn.MaxPerTick]spawn.Spawn
		for t := range uint32(rules.RoundTicks) {
			n := spawn.At(&seed, t, &buf)
			for j := range n {
				mv.Spawns = append(mv.Spawns, [3]uint32{t, uint32(buf[j].Kind), uint32(buf[j].PathID)})
			}
		}
		for id := uint32(1); id <= 60; id++ {
			k := rules.Kind(1 + id%rules.NumKinds)
			killed := uint32(0)
			if killByPRF(&seed, id, k) {
				killed = 1
			}
			mv.Rolls = append(mv.Rolls, [3]uint32{id, uint32(k), killed})
			fake := uint32(0)
			if fakeByPRF(&seed, id) {
				fake = 1
			}
			mv.Fakes = append(mv.Fakes, [2]uint32{id, fake})
		}
		out = append(out, mv)
	}
	return out
}

func killByPRF(seed *fairness.Seed, id uint32, k rules.Kind) bool {
	return fairness.PPM(fairness.PRF(seed, rules.StreamRoll, uint64(id))) < rules.Kinds[k].KillPPM
}

func fakeByPRF(seed *fairness.Seed, id uint32) bool {
	return fairness.PPM(fairness.PRF(seed, rules.StreamFake, uint64(id))) < rules.RefurbFakePPM
}

func snapshot(s *sim.State) hashVector {
	st := stateJSON{
		Tick: s.Tick, Phase: uint8(s.Phase), Prices: s.Prices,
		NextTargetID: s.NextTargetID, NextBulletID: s.NextBulletID,
		Targets: [][4]uint32{}, Bullets: [][6]uint32{},
	}
	for i := range st.Seats {
		seat := s.Ledger.Seats[i]
		p := s.Players[i]
		st.Seats[i] = seatJSON{
			Chips: seat.Chips, Wagered: seat.Wagered, PaidOut: seat.PaidOut, Inventory: seat.Inventory,
			LastClientSeq: p.LastClientSeq, NextFireTick: p.NextFireTick, IsBot: p.IsBot,
		}
	}
	for _, t := range s.Targets {
		st.Targets = append(st.Targets, [4]uint32{t.ID, uint32(t.Kind), uint32(t.PathID), t.SpawnTick})
	}
	for _, b := range s.Bullets {
		st.Bullets = append(st.Bullets, [6]uint32{b.ID, uint32(b.Seat), uint32(b.Bet), uint32(b.Angle), b.FireTick, b.ClientSeq})
	}
	return hashVector{State: st, Hash: fmt.Sprintf("%016x", s.Hash())}
}

func hashVectors() []hashVector {
	var out []hashVector
	checkpoints := map[uint32]bool{0: true, 1: true, 37: true, 400: true, 1200: true, 1555: true, 1800: true}
	for i := range uint64(3) {
		seed := seedFor(200 + i)
		s := sim.New(seed, [rules.Seats]bool{i == 1, true, false, i == 2})
		if _, err := s.Begin(); err != nil {
			panic(err)
		}
		out = append(out, snapshot(s))
		r := splitmix(300 + i)
		var seq [rules.Seats]uint32
		in := make([]sim.FireInput, 0, 8)
		for !s.Done() {
			in = in[:0]
			for seat := range uint8(rules.Seats) {
				if r.n(100) < 30 {
					seq[seat]++
					lo, hi := rules.AngleRange[seat][0], rules.AngleRange[seat][1]
					in = append(in, sim.FireInput{
						Seat: seat, ClientSeq: seq[seat],
						Angle: lo + uint32(r.n(uint64(hi-lo+1))), Bet: []uint32{1, 2, 5}[r.n(3)],
					})
				}
			}
			if _, err := s.Step(in); err != nil {
				panic(err)
			}
			if checkpoints[s.Tick] && s.Tick != 0 {
				out = append(out, snapshot(s))
			}
		}
	}
	return out
}
