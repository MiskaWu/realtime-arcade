package sim

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/geom"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/ledger"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/market"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/spawn"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// 共用向量（games/memory-rush/shared/testdata，由 games/memory-rush/cmd/genvectors 產生）：Go 與前端各跑一次，鎖定兩邊逐位元相同。

func loadVectors(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../shared/testdata", filepath.Base(name)))
	if err != nil {
		t.Fatalf("讀取向量 %s：%v", name, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("解析向量 %s：%v", name, err)
	}
}

func parseSeed(t *testing.T, s string) fairness.Seed {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		t.Fatalf("種子格式錯誤：%q", s)
	}
	var seed fairness.Seed
	copy(seed[:], b)
	return seed
}

func u64(t *testing.T, s string) uint64 {
	t.Helper()
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		t.Fatalf("數字格式錯誤：%q", s)
	}
	return v
}

func TestVectorsPRF(t *testing.T) {
	t.Parallel()
	var vs []struct {
		Seed, Counter, Out, N, Uniform string
		Stream                         byte
		PPM                            uint64
	}
	loadVectors(t, "prf_vectors.json", &vs)
	if len(vs) == 0 {
		t.Fatal("沒有向量")
	}
	for i, v := range vs {
		seed := parseSeed(t, v.Seed)
		u := fairness.PRF(&seed, v.Stream, u64(t, v.Counter))
		if u != u64(t, v.Out) || fairness.Uniform(u, u64(t, v.N)) != u64(t, v.Uniform) || fairness.PPM(u) != v.PPM {
			t.Fatalf("向量 %d 不符", i)
		}
	}
}

type pointVec struct {
	PathID uint16 `json:"path_id"`
	Kind   uint8  `json:"kind"`
	Seat   uint8  `json:"seat"`
	Angle  uint32 `json:"angle"`
	N      int64  `json:"n"`
	X, Y   int64
}

func TestVectorsPath(t *testing.T) {
	t.Parallel()
	var vs []pointVec
	loadVectors(t, "path_vectors.json", &vs)
	if len(vs) < 100 {
		t.Fatalf("向量太少：%d", len(vs))
	}
	for i, v := range vs {
		if p := geom.TargetPos(v.PathID, rules.Kind(v.Kind), v.N); p.X != v.X || p.Y != v.Y {
			t.Fatalf("向量 %d：path %d kind %d n %d = %v, want (%d,%d)", i, v.PathID, v.Kind, v.N, p, v.X, v.Y)
		}
	}
}

func TestVectorsBullet(t *testing.T) {
	t.Parallel()
	var vs []pointVec
	loadVectors(t, "bullet_vectors.json", &vs)
	if len(vs) < 100 {
		t.Fatalf("向量太少：%d", len(vs))
	}
	for i, v := range vs {
		if p := geom.BulletPos(v.Seat, v.Angle, v.N); p.X != v.X || p.Y != v.Y {
			t.Fatalf("向量 %d：seat %d angle %d n %d = %v, want (%d,%d)", i, v.Seat, v.Angle, v.N, p, v.X, v.Y)
		}
	}
}

func TestVectorsMarketSpawnRoll(t *testing.T) {
	t.Parallel()
	var vs []struct {
		Seed, Commit string
		Events       []struct {
			Start     uint32
			Kind      uint8
			News      uint8
			Magnitude int64
		}
		Prices       [][rules.NumKinds]uint32
		PricesSHA256 string `json:"prices_sha256"` // 整條曲線（t = 0..RoundTicks）的指紋
		Spawns       [][3]uint32
		Rolls        [][3]uint32
		Fakes        [][2]uint32
	}
	loadVectors(t, "market_vectors.json", &vs)
	for i, v := range vs {
		seed := parseSeed(t, v.Seed)
		commit := fairness.Commit(&seed)
		if hex.EncodeToString(commit[:]) != v.Commit {
			t.Fatalf("向量 %d：承諾不符", i)
		}
		c := market.Build(&seed)
		if len(c.Events) != len(v.Events) {
			t.Fatalf("向量 %d：事件數 %d, want %d", i, len(c.Events), len(v.Events))
		}
		for j, e := range c.Events {
			w := v.Events[j]
			if e.Start != w.Start || uint8(e.Kind) != w.Kind || uint8(e.News) != w.News || e.Magnitude != w.Magnitude {
				t.Fatalf("向量 %d 事件 %d 不符", i, j)
			}
		}
		for j, p := range v.Prices {
			if c.Prices[j*100] != p {
				t.Fatalf("向量 %d：tick %d 行情 %v, want %v", i, j*100, c.Prices[j*100], p)
			}
		}
		// 抽樣只落在每 100 tick；事件的 40 tick 漸變多半夾在中間，要靠整條曲線的指紋鎖住。
		if d := c.Digest(); hex.EncodeToString(d[:]) != v.PricesSHA256 {
			t.Fatalf("向量 %d：整條行情曲線的指紋 %x, want %s", i, d, v.PricesSHA256)
		}
		var got [][3]uint32
		var buf [spawn.MaxPerTick]spawn.Spawn
		for tk := range uint32(rules.RoundTicks) {
			n := spawn.At(&seed, tk, &buf)
			for j := range n {
				got = append(got, [3]uint32{tk, uint32(buf[j].Kind), uint32(buf[j].PathID)})
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(v.Spawns) {
			t.Fatalf("向量 %d：生成序列不符", i)
		}
		for _, r := range v.Rolls {
			k := rules.Kind(r[1])
			if killed := fairness.PPM(fairness.PRF(&seed, rules.StreamRoll, uint64(r[0]))) < rules.Kinds[k].KillPPM; killed != (r[2] == 1) {
				t.Fatalf("向量 %d：子彈 %d 擲骰不符", i, r[0])
			}
		}
		for _, f := range v.Fakes {
			if fake := fairness.PPM(fairness.PRF(&seed, rules.StreamFake, uint64(f[0]))) < rules.RefurbFakePPM; fake != (f[1] == 1) {
				t.Fatalf("向量 %d：目標 %d 真假不符", i, f[0])
			}
		}
	}
}

func TestVectorsHash(t *testing.T) {
	t.Parallel()
	var vs []struct {
		State struct {
			Tick  uint32
			Phase uint8
			Seats [rules.Seats]struct {
				Chips         uint64
				Wagered       uint64
				PaidOut       uint64 `json:"paid_out"`
				Inventory     [rules.NumKinds]uint32
				LastClientSeq uint32 `json:"last_client_seq"`
				NextFireTick  uint32 `json:"next_fire_tick"`
				IsBot         bool   `json:"is_bot"`
			}
			Targets      [][4]uint32
			Bullets      [][6]uint32
			Prices       [rules.NumKinds]uint32
			NextTargetID uint32 `json:"next_target_id"`
			NextBulletID uint32 `json:"next_bullet_id"`
		}
		Hash string
	}
	loadVectors(t, "hash_vectors.json", &vs)
	if len(vs) < 10 {
		t.Fatalf("向量太少：%d", len(vs))
	}
	for i, v := range vs {
		st := v.State
		s := &State{Tick: st.Tick, Phase: rules.Phase(st.Phase), Prices: st.Prices, NextTargetID: st.NextTargetID, NextBulletID: st.NextBulletID}
		for j, p := range st.Seats {
			s.Ledger.Seats[j] = ledger.Seat{Chips: p.Chips, Wagered: p.Wagered, PaidOut: p.PaidOut, Inventory: p.Inventory}
			s.Players[j] = Player{LastClientSeq: p.LastClientSeq, NextFireTick: p.NextFireTick, IsBot: p.IsBot}
		}
		for _, tg := range st.Targets {
			s.Targets = append(s.Targets, Target{ID: tg[0], Kind: rules.Kind(tg[1]), PathID: uint16(tg[2]), SpawnTick: tg[3]})
		}
		for _, b := range st.Bullets {
			s.Bullets = append(s.Bullets, Bullet{ID: b[0], Seat: uint8(b[1]), Bet: uint8(b[2]), Angle: uint16(b[3]), FireTick: b[4], ClientSeq: b[5]})
		}
		if got := fmt.Sprintf("%016x", s.Hash()); got != v.Hash {
			t.Fatalf("向量 %d（tick %d）：雜湊 %s, want %s", i, st.Tick, got, v.Hash)
		}
	}
}
