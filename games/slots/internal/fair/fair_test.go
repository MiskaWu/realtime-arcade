package fair_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

func catalog(tb testing.TB) *engine.Catalog {
	tb.Helper()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		tb.Fatal(err)
	}
	c, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		tb.Fatal(err)
	}
	return c
}

func neon(tb testing.TB, version string) *sim.Machine {
	tb.Helper()
	t, ok := catalog(tb).Title("neon-orchard")
	if !ok {
		tb.Fatal("找不到 neon-orchard")
	}
	v, ok := t.Version(version)
	if !ok {
		tb.Fatalf("找不到版本 %s", version)
	}
	return v.Machine
}

// vectorSeed 是 neon-orchard §11 的 server_seed：00 01 … 1f。
func vectorSeed() fair.Seed {
	var s fair.Seed
	for i := range s {
		s[i] = byte(i)
	}
	return s
}

const vectorClient = "player-seed-01"

// neon-orchard §11 的全部測試向量：三個承諾、金鑰 K、八組（亂數、停點、盤面、中獎、贏分）。
func TestNeonOrchardVectors(t *testing.T) {
	t.Parallel()
	seed := vectorSeed()
	for version, want := range map[string]string{
		"rtp96": "5d7e1d6a4a50d685d1e8fe3a47cc4b88c02cbb3d6a4d6bbddb998506624866e9",
		"rtp94": "f5e6ee4760e349cefad84a2a1fedd80922b0d7acc3c1d09e8118acf06748bf33",
		"rtp92": "6576abe9471554369a222dde74fc6d0708e61104b12b811a52c2017fe7a38bc5",
	} {
		c := fair.Commit(seed, neon(t, version).Hash(), 1)
		if got := hex.EncodeToString(c[:]); got != want {
			t.Errorf("%s 的承諾 %s，應為 %s", version, got, want)
		}
	}
	key, err := fair.NewKey(seed, vectorClient)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hex.EncodeToString(key[:]), "dc8d33d3fafc78cd8ed9339ce7e3d9dcac0cbbca01011299c8886538abeddfb3"; got != want {
		t.Errorf("K = %s，應為 %s", got, want)
	}

	const nonce0 = "ff7c1c5590a288da 86f600f2fb70aefa 73820a0e545bb43c 166b4d750bc22b14 e9d93b7a3f25ab27"
	for _, tc := range []struct {
		version string
		nonce   uint64
		draws   string
		stops   string
		rows    [3]string // 上、中、下
		wins    []string  // 線 符號 連線數 倍數
		total   int64
	}{
		{"rtp96", 0, nonce0, "12 14 24 6 11", [3]string{"G M M M C", "P C C C P", "L P G L L"}, nil, 0},
		{
			"rtp96", 5, "8fdb4b95601ea077 97b64c43bd3e37a0 868e7cc1a8214300 8f80b2797294bfae d096c3cfd0a42be9", "1 12 6 12 13",
			[3]string{"W B M B L", "7 L C L M", "M M L M G"},
			[]string{"4 LEMON 5 100"},
			100,
		},
		{
			"rtp96", 42, "24a2c2dd784625f0 7e19c1cfe533f45c d4c470097da2b166 f6c60073701504f8 6077664f3439d9c4", "0 12 0 14 18",
			[3]string{"B B W M B", "W L 7 C P", "7 M B P L"},
			[]string{"2 BELL 3 30", "6 BELL 3 30"},
			60,
		},
		{
			"rtp96", 51, "ac6148f3e1169ef0 361e6888b22bfd60 efec3be7b3d91498 b6d33fb04edf279f 09622ccf594f34a1", "14 24 28 21 19",
			[3]string{"L M L P P", "C C C B L", "B G W L P"},
			[]string{"1 CHERRY 3 8"},
			8,
		},
		{
			"rtp96", 6901, "9444419656b338d1 8b0f2b684651cfa6 bf2852e7d8993be3 6335d0d768bfc9cf ef074e1d19eccc69", "1 0 29 3 23",
			[3]string{"W W C L L", "7 7 W P M", "M B 7 G B"},
			[]string{"1 SEVEN 3 50", "2 CHERRY 3 8", "4 SEVEN 3 50", "8 WILD 3 50", "10 SEVEN 3 50"},
			208,
		},
		{
			"rtp94", 0, nonce0, "12 14 24 6 11",
			[3]string{"M M M M G", "G C C C C", "P P G L P"},
			[]string{"2 MELON 4 80"},
			80,
		},
		{
			"rtp94", 11885, "8d79b513ceae07ba 93836b411a88ccea a102df53bb705a84 3f8399f7dae0e6fd 4dce51acb30b8abd", "0 0 0 19 3",
			[3]string{"G W W G G", "W 7 7 C L", "7 B B P M"},
			[]string{"1 SEVEN 3 50", "2 GRAPE 5 150", "5 SEVEN 3 50", "6 WILD 3 50", "7 BELL 3 30"},
			330,
		},
		{
			"rtp92", 0, nonce0, "12 14 24 6 11",
			[3]string{"C M M M G", "B C C C B", "P P G L P"},
			[]string{"10 CHERRY 4 20"},
			20,
		},
	} {
		name := fmt.Sprintf("%s nonce %d", tc.version, tc.nonce)
		stream, err := key.Stream(tc.nonce)
		if err != nil {
			t.Fatal(err)
		}
		draws := make([]string, 5)
		for i := range draws {
			draws[i] = fmt.Sprintf("%016x", stream.Uint64(uint16(i)))
		}
		if got := strings.Join(draws, " "); got != tc.draws {
			t.Errorf("%s 的亂數\n  %s，應為\n  %s", name, got, tc.draws)
		}
		m := neon(t, tc.version)
		for _, bet := range []int64{1, 10} {
			r, err := fair.Play(m, seed, fair.Input{ClientSeed: vectorClient, Nonce: tc.nonce, LineBet: bet})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Trim(fmt.Sprint(r.Stops), "[]"); got != tc.stops {
				t.Errorf("%s 的停點 %s，應為 %s", name, got, tc.stops)
			}
			if got := windowRows(t, m, r.Window); got != tc.rows {
				t.Errorf("%s 的盤面 %q，應為 %q", name, got, tc.rows)
			}
			wins := make([]string, len(r.Wins))
			for i, w := range r.Wins {
				wins[i] = fmt.Sprintf("%d %s %d %d", w.Line, w.Symbol, w.Count, w.Multiplier)
				if w.Amount != w.Multiplier*bet {
					t.Errorf("%s 線注 %d：%+v 的贏分不是倍數 × 線注", name, bet, w)
				}
			}
			if got, want := strings.Join(wins, "、"), strings.Join(tc.wins, "、"); got != want {
				t.Errorf("%s 的中獎 %s，應為 %s", name, got, want)
			}
			if r.TotalWin != tc.total*bet || r.TotalBet != 10*bet {
				t.Errorf("%s 線注 %d：押 %d 贏 %d，應為押 %d 贏 %d", name, bet, r.TotalBet, r.TotalWin, 10*bet, tc.total*bet)
			}
		}
	}
}

// windowRows 把盤面（第 1 輪由上到下，再第 2 輪…的符號 id）轉成三列代碼。
func windowRows(tb testing.TB, m *sim.Machine, window []string) [3]string {
	tb.Helper()
	t := m.Title()
	if len(window) != t.Reels*t.Rows {
		tb.Fatalf("盤面 %d 格，應為 %d", len(window), t.Reels*t.Rows)
	}
	var rows [3]string
	for i, id := range window {
		for _, s := range t.Symbols {
			if s.ID == id {
				rows[i%t.Rows] = strings.TrimSpace(rows[i%t.Rows] + " " + s.Code)
			}
		}
	}
	return rows
}

// 承諾涵蓋 server_seed、版本雜湊與 rules_version 的每一個位元（game-rules §4）。
func TestCommitCoversEveryInput(t *testing.T) {
	t.Parallel()
	seed, hash := vectorSeed(), neon(t, "rtp96").Hash()
	base := fair.Commit(seed, hash, 1)
	seen := map[[32]byte]string{base: "原本"}
	try := func(name string, c [32]byte) {
		if prev, dup := seen[c]; dup {
			t.Errorf("%s 的承諾與 %s 相同", name, prev)
		}
		seen[c] = name
	}
	for i := range 256 {
		s, h := seed, hash
		s[i/8] ^= 1 << (i % 8)
		h[i/8] ^= 1 << (i % 8)
		try(fmt.Sprintf("server_seed 位元 %d", i), fair.Commit(s, hash, 1))
		try(fmt.Sprintf("版本雜湊位元 %d", i), fair.Commit(seed, h, 1))
	}
	for i := range 32 {
		try(fmt.Sprintf("rules_version 位元 %d", i), fair.Commit(seed, hash, 1^1<<i))
	}
}

func TestClientSeedFormat(t *testing.T) {
	t.Parallel()
	const all = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_-"
	for _, ok := range []string{"a", "0", "-", "_", all, strings.Repeat("f", 32)} {
		if _, err := fair.NewKey(vectorSeed(), ok); err != nil {
			t.Errorf("%q 應該合法：%v", ok, err)
		}
	}
	for _, bad := range []string{"", all + "x", "a b", "種子", "a\n", "a.b", "a+b", "a/b", "a=b", "\x00"} {
		if _, err := fair.NewKey(vectorSeed(), bad); !errors.Is(err, fair.ErrClientSeed) {
			t.Errorf("%q 的錯誤是 %v，應為 ErrClientSeed", bad, err)
		}
	}
}

// counter = nonce × 2^16 + draw，序號上限 2^48 − 1；期望值在測試裡照 game-rules §4 的定義另算一次。
func TestStreamCounter(t *testing.T) {
	t.Parallel()
	key, err := fair.NewKey(vectorSeed(), vectorClient)
	if err != nil {
		t.Fatal(err)
	}
	for _, nonce := range []uint64{0, 1, 2, 1 << 20, fair.MaxNonce} {
		s, err := key.Stream(nonce)
		if err != nil {
			t.Fatalf("序號 %d：%v", nonce, err)
		}
		for _, draw := range []uint16{0, 1, 255, 256, 65535} {
			msg := append(append([]byte{}, key[:]...), 1)
			msg = binary.BigEndian.AppendUint64(msg, nonce*65536+uint64(draw))
			sum := sha256.Sum256(msg)
			if got, want := s.Uint64(draw), binary.BigEndian.Uint64(sum[:8]); got != want {
				t.Errorf("序號 %d 第 %d 次：%016x，應為 %016x", nonce, draw, got, want)
			}
		}
	}
	for _, nonce := range []uint64{fair.MaxNonce + 1, 1 << 63} {
		if _, err := key.Stream(nonce); !errors.Is(err, fair.ErrNonce) {
			t.Errorf("序號 %d 的錯誤是 %v，應為 ErrNonce", nonce, err)
		}
	}
	if fair.MaxNonce != 1<<48-1 {
		t.Errorf("序號上限 %d，應為 2^48 − 1", uint64(fair.MaxNonce))
	}
}

// 同一組金鑰、序號與線注，重新載入款式後經 sim 與真正的機制仍算出同一局（憲法第 2 條）。
func TestPlayDeterminism(t *testing.T) {
	t.Parallel()
	a, b := neon(t, "rtp92"), neon(t, "rtp92")
	for nonce := range uint64(500) {
		in := fair.Input{ClientSeed: vectorClient, Nonce: nonce, LineBet: 5}
		x, errX := fair.Play(a, vectorSeed(), in)
		y, errY := fair.Play(b, vectorSeed(), in)
		if errX != nil || errY != nil {
			t.Fatal(errX, errY)
		}
		if sx, sy := fmt.Sprintf("%+v", x), fmt.Sprintf("%+v", y); sx != sy {
			t.Fatalf("序號 %d 的結果不同：\n%s\n%s", nonce, sx, sy)
		}
	}
}

func TestPlayRejectsBadInput(t *testing.T) {
	t.Parallel()
	m := neon(t, "rtp96")
	for _, tc := range []struct {
		in   fair.Input
		want error
	}{
		{fair.Input{ClientSeed: "", Nonce: 0, LineBet: 1}, fair.ErrClientSeed},
		{fair.Input{ClientSeed: "a", Nonce: fair.MaxNonce + 1, LineBet: 1}, fair.ErrNonce},
		{fair.Input{ClientSeed: "a", Nonce: 0, LineBet: 0}, sim.ErrLineBet},
	} {
		if _, err := fair.Play(m, vectorSeed(), tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%+v 的錯誤是 %v，應為 %v", tc.in, err, tc.want)
		}
	}
}
