package backoffice

import (
	"math"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 容許帶（SPEC §6.1.1，裁決 D-02）。
const (
	zScore              = 3.0
	minEffectiveSamples = 10_000.0
)

// Band 是理論值上下 z 個標準差的容許帶（不是真實 RTP 的信賴區間）。
type Band struct{ Low, High float64 }

// Verdict 是實際 RTP 對容許帶的判定。
type Verdict int

// 判定的五種結果。
const (
	VerdictNoBand       Verdict = iota // 缺 σ²、平方和或理論值，不畫帶
	VerdictInside                      // 在帶內
	VerdictOutside                     // 超出
	VerdictInsufficient                // 樣本不足，不判定
	VerdictNotProvided                 // 遊戲沒有提供算實際 RTP 的欄位（送的是 0），不算也不判定
)

// RTPBand 算一個（RTP 版本, 下注種類）的實際 RTP（回報 ÷ 押注，SPEC §6.1；遊戲沒帶回報時回報就是派彩）、容許帶與判定。theo 為 nil 表示沒有理論值。
// 容許帶 = R ± z·σ·√Q / ΣW；有效樣本數 (ΣW)² / Q 小於 10,000 時樣本不足，不標超出。
func RTPBand(wager, ret int64, sqSum *float64, theo *opsv1.TheoreticalRtp) (actual float64, band *Band, v Verdict) {
	if wager <= 0 {
		return 0, nil, VerdictNoBand
	}
	actual = float64(ret) / float64(wager)
	if theo == nil || theo.PayoutVariancePerUnit == nil || theo.GetPayoutVariancePerUnit() <= 0 || sqSum == nil || *sqSum <= 0 {
		return actual, nil, VerdictNoBand
	}
	w := float64(wager)
	half := zScore * math.Sqrt(theo.GetPayoutVariancePerUnit()) * math.Sqrt(*sqSum) / w
	band = &Band{Low: theo.GetRtp() - half, High: theo.GetRtp() + half}
	if w*w / *sqSum < minEffectiveSamples {
		return actual, band, VerdictInsufficient
	}
	// 邊界上（含浮點誤差）算帶內：寧可少標超出。
	const eps = 1e-12
	if actual < band.Low-eps || actual > band.High+eps {
		return actual, band, VerdictOutside
	}
	return actual, band, VerdictInside
}
