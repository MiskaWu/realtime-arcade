package engine_test

import (
	"encoding/hex"
	"math/big"
	"os"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const quarry = "neon-quarry"

func loadQuarry(tb testing.TB) *engine.Title {
	tb.Helper()
	t, err := engine.Load(titles.FS, quarry, registry(tb))
	if err != nil {
		tb.Fatalf("載入 %s：%v", quarry, err)
	}
	return t
}

// neon-quarry §10.1 的三個版本雜湊。資料檔抄錯，或標準文字的實作與 engine.md §3.6 不一致，都會在這裡失敗。
var quarryHashes = map[string]string{
	"rtp96": "6ad47f32d9864411ca773a3a7e833993bced9a867868395c5111738fd6e78626",
	"rtp94": "f565c9104fb0ffddee923953bc3eadb34e6a172626598fcac2ffa17df11f1caf",
	"rtp92": "76a3f5ed53423ee70ebc2349254303c8ed7b7da92e16d9e2847cef698593d7ad",
}

func TestNeonQuarryVersionHash(t *testing.T) {
	t.Parallel()
	tl := loadQuarry(t)
	if len(tl.Versions) != len(quarryHashes) {
		t.Fatalf("有 %d 個版本，應為 %d", len(tl.Versions), len(quarryHashes))
	}
	want, err := os.ReadFile("testdata/neon-quarry-rtp96.txt") // §10.1 的標準文字全文
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int{"rtp96": 1003, "rtp94": 1003, "rtp92": 1001}
	for _, v := range tl.Versions {
		if got := hex.EncodeToString(v.Hash[:]); got != quarryHashes[v.ID] {
			t.Errorf("%s 的版本雜湊 %s，應為 %s", v.ID, got, quarryHashes[v.ID])
		}
		if len(v.Canonical) != sizes[v.ID] {
			t.Errorf("%s 的標準文字 %d 位元組，應為 %d", v.ID, len(v.Canonical), sizes[v.ID])
		}
		if v.ID == "rtp96" && v.Canonical != string(want) {
			t.Errorf("標準文字與 §10.1 不同：\n%s", v.Canonical)
		}
	}
}

// 憲法第 3 條：每個版本由機制算出的理論 RTP 精確等於宣告值，也等於 neon-quarry §6 的推導。
func TestNeonQuarryDeclaredRTP(t *testing.T) {
	t.Parallel()
	tl := loadQuarry(t)
	if len(tl.Mechanics) != 1 || tl.Mechanics[0].Info().Units != 25 {
		t.Fatalf("應只有 ways 一個機制、總押注 25 倍線注")
	}
	for id, want := range map[string]*big.Rat{"rtp96": big.NewRat(300001, 312500), "rtp94": big.NewRat(587513, 625000), "rtp92": big.NewRat(57499, 62500)} {
		v, ok := tl.Version(id)
		if !ok {
			t.Errorf("沒有版本 %s", id)
			continue
		}
		got, err := tl.Mechanics[0].ExpectedReturn(v.Machine.Strips())
		if err != nil {
			t.Fatal(err)
		}
		if got.Cmp(want) != 0 || v.RTP.Cmp(want) != 0 {
			t.Errorf("%s：理論值 %s、宣告值 %s，應為 %s", id, got.RatString(), v.RTP.RatString(), want.RatString())
		}
	}
}

// neon-quarry §5：每輪 30 格、符號數；第 2–5 輪三版相同；相鄰相同只出現在鑽石的三格區塊；
// 三版的鑽石區塊與 WILD 在同一個索引。
func TestNeonQuarryReels(t *testing.T) {
	t.Parallel()
	tl := loadQuarry(t)
	const wild, diamond = 0, 1
	counts := map[string][9]int{ // 第 1 輪：W D R E B A K Q J
		"rtp96": {0, 3, 2, 3, 3, 3, 7, 5, 4},
		"rtp94": {0, 3, 2, 3, 3, 2, 6, 5, 6},
		"rtp92": {0, 3, 2, 1, 4, 2, 6, 7, 5},
	}
	rest := [4][9]int{ // 第 2–5 輪，三版相同
		{2, 3, 3, 3, 4, 4, 4, 3, 4},
		{2, 3, 3, 3, 4, 4, 4, 3, 4},
		{3, 3, 3, 3, 4, 4, 4, 2, 4},
		{0, 3, 3, 3, 4, 4, 5, 4, 4},
	}
	base := tl.Versions[0].Machine.Strips()
	for _, v := range tl.Versions {
		strips := v.Machine.Strips()
		if len(strips) != 5 {
			t.Fatalf("%s 有 %d 輪，應為 5", v.ID, len(strips))
		}
		for reel, want := range append([][9]int{counts[v.ID]}, rest[:]...) {
			strip := strips[reel]
			if len(strip) != 30 {
				t.Fatalf("%s 第 %d 輪 %d 格，應為 30", v.ID, reel+1, len(strip))
			}
			var got [9]int
			for i, s := range strip {
				got[s]++
				if s == strip[(i+1)%30] && s != diamond {
					t.Errorf("%s 第 %d 輪的 %d 與下一格符號相同", v.ID, reel+1, i)
				}
				if special := s == wild || s == diamond || base[reel][i] == wild || base[reel][i] == diamond; special && s != base[reel][i] {
					t.Errorf("%s 第 %d 輪索引 %d 的 WILD 或鑽石與 %s 不同位置", v.ID, reel+1, i, tl.Versions[0].ID)
				}
			}
			if reel > 0 && !slices.Equal(strip, base[reel]) {
				t.Errorf("%s 第 %d 輪與 %s 不同", v.ID, reel+1, tl.Versions[0].ID)
			}
			if got != want {
				t.Errorf("%s 第 %d 輪的符號數 %v，應為 %v", v.ID, reel+1, got, want)
			}
			if d := slices.Index(strip, diamond); d < 0 || d+2 >= len(strip) || strip[d+1] != diamond || strip[d+2] != diamond {
				t.Errorf("%s 第 %d 輪的鑽石不是連續三格", v.ID, reel+1)
			}
		}
	}
}
