package fair_test

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// neon-hive §10 的測試向量（驗收 H6）：承諾、第一個有花蜜的局與第一個 2 顆花蜜的局的停點、盤面、路數贏分、花蜜數與抽樣次數。
// 跨過一次滿格的連續局走伺服器的結算，在 games/slots/internal/app 的 TestNeonHiveChainVectors。
func TestNeonHiveVectors(t *testing.T) {
	t.Parallel()
	tl, ok := catalog(t).Title("neon-hive")
	if !ok {
		t.Fatal("找不到 neon-hive")
	}
	v, ok := tl.Version("rtp96")
	if !ok {
		t.Fatal("找不到版本 rtp96")
	}
	m := v.Machine
	seed := vectorSeed()
	key, err := fair.NewKey(seed, vectorClient)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(key[:]); got != "dc8d33d3fafc78cd8ed9339ce7e3d9dcac0cbbca01011299c8886538abeddfb3" {
		t.Errorf("K = %s，應和前四款相同", got)
	}
	c := fair.Commit(seed, m.Hash(), 1)
	if got := hex.EncodeToString(c[:]); got != "be5f0ef4c8fe82c2d6549fffbf36fd8c72d697bd625580c98e277c7212c410f2" {
		t.Errorf("承諾 %s", got)
	}
	for _, tc := range []struct {
		nonce uint64
		stops string
		rows  [3]string
		wins  []string // 符號 連線數 倍數
		drops int
	}{
		{2, "4 29 19 12 23", [3]string{"O N O A B", "D W A Q F", "D B K K O"}, []string{"FLOWER 3 6"}, 1},
		{13, "27 24 29 14 11", [3]string{"K F N K O", "Q O W B A", "N A B F B"}, nil, 2},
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
			wins := make([]string, len(r.Wins))
			var total int64
			for i, w := range r.Wins {
				wins[i] = fmt.Sprintf("%s %d %d", w.Symbol, w.Count, w.Multiplier)
				total += w.Multiplier * bet
			}
			if got, want := strings.Join(wins, "、"), strings.Join(tc.wins, "、"); got != want {
				t.Errorf("%s 的中獎 %s，應為 %s", name, got, want)
			}
			if r.TotalWin != total || r.TotalBet != 25*bet || r.Values != nil || len(r.Subs) != 0 {
				t.Errorf("%s：押 %d 贏 %d（中獎合計 %d），收集條不帶面額也沒有子局", name, r.TotalBet, r.TotalWin, total)
			}
			// 花蜜數與抽樣次數不在 fair 的局紀錄裡，直接用同一條亂數流轉一次機台：只抽 5 個停點，收集條不抽亂數（engine.md §5.8）。
			stream, err := key.Stream(tc.nonce)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := m.Spin(stream, bet); err != nil || res.Draws != 5 || res.Collected != tc.drops {
				t.Errorf("%s：抽樣 %d 次、花蜜 %d（%v），應為 5 次、%d", name, res.Draws, res.Collected, err, tc.drops)
			}
			if err := fair.Verify(seed, r, func([32]byte) (*sim.Machine, bool) { return m, true }); err != nil {
				t.Errorf("%s 驗算不過：%v", name, err)
			}
		}
	}
}
