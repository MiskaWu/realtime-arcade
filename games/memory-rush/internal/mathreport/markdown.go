package mathreport

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// Markdown 把報告寫成 games/memory-rush/docs/math-report.md 的內容。輸出只取決於規則數值與程式，不含時間。
func (r *Report) Markdown() []byte {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("# 搶記憶體數學報告\n\n")
	w("由 `go run ./games/memory-rush/cmd/mathreport` 產生，不要手改；規則數值、結算或模擬改了而沒有重新產生，`TestReportUpToDate` 會失敗（L1）。\n")
	w("規則見 [game-rules §5、§7、§10](spec/game-rules.md)。押注只在**命中**時結算：沒打中的子彈逾時或局終全額退還，不進分母（§10 定理 3）。\n")
	w("分數是精確值；小數與百分比四捨五入到小數第 4 位。下面的「押注 1」指每單位押注，押注 2、5 的派彩與變異數照比例放大（變異數乘押注²）。\n\n")

	w("## 摘要\n\n")
	w("每種目標的每次命中 RTP 由窮舉精確算出，五種都等於宣告的 24/25（96%%），不相等就不會有這份報告。")
	rtp, sig := r.Sigma(0)
	w("整局模擬 %s 局、%s 次命中，實際 RTP %s，偏離 %+.2fσ（容許 ±%dσ）。\n\n",
		comma(uint64(r.Rounds.Rounds)), comma(r.totalHits()), pct(rtp), sig, ToleranceSigma)
	w("| 種類 | 擊殺派彩 | 派彩機率 | 每次命中 RTP | 變異數（押注 1） | 標準差 | 單發最大派彩（押注 5） |\n")
	w("|---|--:|--:|--:|--:|--:|--:|\n")
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		e := r.Exact[k]
		v, _ := e.Var.Float64()
		w("| %s | %d × 押注 | %s | %s | %s | %s | %s |\n", Names[k], e.Multiplier, ratPct(e.P), ratPct(e.RTP),
			ratDec(e.Var), dec4(math.Sqrt(v)), comma(e.Multiplier*5))
	}

	w("\n## 窮舉\n\n")
	w("對 10^6 個擲骰值（`ppm(prf(ROLL, bullet_id))`）逐一呼叫真正的結算函式；翻新貨擊殺後再對 10^6 個真假值（`ppm(prf(FAKE, target_id))`）逐一呼叫。")
	w("派彩倍數走真正的帳本（押 1、擊殺）。Σ派彩 = 擊殺數 × 真品數 × 倍數，整數比較，沒有捨入。\n\n")
	w("| 種類 | 擊殺門檻（ppm） | 擊殺的擲骰值 | 真品的真假值 | 倍數 | Σ派彩（÷ 10^12 = RTP） | RTP |\n")
	w("|---|--:|--:|--:|--:|--:|--:|\n")
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		e := r.Exact[k]
		w("| %s | %s | %s | %s | %d | %s | %s |\n", Names[k], comma(rules.Kinds[k].KillPPM), comma(e.KillRolls),
			comma(e.GenuineRolls), e.Multiplier, comma(e.KillRolls*e.GenuineRolls*e.Multiplier), ratPct(e.RTP))
	}
	w("\n變異數 = 倍數² × 派彩機率 − RTP²；和 [game-rules §10](spec/game-rules.md) 的變異數表逐位相同（`TestExactMatchesSpec`）。\n")

	w("\n## 每次命中的模擬\n\n")
	w("真正的 PRF 串流：第 i 次命中的擲骰是 `prf(ROLL, i)`、真假是 `prf(FAKE, i)`，每個種子 %s 次命中，種子和 L1 的 `TestRTPConvergence` 相同。", comma(HitsPerSeed))
	w("σ = √(命中數 × 變異數)。\n\n")
	w("| 種類 | 種子 | 命中 | Σ派彩（押注 1） | 實際 RTP | 偏離 | 結果 |\n")
	w("|---|--:|--:|--:|--:|--:|--:|\n")
	for _, h := range r.HitSim {
		w("| %s | %d | %s | %s | %s | %+.2fσ | %s |\n", Names[h.Kind], h.Seed+1, comma(h.Hits), comma(h.Paid),
			pct(float64(h.Paid)/float64(h.Hits)), h.Sigma, verdict(h.Sigma))
	}

	rs := r.Rounds
	w("\n## 整局模擬\n\n")
	w("真正的 `sim.Step` 跑 %s 局完整的 90 秒（固定種子），四個座位照開火冷卻能開就開，角度在座位合法範圍內均勻、押注 1、2、5 均勻，沒有瞄準。", comma(uint64(rs.Rounds)))
	w("押注與種類由開火、生成事件對回命中事件；σ = √(Σ 變異數 × 押注²)。每局結束都核對帳本守恆（定理 1）。\n\n")
	w("| 種類 | 命中 | 擊殺 | 假貨 | 已結算押注 | 派彩 | 實際 RTP | 偏離 | 結果 |\n")
	w("|---|--:|--:|--:|--:|--:|--:|--:|--:|\n")
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		t := rs.ByKind[k]
		kindRTP, kindSig := r.Sigma(k)
		w("| %s | %s | %s | %s | %s | %s | %s | %+.2fσ | %s |\n", Names[k], comma(t.Hits), comma(t.Kills), comma(t.Fakes),
			comma(t.Bet), comma(t.Payout), pct(kindRTP), kindSig, verdict(kindSig))
	}
	var all KindTally
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		t := rs.ByKind[k]
		all.Hits += t.Hits
		all.Kills += t.Kills
		all.Fakes += t.Fakes
		all.Bet += t.Bet
		all.Payout += t.Payout
	}
	w("| 合計 | %s | %s | %s | %s | %s | %s | %+.2fσ | %s |\n\n", comma(all.Hits), comma(all.Kills), comma(all.Fakes),
		comma(all.Bet), comma(all.Payout), pct(rtp), sig, verdict(sig))
	w("開火 %s 發：命中 %s（%s），退還 %s（%s）。\n\n", comma(rs.Shots), comma(all.Hits), pct(ratio(all.Hits, rs.Shots)),
		comma(rs.Refunds), pct(ratio(rs.Refunds, rs.Shots)))
	q := rs.RoundRTPs
	if len(q) > 0 {
		w("單局 RTP（四個座位合計）不在保證範圍內（§10）：%d 局裡最低 %s、第 10 百分位 %s、中位數 %s、第 90 百分位 %s、最高 %s。\n",
			len(q), pct(q[0]), pct(quantile(q, 0.1)), pct(quantile(q, 0.5)), pct(quantile(q, 0.9)), pct(q[len(q)-1]))
	}
	return []byte(b.String())
}

func (r *Report) totalHits() uint64 {
	var n uint64
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		n += r.Rounds.ByKind[k].Hits
	}
	return n
}

func verdict(sigma float64) string {
	if math.Abs(sigma) <= ToleranceSigma {
		return "在範圍內"
	}
	return "超出範圍"
}

func ratio(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// quantile 是排好序的 q 的最近秩分位數。
func quantile(q []float64, p float64) float64 {
	i := int(math.Ceil(p*float64(len(q)))) - 1
	return q[max(0, min(i, len(q)-1))]
}

// comma 加千分位。
func comma(n uint64) string {
	s := strconv.FormatUint(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func dec4(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

func pct(f float64) string { return dec4(f*100) + "%" }

// ratPct 寫成「分數（百分比）」。
func ratPct(x *big.Rat) string {
	f, _ := x.Float64()
	return x.RatString() + "（" + pct(f) + "）"
}

// ratDec 寫成「分數 = 小數」；分母是 1 時只寫整數。
func ratDec(x *big.Rat) string {
	f, _ := x.Float64()
	if x.IsInt() {
		return x.RatString()
	}
	return x.RatString() + " ≈ " + dec4(f)
}
