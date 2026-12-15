package engine_test

import (
	"encoding/hex"
	"math/big"
	"os"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const geode = "neon-geode"

func loadGeode(tb testing.TB) *engine.Title {
	tb.Helper()
	t, err := engine.Load(titles.FS, geode, registry(tb))
	if err != nil {
		tb.Fatalf("載入 %s：%v", geode, err)
	}
	return t
}

// neon-geode §10.1 的版本雜湊。
var geodeHashes = map[string]string{
	"rtp96": "f254cc927c74d90e41e0ba807e4d1c666b98335b5403b068de6ec7aa109a00d2",
}

// neon-geode §10.1：版本雜湊與標準文字全文（驗收 G5）。資料檔抄錯、標準參數的寫法與 engine.md §5.6 不一致，都會在這裡失敗。
func TestNeonGeodeVersionHash(t *testing.T) {
	t.Parallel()
	tl := loadGeode(t)
	if len(tl.Versions) != 1 || tl.Versions[0].ID != "rtp96" {
		t.Fatalf("只有一個版本 rtp96，得到 %d 個", len(tl.Versions))
	}
	v := tl.Versions[0]
	want, err := os.ReadFile("testdata/neon-geode-rtp96.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(v.Hash[:]); got != geodeHashes["rtp96"] {
		t.Errorf("版本雜湊 %s", got)
	}
	if v.Canonical != string(want) {
		t.Errorf("標準文字與 §10.1 不同：\n%s", v.Canonical)
	}
}

// 憲法第 3 條：路數與鎖定重轉的理論期望值相加，精確等於宣告值（§6.4）；兩項各自等於 §6.1、§6.3 的推導。
func TestNeonGeodeDeclaredRTP(t *testing.T) {
	t.Parallel()
	tl := loadGeode(t)
	if len(tl.Mechanics) != 2 || tl.Mechanics[0].Info().Units != 25 || tl.Mechanics[1].Info().MaxDraws != 285 {
		t.Fatalf("應有 ways 與 hold-respin 兩個機制、總押注 25 倍線注、名目抽樣上限 285")
	}
	v := tl.Versions[0]
	base, err := tl.Mechanics[0].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if base.Cmp(big.NewRat(380409, 625000)) != 0 {
		t.Errorf("基本局 RTP %s，應為 380409/625000", base.RatString())
	}
	feature, err := tl.Mechanics[1].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if sum := new(big.Rat).Add(base, feature); sum.Cmp(v.RTP) != 0 {
		t.Errorf("兩項相加 %s，不等於宣告值 %s", sum.RatString(), v.RTP.RatString())
	}
	if f, _ := v.RTP.Float64(); f < 0.959905-5e-7 || f > 0.959905+5e-7 {
		t.Errorf("宣告值約 %v，規格約 95.9905%%", f)
	}
}
