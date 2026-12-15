package fair_test

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

func geode(tb testing.TB) *sim.Machine {
	tb.Helper()
	t, ok := catalog(tb).Title("neon-geode")
	if !ok {
		tb.Fatal("找不到 neon-geode")
	}
	v, ok := t.Version("rtp96")
	if !ok {
		tb.Fatal("找不到版本 rtp96")
	}
	return v.Machine
}

// values 把規格 §10 的「上／中／下」三列面額（總押注的倍數，· 是空格）轉成局紀錄的順序（第 1 輪由上到下，再第 2 輪…）與單位（線注 = × 25）。
func values(tb testing.TB, s string) []int64 {
	tb.Helper()
	rows := strings.Split(s, " ／ ")
	out := make([]int64, 15)
	for row, line := range rows {
		for reel, cell := range strings.Fields(line) {
			if cell == "·" {
				continue
			}
			v, err := strconv.ParseInt(cell, 10, 64)
			if err != nil {
				tb.Fatal(err)
			}
			out[reel*3+row] = v * 25
		}
	}
	return out
}

// neon-geode §10 的測試向量（驗收 G5）：承諾、停點、盤面、基本局與每次重轉的面額、贏分明細、抽樣次數。
func TestNeonGeodeVectors(t *testing.T) {
	t.Parallel()
	seed := vectorSeed()
	m := geode(t)
	key, err := fair.NewKey(seed, vectorClient)
	if err != nil {
		t.Fatal(err)
	}
	c := fair.Commit(seed, m.Hash(), 1)
	if got := hex.EncodeToString(c[:]); got != "d26b48ba089f6b8dfa3f68c24b8736a15034d691c45e5d5fc9f0f11dc9fe9384" {
		t.Errorf("承諾 %s", got)
	}
	// nonce169 第 169 局：規格 §10 每次重轉結束時的面額，一轉一列。
	nonce169 := []string{
		"2 · · · 5 ／ · 2 2 · 4 ／ 2 · 5 2 2",
		"2 · · · 5 ／ · 2 2 · 4 ／ 2 · 5 2 2",
		"2 · · · 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
		"2 · · 2 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
		"2 · 5 2 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
		"2 · 5 2 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
		"2 · 5 2 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
		"2 · 5 2 5 ／ 1 2 2 · 4 ／ 2 · 5 2 2",
	}
	// nonce2954 第 2954 局（全滿）：規格 §10 每次重轉結束時的面額，一轉一列。
	nonce2954 := []string{
		"1 · 5 1 · ／ · 2 · 8 2 ／ 1 · 3 1 ·",
		"1 · 5 1 · ／ · 2 · 8 2 ／ 1 2 3 1 ·",
		"1 · 5 1 · ／ · 2 3 8 2 ／ 1 2 3 1 2",
		"1 · 5 1 · ／ · 2 3 8 2 ／ 1 2 3 1 2",
		"1 · 5 1 · ／ · 2 3 8 2 ／ 1 2 3 1 2",
		"1 · 5 1 2 ／ 1 2 3 8 2 ／ 1 2 3 1 2",
		"1 · 5 1 2 ／ 1 2 3 8 2 ／ 1 2 3 1 2",
		"1 8 5 1 2 ／ 1 2 3 8 2 ／ 1 2 3 1 2",
	}
	for _, tc := range []struct {
		nonce uint64
		stops string
		rows  [3]string
		base  string   // 觸發時的面額；沒觸發是空字串
		subs  []string // 每次重轉結束時的面額
		wins  []string // 符號 連線數 倍數
		draws int
		total int64
	}{
		{0, "12 14 24 6 11", [3]string{"K B M F S", "M M S F A", "J J A F B"}, "", nil, []string{"MUSHROOM 3 10"}, 5, 10},
		{1, "2 7 12 14 25", [3]string{"B F A K S", "C F K B C", "S C B M K"}, "", nil, nil, 5, 0},
		{169, "1 18 6 25 2", [3]string{"C Q F S C", "B C F A K", "C A F C C"}, "2 · · · 5 ／ · 2 · · · ／ 2 · · 2 2", nonce169, []string{"CLUSTER 12 850"}, 56, 850},
		{2954, "16 20 18 3 27", [3]string{"C A C C K", "A C S A C", "C J C C J"}, "1 · 5 1 · ／ · 2 · · 2 ／ 1 · 3 1 ·", nonce2954, []string{"CLUSTER 15 1050", "CLUSTER 15 3000"}, 49, 4050},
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
			var base []int64
			if tc.base != "" {
				base = values(t, tc.base)
			}
			if !slices.Equal(r.Values, base) {
				t.Errorf("%s 的基本局面額 %v，應為 %v", name, r.Values, base)
			}
			if len(r.Subs) != len(tc.subs) {
				t.Fatalf("%s 重轉 %d 次，應為 %d", name, len(r.Subs), len(tc.subs))
			}
			for i, s := range r.Subs {
				if want := values(t, tc.subs[i]); !slices.Equal(s.Values, want) || len(s.Stops)+len(s.Window)+len(s.Wins) != 0 || s.Index != i+1 {
					t.Errorf("%s 第 %d 次重轉 %+v，面額應為 %v", name, i+1, s, want)
				}
			}
			wins := make([]string, len(r.Wins))
			for i, w := range r.Wins {
				wins[i] = fmt.Sprintf("%s %d %d", w.Symbol, w.Count, w.Multiplier)
				if w.Line != 0 || w.Amount != w.Multiplier*bet {
					t.Errorf("%s：%+v 的線號不是 0，或贏分不是倍數 × 線注", name, w)
				}
			}
			if got, want := strings.Join(wins, "、"), strings.Join(tc.wins, "、"); got != want {
				t.Errorf("%s 的中獎 %s，應為 %s", name, got, want)
			}
			if r.TotalWin != tc.total*bet || r.TotalBet != 25*bet {
				t.Errorf("%s：押 %d 贏 %d，應為押 %d 贏 %d", name, r.TotalBet, r.TotalWin, 25*bet, tc.total*bet)
			}
			// 抽樣次數不在局紀錄裡，直接用同一條亂數流轉一次機台來數（規格 §10：拒絕重抽也算一次）。
			stream, err := key.Stream(tc.nonce)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := m.Spin(stream, bet); err != nil || res.Draws != tc.draws {
				t.Errorf("%s：抽樣 %d 次（%v），應為 %d 次", name, res.Draws, err, tc.draws)
			}
			if err := fair.Verify(seed, r, func([32]byte) (*sim.Machine, bool) { return m, true }); err != nil {
				t.Errorf("%s 驗算不過：%v", name, err)
			}
		}
	}
}
