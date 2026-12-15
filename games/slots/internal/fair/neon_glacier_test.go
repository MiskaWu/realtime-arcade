package fair_test

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

func glacier(tb testing.TB) *sim.Machine {
	tb.Helper()
	t, ok := catalog(tb).Title("neon-glacier")
	if !ok {
		tb.Fatal("找不到 neon-glacier")
	}
	v, ok := t.Version("rtp96")
	if !ok {
		tb.Fatal("找不到版本 rtp96")
	}
	return v.Machine
}

// drop 是規格 §10 一次掉落：每輪的頂、盤面（上／中／下三列）、乘過倍數的中獎（符號 連線數 倍數）。
type drop struct {
	top  string
	rows [3]string
	wins []string
}

// roundWins 把局紀錄的中獎寫成「符號 連線數 倍數」，以頓號相連；路數的線號是 0，贏分是倍數 × 線注。
func roundWins(tb testing.TB, ws []fair.Win, bet int64) string {
	tb.Helper()
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = fmt.Sprintf("%s %d %d", w.Symbol, w.Count, w.Multiplier)
		if w.Line != 0 || w.Amount != w.Multiplier*bet {
			tb.Errorf("%+v 的線號不是 0，或贏分不是倍數 × 線注", w)
		}
	}
	return strings.Join(out, "、")
}

// neon-glacier §10 的測試向量（驗收 G8）：承諾、停點、盤面、基本局中獎、每次掉落的頂、盤面與中獎、總贏分、抽樣次數。
// 每一步的期望值由另一條程式（作者暫存區的 Node，照 engine.md §5.7 從停點算起）產生，不是從實作抄的。
func TestNeonGlacierVectors(t *testing.T) {
	t.Parallel()
	seed := vectorSeed()
	m := glacier(t)
	key, err := fair.NewKey(seed, vectorClient)
	if err != nil {
		t.Fatal(err)
	}
	c := fair.Commit(seed, m.Hash(), 1)
	if got := hex.EncodeToString(c[:]); got != "c89442bf965e3d2df6c944c996fe2012a5de494a11f0e56dd4a23635a6591ec2" {
		t.Errorf("承諾 %s", got)
	}
	for _, tc := range []struct {
		nonce uint64
		stops string
		rows  [3]string
		wins  []string
		drops []drop
		total int64
	}{
		{0, "12 14 24 6 11", [3]string{"K P X S F", "X X F S A", "J J A S P"}, []string{"AXE 3 12"}, []drop{
			{"11 13 23 6 11", [3]string{"Q I P S F", "K P F S A", "J J A S P"}, nil},
		}, 12},
		{1, "2 7 12 14 25", [3]string{"P S A K F", "I S K P I", "F I P X K"}, nil, nil, 0},
		{17, "22 3 22 10 17", [3]string{"Q X J W K", "X A P F F", "K K X I A"}, []string{"AXE 4 36"}, []drop{
			{"21 2 21 9 17", [3]string{"J F K J K", "Q A J F F", "K K P I A"}, []string{"KING 3 10"}},
			{"20 1 20 9 17", [3]string{"K P I J K", "J F J F F", "Q A P I A"}, nil},
		}, 46},
		{387, "24 4 24 6 9", [3]string{"K A X S J", "F K F S I", "A S A S F"}, []string{"ACE 3 5"}, []drop{
			{"23 3 23 6 9", [3]string{"X X P S J", "K K X S I", "F S F S F"}, []string{"AXE 3 24"}},
			{"22 2 22 6 9", [3]string{"Q F J S J", "K K P S I", "F S F S F"}, []string{"FLAKE 3 30"}},
			{"21 1 21 6 9", [3]string{"J P K S J", "Q K J S I", "K S P S F"}, []string{"KING 3 25"}},
			{"20 0 20 6 9", [3]string{"K W I S J", "J P J S I", "Q S P S F"}, []string{"JACK 3 24"}},
			{"19 29 19 6 9", [3]string{"P J F S J", "K P I S I", "Q S P S F"}, []string{"PENGUIN 3 144"}},
			{"18 28 18 6 9", [3]string{"I Q I S J", "K J F S I", "Q S I S F"}, nil},
		}, 252},
	} {
		for _, bet := range []int64{1, 10} {
			name := fmt.Sprintf("nonce %d 線注 %d", tc.nonce, bet)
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
			if got, want := roundWins(t, r.Wins, bet), strings.Join(tc.wins, "、"); got != want {
				t.Errorf("%s 的基本局中獎 %s，應為 %s", name, got, want)
			}
			if len(r.Subs) != len(tc.drops) {
				t.Fatalf("%s 掉落 %d 次，應為 %d", name, len(r.Subs), len(tc.drops))
			}
			for i, s := range r.Subs {
				d := tc.drops[i]
				if got := strings.Trim(fmt.Sprint(s.Stops), "[]"); got != d.top || s.Index != i+1 || len(s.Values) != 0 {
					t.Errorf("%s 第 %d 次掉落：頂 %s、序號 %d、面額 %v，頂應為 %s", name, i+1, got, s.Index, s.Values, d.top)
				}
				if got := windowRows(t, m, s.Window); got != d.rows {
					t.Errorf("%s 第 %d 次掉落的盤面 %q，應為 %q", name, i+1, got, d.rows)
				}
				if got, want := roundWins(t, s.Wins, bet), strings.Join(d.wins, "、"); got != want {
					t.Errorf("%s 第 %d 次掉落的中獎 %s，應為 %s", name, i+1, got, want)
				}
			}
			if r.TotalWin != tc.total*bet || r.TotalBet != 25*bet {
				t.Errorf("%s：押 %d 贏 %d，應為押 %d 贏 %d", name, r.TotalBet, r.TotalWin, 25*bet, tc.total*bet)
			}
			// 連消不抽亂數：抽樣次數就是五輪的停點（規格 §10）。
			stream, err := key.Stream(tc.nonce)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := m.Spin(stream, bet); err != nil || res.Draws != 5 {
				t.Errorf("%s：抽樣 %d 次（%v），應為 5 次", name, res.Draws, err)
			}
			if err := fair.Verify(seed, r, func([32]byte) (*sim.Machine, bool) { return m, true }); err != nil {
				t.Errorf("%s 驗算不過：%v", name, err)
			}
		}
	}
}
