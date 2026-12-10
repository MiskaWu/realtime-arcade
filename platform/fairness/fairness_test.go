package fairness_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// 測試向量是兩款遊戲現有向量的副本（testdata/README.md 寫來源與重產方式）。
// 搬到平台後輸出要和搬之前逐位元相同：兩款的黃金重播與玩家端驗算都靠這一點，所以一筆都不能差。

func load(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.Base(name)))
	if err != nil {
		t.Fatalf("讀取向量 %s：%v", name, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("解析向量 %s：%v", name, err)
	}
}

func seedOf(t *testing.T, s string) fairness.Seed {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		t.Fatalf("種子格式錯誤：%q", s)
	}
	return fairness.Seed(b)
}

func u64(t *testing.T, s string) uint64 {
	t.Helper()
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		t.Fatalf("數字格式錯誤：%q", s)
	}
	return v
}

// 搶記憶體的 PRF 向量：PRF、Uniform、PPM 逐筆相等。
func TestVectorsPRF(t *testing.T) {
	t.Parallel()
	var vs []struct {
		Seed, Counter, Out, N, Uniform string
		Stream                         byte
		PPM                            uint64
	}
	load(t, "prf_vectors.json", &vs)
	if len(vs) != 40 {
		t.Fatalf("向量 %d 筆，應為 40（副本被截短？）", len(vs))
	}
	for i, v := range vs {
		seed := seedOf(t, v.Seed)
		u := fairness.PRF(&seed, v.Stream, u64(t, v.Counter))
		if u != u64(t, v.Out) {
			t.Errorf("向量 %d：PRF %d，應為 %s", i, u, v.Out)
		}
		if got := fairness.Uniform(u, u64(t, v.N)); got != u64(t, v.Uniform) {
			t.Errorf("向量 %d：Uniform %d，應為 %s", i, got, v.Uniform)
		}
		if got := fairness.PPM(u); got != v.PPM {
			t.Errorf("向量 %d：PPM %d，應為 %d", i, got, v.PPM)
		}
	}
}

// 百家樂的發牌向量（承諾＋ stream 1 的前 6 個 PRF）與搶記憶體的行情向量（承諾）逐筆相等。
func TestVectorsCommit(t *testing.T) {
	t.Parallel()
	var vs []struct {
		Source, Seed, Commit string
		PRF                  []string
	}
	load(t, "commit_vectors.json", &vs)
	if len(vs) != 68 {
		t.Fatalf("向量 %d 筆，應為 68（百家樂 64 ＋搶記憶體 4）", len(vs))
	}
	draws := 0
	for i, v := range vs {
		seed := seedOf(t, v.Seed)
		if c := fairness.Commit(&seed); hex.EncodeToString(c[:]) != v.Commit {
			t.Errorf("向量 %d（%s）：承諾 %x，應為 %s", i, v.Source, c, v.Commit)
		}
		for k, want := range v.PRF {
			if got := fairness.PRF(&seed, 1, uint64(k)); strconv.FormatUint(got, 10) != want {
				t.Errorf("向量 %d（%s）：PRF(1, %d) = %d，應為 %s", i, v.Source, k, got, want)
			}
			draws++
		}
	}
	if draws != 64*6 {
		t.Fatalf("比對了 %d 個 PRF，應為 384", draws)
	}
}

// 從定義另寫一份：PRF = 大端 uint64( SHA-256( seed ‖ stream ‖ counter[8, 大端] )[0..8] )；
// Uniform = ⌊u × n / 2^64⌋（用大整數算）；Commit = SHA-256(seed)。固定種子清單加一個隨機種子，失敗時印出種子。
func TestMatchesDefinition(t *testing.T) {
	t.Parallel()
	seeds := []uint64{1, 2, 3, 0xdeadbeef, randomSeed(t)}
	two64 := new(big.Int).Lsh(big.NewInt(1), 64)
	for _, s := range seeds {
		r := &inputs{key: s}
		for range 2000 {
			var seed fairness.Seed
			for j := range seed {
				seed[j] = byte(r.next())
			}
			stream, counter := byte(r.next()), r.next()
			msg := append(append(seed[:0:0], seed[:]...), stream)
			msg = binary.BigEndian.AppendUint64(msg, counter)
			sum := sha256.Sum256(msg)
			want := binary.BigEndian.Uint64(sum[:8])
			if got := fairness.PRF(&seed, stream, counter); got != want {
				t.Fatalf("種子 %d：PRF(%x, %d, %d) = %d，應為 %d", s, seed, stream, counter, got, want)
			}
			if fairness.Commit(&seed) != sha256.Sum256(seed[:]) {
				t.Fatalf("種子 %d：承諾不是 SHA-256(seed)", s)
			}
			n := r.next() >> (r.next() % 64)
			wantU := new(big.Int).Mul(new(big.Int).SetUint64(want), new(big.Int).SetUint64(n))
			wantU.Div(wantU, two64)
			if got := fairness.Uniform(want, n); got != wantU.Uint64() {
				t.Fatalf("種子 %d：Uniform(%d, %d) = %d，應為 %s", s, want, n, got, wantU)
			}
			if n > 0 && fairness.Uniform(want, n) >= n {
				t.Fatalf("種子 %d：Uniform(%d, %d) 超出 [0, n)", s, want, n)
			}
			if fairness.PPM(want) != fairness.Uniform(want, 1_000_000) {
				t.Fatalf("種子 %d：PPM(%d) 不等於 Uniform(u, 1_000_000)", s, want)
			}
		}
	}
}

// 邊界：n = 0 恆為 0；u 取最大值時落在 n − 1；u = 0 恆為 0。
func TestUniformEdges(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{0, 1, 2, 6, 1_000_000, math.MaxUint64} {
		if got := fairness.Uniform(0, n); got != 0 {
			t.Errorf("Uniform(0, %d) = %d，應為 0", n, got)
		}
		want := uint64(0)
		if n > 0 {
			want = n - 1
		}
		if got := fairness.Uniform(math.MaxUint64, n); got != want {
			t.Errorf("Uniform(max, %d) = %d，應為 %d", n, got, want)
		}
	}
	if got := fairness.Uniform(123, 0); got != 0 {
		t.Errorf("Uniform(123, 0) = %d，應為 0", got)
	}
}

// inputs 產生測試輸入：SHA-256(key ‖ n) 的前 8 位元組，固定的 key 可重現。不用 math/rand（全域規則禁止）。
type inputs struct{ key, n uint64 }

func (r *inputs) next() uint64 {
	var b [16]byte
	binary.BigEndian.PutUint64(b[:8], r.key)
	binary.BigEndian.PutUint64(b[8:], r.n)
	r.n++
	sum := sha256.Sum256(b[:])
	return binary.BigEndian.Uint64(sum[:8])
}

// randomSeed 每次跑換一個種子，失敗訊息會印出它，可以拿來重現。
func randomSeed(t *testing.T) uint64 {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return binary.BigEndian.Uint64(b[:])
}
