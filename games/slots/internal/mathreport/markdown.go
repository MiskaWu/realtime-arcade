package mathreport

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// FileName 是報告在款式目錄裡的檔名。
const FileName = "math-report.md"

// 低波動的門檻（neon-orchard §9）。業界沒有通用的定義，這是本專案自己的。
var (
	lowVariance = big.NewRat(16, 1) // 總押注²；標準差 4 總押注
	lowHitRate  = big.NewRat(3, 10)
	lowMaxWin   = big.NewRat(500, 1) // 總押注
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
	r.shares(w)
	r.combos(w)
	r.monteCarlo(w)
	return []byte(w.String())
}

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
			return v.Stats.Variance().RatString() + " ≈ " + v.Stats.Variance().FloatString(decimals)
		}},
		{"標準差（總押注）", func(v *Version) string { return "≈ " + squareRoot(v.Stats.Variance()) }},
		{"最大贏分", func(v *Version) string {
			win, n := v.Stats.Max()
			return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1), comma(n))
		}},
		{"版本雜湊", func(v *Version) string { return fmt.Sprintf("`%x`", v.Hash) }},
	})
}

func (r *Report) distribution(w *writer) {
	w.section("## 贏分分布")
	w.line("停輪組合數。")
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
	mark := func(ok bool, value string) string {
		if ok {
			return value + "，符合"
		}
		return value + "，不符合"
	}
	r.rows(w, "條件", []item{
		{"變異數 ≤ " + lowVariance.RatString() + " 總押注²", func(v *Version) string {
			return mark(v.Stats.Variance().Cmp(lowVariance) <= 0, v.Stats.Variance().FloatString(decimals))
		}},
		{"命中頻率 ≥ " + lowHitRate.RatString(), func(v *Version) string {
			return mark(v.Stats.HitRate().Cmp(lowHitRate) >= 0, percent(v.Stats.HitRate()))
		}},
		{"最大贏分 ≤ " + lowMaxWin.RatString() + " 總押注", func(v *Version) string {
			win, _ := v.Stats.Max()
			most := big.NewRat(win, v.Stats.Units)
			return mark(most.Cmp(lowMaxWin) <= 0, most.FloatString(1))
		}},
	})
}

func (r *Report) shares(w *writer) {
	w.section("## 各符號對 RTP 的貢獻")
	w.line("窮舉裡每一筆中獎的倍數歸給它的符號（路數的一筆是賠付 × 路數）。")
	w.line("")
	items := make([]item, 0, len(r.Title.Model.Symbols))
	for i, s := range r.Title.Model.Symbols {
		items = append(items, item{s.ID, func(v *Version) string { return fractionPercent(v.Shares()[i]) }})
	}
	r.rows(w, "符號", items)
}

// combos 只在判獎機制有賠付組合表時寫（固定線）；路數的各符號貢獻已在上一節。
func (r *Report) combos(w *writer) {
	if len(r.Versions[0].Combos) == 0 {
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
	w.line("以真實的開獎路徑（含拒絕取樣）每個種子跑 %s 局，核對開獎與數學模型一致；RTP 的證明是上面的精確值，不是這裡。", comma(r.spins()))
	if r.spins() > MinSpins {
		w.line("局數是讓 RTP 的容許半寬不超過 2 個百分點的最小 10 的次方（變異數越大要越多局，engine.md §7）。")
	}
	w.line("容許範圍是 5 個標準差。測試每次另外跑一個隨機種子，不列在這裡。")
	w.line("")
	w.header([]string{"版本", "種子", "RTP", "命中頻率", "結果"})
	for i := range r.Versions {
		v := &r.Versions[i]
		for _, s := range v.Samples {
			result := "在範圍內"
			if rtp, hit := s.Check(v.Stats); !rtp || !hit {
				result = "超出範圍"
			}
			w.row([]string{v.ID, "`" + s.Seed + "`", percent(big.NewRat(s.Won, s.Spins*v.Stats.Units)), percent(big.NewRat(s.Hits, s.Spins)), result})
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

// spins 是每個種子的局數：各版本取最多的那個（同一款的變異數相近，通常相同）。
func (r *Report) spins() int64 {
	var n int64
	for i := range r.Versions {
		for _, s := range r.Versions[i].Samples {
			n = max(n, s.Spins)
		}
	}
	return n
}
