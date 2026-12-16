package engine_test

import (
	"encoding/hex"
	"math/big"
	"os"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const hive = "neon-hive"

func loadHive(tb testing.TB) *engine.Title {
	tb.Helper()
	t, err := engine.Load(titles.FS, hive, registry(tb))
	if err != nil {
		tb.Fatalf("載入 %s：%v", hive, err)
	}
	return t
}

// neon-hive §10 的版本雜湊。
var hiveHashes = map[string]string{
	"rtp96": "fc23d8ebeb8ef7fe3700a983ae34a88a158bc152ff4706f2334646bc19581555",
}

// neon-hive §10：版本雜湊與標準文字全文（驗收 H6）。資料檔抄錯、標準參數的寫法與 engine.md §5.8 不一致，都會在這裡失敗。
func TestNeonHiveVersionHash(t *testing.T) {
	t.Parallel()
	tl := loadHive(t)
	if len(tl.Versions) != 1 || tl.Versions[0].ID != "rtp96" {
		t.Fatalf("只有一個版本 rtp96，得到 %d 個", len(tl.Versions))
	}
	v := tl.Versions[0]
	want, err := os.ReadFile("testdata/neon-hive-rtp96.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(v.Hash[:]); got != hiveHashes["rtp96"] {
		t.Errorf("版本雜湊 %s", got)
	}
	if v.Canonical != string(want) {
		t.Errorf("標準文字與 §10 不同：\n%s", v.Canonical)
	}
}

// 憲法第 3 條：路數與蜂巢的理論期望值相加，精確等於宣告值（§6.4）；兩項各自等於 §6.1、§6.3 的推導。v1.1.0 起兩個環境都開（D-2026-12-16-Z-01）。
func TestNeonHiveDeclaredRTP(t *testing.T) {
	t.Parallel()
	tl := loadHive(t)
	if len(tl.Mechanics) != 2 || tl.Mechanics[0].Info().Units != 25 || tl.Mechanics[1].Info().Canonical != "symbol=NECTAR;cells=19;value=8" {
		t.Fatalf("應有 ways 與 meter 兩個機制、總押注 25 倍線注、蜂巢 19 格每顆 8 倍線注")
	}
	if !tl.OpenIn(engine.StageNext) || !tl.OpenIn(engine.StageProd) {
		t.Errorf("預備與正式環境都要開，得到 %v", tl.Stages)
	}
	v := tl.Versions[0]
	for i, want := range []*big.Rat{big.NewRat(1_000_377, 1_250_000), big.NewRat(4, 25)} {
		got, err := tl.Mechanics[i].ExpectedReturn(v.Machine.Strips())
		if err != nil {
			t.Fatal(err)
		}
		if got.Cmp(want) != 0 {
			t.Errorf("第 %d 個機制的期望值 %s，應為 %s", i, got.RatString(), want.RatString())
		}
	}
	if v.RTP.Cmp(big.NewRat(1_200_377, 1_250_000)) != 0 {
		t.Errorf("宣告值 %s，應為 1200377/1250000", v.RTP.RatString())
	}
}
