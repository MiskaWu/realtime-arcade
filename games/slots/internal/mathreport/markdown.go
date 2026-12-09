package mathreport

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// FileName 是報告在款式目錄裡的檔名。
const FileName = "math-report.md"

// 低波動（neon-orchard §9）與高波動（neon-quarry §9）的門檻。業界沒有通用的定義，這是本專案自己的。
var (
	lowVariance = big.NewRat(16, 1) // 總押注²；標準差 4 總押注
	lowHitRate  = big.NewRat(3, 10)
	lowMaxWin   = big.NewRat(500, 1) // 總押注

	highVariance   = big.NewRat(36, 1) // 總押注²；標準差 6 總押注
	highShare      = big.NewRat(3, 10) // 追加流程付的加免費遊戲占 RTP 的比例
	highRateLow    = big.NewRat(1, 300)
	highRateHigh   = big.NewRat(1, 100)
	highPerTrigger = big.NewRat(50, 1) // 總押注
)

// Markdown 是報告的內容。只由款式資料與程式決定，逐位元組可重現。
func (r *Report) Markdown() []byte {
	w := &writer{}
	t := r.Title
	w.line("# %s（%s）數學報告", t.Model.Name, t.Model.ID)
	w.line("")
	w.line("參照 GLI-19 v4.0，未經認證。")
	w.line("")
	w.line("由 `go run ./games/slots/cmd/mathreport` 產生，不要手改；款式資料或判獎改了而沒有重新產生，`TestReportsUpToDate` 會失敗。")
	w.line("分數是精確值，小數與百分比四捨五入到小數第 4 位。總押注是線注的 %d 倍；以總押注為單位的數字與線注大小無關。", r.Versions[0].Stats.Units)
	r.summary(w)
	r.distribution(w)
	r.volatility(w)
	r.highVolatility(w)
	r.shares(w)
	r.combos(w)
	r.monteCarlo(w)
	return []byte(w.String())
}

// hasFree 回答這一款有沒有免費遊戲；同一款的每個版本都一樣。
func (r *Report) hasFree() bool { return r.Versions[0].Free != nil }

// rows 是一張「一列一個項目、一欄一個版本」的表。
func (r *Report) rows(w *writer, corner string, items []item) {
	header := append(make([]string, 0, 1+len(r.Versions)), corner)
	for _, v := range r.Versions {
		name := v.ID
		if v.Version == r.Title.Default {
			name += "（預設）"
		}
		header = append(header, name)
	}
	w.header(header)
	for _, it := range items {
		cells := append(make([]string, 0, 1+len(r.Versions)), it.name)
		for i := range r.Versions {
			cells = append(cells, it.value(&r.Versions[i]))
		}
		w.row(cells)
	}
}

type item struct {
	name  string
	value func(v *Version) string
}

// portion 是「組合數 = 既約分數（百分比）」。
func portion(match func(win, units int64) bool) func(v *Version) string {
	return func(v *Version) string {
		n := v.Stats.Count(func(win int64) bool { return match(win, v.Stats.Units) })
		return comma(n) + " = " + fractionPercent(big.NewRat(n, v.Stats.Cycle))
	}
}

func (r *Report) summary(w *writer) {
	w.section("## 摘要")
	w.line("理論 RTP 由解析式算出，窮舉走過全部停輪組合、每個都跑真正的判獎；兩者與宣告值精確相等，不相等就不會有這份報告。")
	if r.hasFree() {
		r.freeSummary(w)
		return
	}
	w.line("")
	r.rows(w, "項目", []item{
		{"宣告 RTP", func(v *Version) string { return fractionPercent(v.RTP) }},
		{"理論 RTP", func(v *Version) string { return fractionPercent(v.Analytic) }},
		{"窮舉 RTP", func(v *Version) string { return fractionPercent(v.Stats.RTP()) }},
		{"停輪組合數", func(v *Version) string { return comma(v.Stats.Cycle) }},
		{"Σ 贏分（線注）", func(v *Version) string { return group(v.Stats.Sum().String()) }},
		{"Σ 贏分²（線注²）", func(v *Version) string { return group(v.Stats.SumSquares().String()) }},
		{"命中頻率（贏分 > 0）", portion(func(win, _ int64) bool { return win > 0 })},
		{"贏分 ≥ 總押注", portion(func(win, units int64) bool { return win >= units })},
		{"0 < 贏分 < 總押注", portion(func(win, units int64) bool { return win > 0 && win < units })},
		{"變異數（總押注²）", func(v *Version) string {
			return v.Variance().RatString() + " ≈ " + v.Variance().FloatString(decimals)
		}},
		{"標準差（總押注）", func(v *Version) string { return "≈ " + squareRoot(v.Variance()) }},
		{"最大贏分", func(v *Version) string {
			win, n := v.Stats.Max()
			return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1), comma(n))
		}},
		{"版本雜湊", func(v *Version) string { return fmt.Sprintf("`%x`", v.Hash) }},
	})
}

// freeSummary 是有免費遊戲時的摘要（neon-quarry §8 的項目）。b = 基本局贏分（含 scatter），N = 轉數，y = 免費一轉的贏分（乘倍數前），單位都是線注。
func (r *Report) freeSummary(w *writer) {
	w.line("有免費遊戲：基本局與免費輪帶各自走過全部停輪組合，免費遊戲以「每一轉彼此獨立、也與基本局獨立」合成（engine.md §10 第 3 項）；變異數用複合和的公式。")
	w.line("b = 基本局贏分（含 scatter），N = 給幾轉，y = 免費一轉的贏分（乘倍數前），單位都是線注；Σ 對全部停輪組合加總。")
	w.line("命中頻率與「贏分 ≥ 總押注」只看基本局就決定：觸發的局在基本局就已經贏到總押注（產生報告時檢查）。")
	w.line("")
	sum := func(f func(v *Version) *big.Int) func(v *Version) string {
		return func(v *Version) string { return group(f(v).String()) }
	}
	r.rows(w, "項目", []item{
		{"宣告 RTP", func(v *Version) string { return fractionPercent(v.RTP) }},
		{"理論 RTP", func(v *Version) string { return fractionPercent(v.Analytic) }},
		{"窮舉 RTP", func(v *Version) string { return fractionPercent(v.ExhaustiveRTP()) }},
		{"　判獎機制（基本局）", func(v *Version) string { return fractionPercent(v.Evaluated()) }},
		{"　scatter", func(v *Version) string { return fractionPercent(v.Scatter()) }},
		{"　免費遊戲", func(v *Version) string { return fractionPercent(v.FreeGames()) }},
		{"免費一轉（乘倍數前，總押注）", func(v *Version) string { return fractionPercent(v.Free.RTP()) }},
		{"免費遊戲的倍數", func(v *Version) string { return strconv.FormatInt(v.Multiplier, 10) }},
		{"基本局停輪組合數", func(v *Version) string { return comma(v.Stats.Cycle) }},
		{"免費輪帶停輪組合數", func(v *Version) string { return comma(v.Free.Cycle) }},
		{"Σb", sum(func(v *Version) *big.Int { return v.Stats.Sum() })},
		{"Σb²", sum(func(v *Version) *big.Int { return v.Stats.SumSquares() })},
		{"Σb·N", sum(func(v *Version) *big.Int { _, _, x := v.Stats.Awards(); return x })},
		{"ΣN", sum(func(v *Version) *big.Int { x, _, _ := v.Stats.Awards(); return x })},
		{"ΣN²", sum(func(v *Version) *big.Int { _, x, _ := v.Stats.Awards(); return x })},
		{"Σy", sum(func(v *Version) *big.Int { return v.Free.Sum() })},
		{"Σy²", sum(func(v *Version) *big.Int { return v.Free.SumSquares() })},
		{"命中頻率（贏分 > 0）", portion(func(win, _ int64) bool { return win > 0 })},
		{"贏分 ≥ 總押注", portion(func(win, units int64) bool { return win >= units })},
		{"0 < 贏分 < 總押注", portion(func(win, units int64) bool { return win > 0 && win < units })},
		{"觸發頻率", func(v *Version) string {
			return fractionPercent(v.TriggerRate()) + "，約 1/" + inverse(v.TriggerRate())
		}},
		{"每次觸發的平均贏分（scatter 加免費遊戲，總押注）", func(v *Version) string {
			return v.PerTrigger().RatString() + " ≈ " + v.PerTrigger().FloatString(decimals)
		}},
		{"變異數（總押注²）", func(v *Version) string {
			return v.Variance().RatString() + " ≈ " + v.Variance().FloatString(decimals)
		}},
		{"標準差（總押注）", func(v *Version) string { return "≈ " + squareRoot(v.Variance()) }},
		{"基本局最大", func(v *Version) string { return most(v.Stats) }},
		{"免費一轉最大（乘倍數前）", func(v *Version) string { return most(v.Free) }},
		{"一局理論最大", func(v *Version) string {
			return fmt.Sprintf("%s 線注 = %s 總押注", comma(v.MaxWin()), big.NewRat(v.MaxWin(), v.Stats.Units).FloatString(1))
		}},
		{"版本雜湊", func(v *Version) string { return fmt.Sprintf("`%x`", v.Hash) }},
	})
}

// most 是「最大贏分 線注 = 總押注；組合數」。
func most(s *Stats) string {
	win, n := s.Max()
	return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, s.Units).FloatString(1), comma(n))
}

// inverse 是 1/r 取小數一位。
func inverse(r *big.Rat) string { return new(big.Rat).Inv(r).FloatString(1) }

func (r *Report) distribution(w *writer) {
	if r.hasFree() {
		w.section("## 基本局贏分分布")
		w.line("不含免費遊戲；停輪組合數。")
	} else {
		w.section("## 贏分分布")
		w.line("停輪組合數。")
	}
	w.line("")
	items := make([]item, 0, len(r.Versions[0].Stats.Buckets()))
	for i, b := range r.Versions[0].Stats.Buckets() {
		items = append(items, item{b.Label, func(v *Version) string { return comma(v.Stats.Buckets()[i].Count) }})
	}
	r.rows(w, "贏分（總押注）", items)
}

func (r *Report) volatility(w *writer) {
	w.section("## 低波動的檢查")
	w.line("三個條件都成立才算低波動，以精確值比較。")
	w.line("")
	r.rows(w, "條件", []item{
		{"變異數 ≤ " + lowVariance.RatString() + " 總押注²", func(v *Version) string {
			return mark(v.Variance().Cmp(lowVariance) <= 0, v.Variance().FloatString(decimals))
		}},
		{"命中頻率 ≥ " + lowHitRate.RatString(), func(v *Version) string {
			return mark(v.HitRate().Cmp(lowHitRate) >= 0, percent(v.HitRate()))
		}},
		{"最大贏分 ≤ " + lowMaxWin.RatString() + " 總押注", func(v *Version) string {
			most := big.NewRat(v.MaxWin(), v.Stats.Units)
			return mark(most.Cmp(lowMaxWin) <= 0, most.FloatString(1))
		}},
	})
}

// highVolatility 只在有免費遊戲的款式出現：後三個條件講的都是免費遊戲。
func (r *Report) highVolatility(w *writer) {
	if !r.hasFree() {
		return
	}
	w.section("## 高波動的檢查")
	w.line("四個條件都成立才算高波動，以精確值比較。")
	w.line("")
	r.rows(w, "條件", []item{
		{"變異數 ≥ " + highVariance.RatString() + " 總押注²", func(v *Version) string {
			return mark(v.Variance().Cmp(highVariance) >= 0, v.Variance().FloatString(decimals))
		}},
		{"scatter 與免費遊戲占 RTP ≥ " + percent(highShare), func(v *Version) string {
			share := new(big.Rat).Add(v.Scatter(), v.FreeGames())
			share.Quo(share, v.ExhaustiveRTP())
			return mark(share.Cmp(highShare) >= 0, percent(share))
		}},
		{"觸發頻率在 " + highRateLow.RatString() + " 與 " + highRateHigh.RatString() + " 之間", func(v *Version) string {
			rate := v.TriggerRate()
			return mark(rate.Cmp(highRateLow) >= 0 && rate.Cmp(highRateHigh) <= 0, "1/"+inverse(rate))
		}},
		{"每次觸發的平均贏分 ≥ " + highPerTrigger.RatString() + " 總押注", func(v *Version) string {
			return mark(v.PerTrigger().Cmp(highPerTrigger) >= 0, v.PerTrigger().FloatString(2))
		}},
	})
}

func mark(ok bool, value string) string {
	if ok {
		return value + "，符合"
	}
	return value + "，不符合"
}

func (r *Report) shares(w *writer) {
	w.section("## 各符號對 RTP 的貢獻")
	if !r.hasFree() {
		w.line("窮舉裡每一筆線贏分歸給付錢的符號。")
		w.line("")
	} else {
		w.line("基本局窮舉裡的每一筆贏分（路數與 scatter）歸給付錢的符號；免費遊戲另列一列。各列加總等於 RTP。")
		w.line("")
	}
	items := make([]item, 0, len(r.Title.Model.Symbols)+1)
	for i, s := range r.Title.Model.Symbols {
		items = append(items, item{s.ID, func(v *Version) string { return fractionPercent(v.Shares()[i]) }})
	}
	if !r.hasFree() {
		r.rows(w, "符號", items)
		return
	}
	r.rows(w, "符號", append(items, item{"免費遊戲", func(v *Version) string { return fractionPercent(v.FreeGames()) }}))
	w.section("## 免費一轉各符號的貢獻")
	w.line("免費輪帶窮舉裡的每一筆贏分歸給付錢的符號；乘倍數前、每單位總押注。各列加總等於免費一轉的期望值。")
	w.line("")
	free := make([]item, 0, len(r.Title.Model.Symbols))
	for i, s := range r.Title.Model.Symbols {
		free = append(free, item{s.ID, func(v *Version) string { return fractionPercent(v.Free.Shares()[i]) }})
	}
	r.rows(w, "符號", free)
}

func (r *Report) combos(w *writer) {
	if r.Versions[0].Combos == nil { // 只有線的判獎機制有單線的組合表
		return
	}
	w.section("## 賠付組合表")
	w.line("單一條線。組合數是贏分由該符號、該連線數決定的停輪組合；貢獻 = 組合數 × 倍數；貢獻的合計除以停輪組合數就是理論 RTP。")
	w.line("窮舉裡每一格付錢的筆數都等於組合數 × 線數。")
	t := r.Title.Model
	for i := range r.Versions {
		v := &r.Versions[i]
		w.section("### " + v.ID)
		w.header([]string{"符號", "連線數", "倍數", "組合數", "貢獻"})
		var ways, total int64
		for _, c := range v.Combos {
			n := int64(c.Ways)
			w.row([]string{t.Symbols[c.Symbol].ID, strconv.Itoa(c.Count), comma(c.Pay), comma(n), comma(n * c.Pay)})
			ways += n
			total += n * c.Pay
		}
		w.row([]string{"合計", "", "", comma(ways), comma(total)})
		w.line("")
		w.line("理論 RTP = %s / %s = %s。", comma(total), comma(v.Stats.Cycle), v.Analytic.RatString())
	}
}

func (r *Report) monteCarlo(w *writer) {
	w.section("## 蒙地卡羅")
	w.line("以真實的開獎路徑（含拒絕取樣）每個種子跑 %s 局，核對開獎與數學模型一致；RTP 的證明是上面的精確值，不是這裡。", comma(r.Versions[0].Spins))
	w.line("容許範圍是 5 個標準差。測試每次另外跑一個隨機種子，不列在這裡。")
	if r.hasFree() {
		w.line("局數是讓 RTP 的容許半寬不超過 2 個百分點的最小 10 的次方；觸發頻率另外檢查，免費遊戲的開獎路徑寫錯時，RTP 在高變異數下不夠敏感。")
	}
	w.line("")
	header := []string{"版本", "種子", "RTP", "命中頻率", "結果"}
	if r.hasFree() {
		header = []string{"版本", "種子", "局數", "RTP", "命中頻率", "觸發頻率", "結果"}
	}
	w.header(header)
	for i := range r.Versions {
		v := &r.Versions[i]
		for _, s := range v.Samples {
			result := "在範圍內"
			if rtp, hit, trigger := s.Check(v.Model()); !rtp || !hit || !trigger {
				result = "超出範圍"
			}
			rtp, hit := percent(big.NewRat(s.Won, s.Spins*v.Stats.Units)), percent(big.NewRat(s.Hits, s.Spins))
			if !r.hasFree() {
				w.row([]string{v.ID, "`" + s.Seed + "`", rtp, hit, result})
				continue
			}
			w.row([]string{v.ID, "`" + s.Seed + "`", comma(s.Spins), rtp, hit, "1/" + inverse(big.NewRat(max(s.Triggers, 1), s.Spins)), result})
		}
	}
}

// writer 組 Markdown。
type writer struct {
	strings.Builder
}

func (w *writer) line(format string, args ...any) { fmt.Fprintf(&w.Builder, format+"\n", args...) }

func (w *writer) section(title string) { w.line("\n%s\n", title) }

func (w *writer) row(cells []string) { w.line("| %s |", strings.Join(cells, " | ")) }

func (w *writer) header(cells []string) {
	w.row(cells)
	w.line("|---%s|", strings.Repeat("|--:", len(cells)-1))
}

const decimals = 4

func percent(r *big.Rat) string {
	return new(big.Rat).Mul(r, big.NewRat(100, 1)).FloatString(decimals) + "%"
}

func fractionPercent(r *big.Rat) string { return r.RatString() + "（" + percent(r) + "）" }

// squareRoot 以整數平方根取小數，不用浮點數，換機器結果也一樣。
func squareRoot(r *big.Rat) string {
	const digits = decimals + 2
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(digits), nil)
	n := new(big.Int).Mul(r.Num(), new(big.Int).Mul(scale, scale))
	n.Sqrt(n.Quo(n, r.Denom()))
	return new(big.Rat).SetFrac(n, scale).FloatString(decimals)
}

// comma 把數字寫成有千分位的樣子；這裡的數字都不是負的。
func comma(n int64) string { return group(strconv.FormatInt(n, 10)) }

func group(s string) string {
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
