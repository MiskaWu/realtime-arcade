package fair_test

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

func quarry(tb testing.TB, version string) *sim.Machine {
	tb.Helper()
	t, ok := catalog(tb).Title("neon-quarry")
	if !ok {
		tb.Fatal("找不到 neon-quarry")
	}
	v, ok := t.Version(version)
	if !ok {
		tb.Fatalf("找不到版本 %s", version)
	}
	return v.Machine
}

// neon-quarry §10 的測試向量：種子與 K 同第一款（每局的亂數與款式無關），停點對 30 格的輪帶取，判獎是路數。
func TestNeonQuarryVectors(t *testing.T) {
	t.Parallel()
	seed := vectorSeed()
	for version, want := range map[string]string{
		"rtp96": "695b5d722536d1df8c430c0f127bf56998aa5d92475d14ef6ca01bbcc70df04e",
		"rtp94": "9c1a626d9ff02c52a711f18a7461034729c4d37c6df0ad9216f18d0cd55dd86a",
		"rtp92": "6412d9c89e54bbe21a8bebebedf1342544e7676d626de7668c69b955886308e7",
	} {
		c := fair.Commit(seed, quarry(t, version).Hash(), 1)
		if got := hex.EncodeToString(c[:]); got != want {
			t.Errorf("%s 的承諾 %s，應為 %s", version, got, want)
		}
	}
	key, err := fair.NewKey(seed, vectorClient)
	if err != nil {
		t.Fatal(err)
	}

	const (
		nonce0   = "ff7c1c5590a288da 86f600f2fb70aefa 73820a0e545bb43c 166b4d750bc22b14 e9d93b7a3f25ab27"
		nonce1   = "b17564b856758dbe 2afa5c1dce6ef58f 8b8f42020b7ee90c 25609860cb214da0 1923b4429f4bc319"
		nonce41  = "07be01334eb1fc6e 4c2c4d5b0d2ded00 92f9d75f3c6f5b57 e6e71f16a52e7c4c cfc9c96b7a26d2a6"
		nonce62  = "2244ad537a3098e7 1d9477f035f02640 c45d62b96192740d 40ae988586945516 5ea4f0e37f24ea8e"
		nonce927 = "4e8bbbdb296d9022 53bffd686ff4cd95 da3c0087dd88a8ed 83ee011314d9418e 6732a166ebd3519f"
	)
	type vector struct {
		nonce uint64
		draws string
		stops string
		rows  [3]string // 上、中、下
		wins  []string  // 符號 連線數 倍數（線號一律 0）
		total int64
	}
	same := []vector{
		{0, nonce0, "12 14 24 6 11", [3]string{"K R E D B", "E E B D A", "J J A D R"}, []string{"EMERALD 3 10"}, 10},
		{1, nonce1, "2 7 12 14 25", [3]string{"R D A K B", "Q D K R A", "B J R E K"}, nil, 0},
		{62, nonce62, "11 16 29 12 4", [3]string{"Q J J A A", "K W W Q D", "E Q R K D"}, []string{"EMERALD 3 10", "KING 4 9", "QUEEN 4 16"}, 35},
		{927, nonce927, "6 5 5 8 7", [3]string{"D K K D D", "D D D J Q", "A D D W J"}, []string{"DIAMOND 5 4800"}, 4800},
	}
	jack41 := vector{41, nonce41, "26 28 19 10 22", [3]string{"J Q B W K", "K J A B R", "Q W K A E"}, []string{"KING 5 30"}, 30}
	vectors := map[string][]vector{
		"rtp96": append([]vector{{41, nonce41, "26 28 19 10 22", [3]string{"A Q B W K", "K J A B R", "Q W K A E"}, []string{"ACE 4 20", "KING 5 30"}, 50}}, same...),
		"rtp94": append([]vector{jack41}, same...),
		"rtp92": append([]vector{jack41}, same...),
	}
	for version, list := range vectors {
		m := quarry(t, version)
		for _, tc := range list {
			name := fmt.Sprintf("%s nonce %d", version, tc.nonce)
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
					wins[i] = fmt.Sprintf("%s %d %d", w.Symbol, w.Count, w.Multiplier)
					if w.Line != 0 || w.Amount != w.Multiplier*bet {
						t.Errorf("%s 線注 %d：%+v 的線號不是 0，或贏分不是倍數 × 線注", name, bet, w)
					}
				}
				if got, want := strings.Join(wins, "、"), strings.Join(tc.wins, "、"); got != want {
					t.Errorf("%s 的中獎 %s，應為 %s", name, got, want)
				}
				if r.TotalWin != tc.total*bet || r.TotalBet != 25*bet {
					t.Errorf("%s 線注 %d：押 %d 贏 %d，應為押 %d 贏 %d", name, bet, r.TotalBet, r.TotalWin, 25*bet, tc.total*bet)
				}
			}
		}
	}
}
