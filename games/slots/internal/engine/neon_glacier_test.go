package engine_test

import (
	"encoding/hex"
	"math/big"
	"os"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

const glacier = "neon-glacier"

func loadGlacier(tb testing.TB) *engine.Title {
	tb.Helper()
	t, err := engine.Load(titles.FS, glacier, registry(tb))
	if err != nil {
		tb.Fatalf("載入 %s：%v", glacier, err)
	}
	return t
}

// neon-glacier §10.1 的版本雜湊。
var glacierHashes = map[string]string{
	"rtp96": "5a18fe167f3a6233e3bd74b4bfda4198f574bc18c07fe4b743aaf091fe40a055",
}

// neon-glacier §10.1：版本雜湊與標準文字全文（驗收 G8）。資料檔抄錯、標準參數的寫法與 engine.md §5.7 不一致，都會在這裡失敗。
func TestNeonGlacierVersionHash(t *testing.T) {
	t.Parallel()
	tl := loadGlacier(t)
	if len(tl.Versions) != 1 || tl.Versions[0].ID != "rtp96" {
		t.Fatalf("只有一個版本 rtp96，得到 %d 個", len(tl.Versions))
	}
	v := tl.Versions[0]
	want, err := os.ReadFile("testdata/neon-glacier-rtp96.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(v.Hash[:]); got != glacierHashes["rtp96"] {
		t.Errorf("版本雜湊 %s", got)
	}
	if v.Canonical != string(want) {
		t.Errorf("標準文字與 §10.1 不同：\n%s", v.Canonical)
	}
}

// 憲法第 3 條：路數與連消的理論期望值相加，精確等於宣告值（§6.3）；兩項各自等於 §6.1、§6.2 的推導（驗收 G7）。
func TestNeonGlacierDeclaredRTP(t *testing.T) {
	t.Parallel()
	tl := loadGlacier(t)
	if len(tl.Mechanics) != 2 || tl.Mechanics[0].Info().Units != 25 || tl.Mechanics[1].Info().MaxDraws != 0 {
		t.Fatalf("應有 ways 與 cascade 兩個機制、總押注 25 倍線注、連消不抽亂數")
	}
	v := tl.Versions[0]
	base, err := tl.Mechanics[0].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if base.Cmp(big.NewRat(468897660, 607500000)) != 0 {
		t.Errorf("基本局 RTP %s，應為 468897660/607500000", base.RatString())
	}
	cascade, err := tl.Mechanics[1].ExpectedReturn(v.Machine.Strips())
	if err != nil {
		t.Fatal(err)
	}
	if cascade.Cmp(big.NewRat(114288351, 607500000)) != 0 {
		t.Errorf("連消 RTP %s，應為 114288351/607500000", cascade.RatString())
	}
	if sum := new(big.Rat).Add(base, cascade); sum.Cmp(v.RTP) != 0 || v.RTP.Cmp(big.NewRat(194395337, 202500000)) != 0 {
		t.Errorf("兩項相加 %s、宣告值 %s，應都是 194395337/202500000", sum.RatString(), v.RTP.RatString())
	}
}
