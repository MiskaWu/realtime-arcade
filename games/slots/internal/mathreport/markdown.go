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
	r.feature(w)
	r.cascade(w)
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
	variance := item{"變異數（總押注²）", func(v *Version) string {
		return v.Stats.Variance().RatString() + " ≈ " + v.Stats.Variance().FloatString(decimals)
	}}
	deviation := item{"標準差（總押注）", func(v *Version) string { return "≈ " + squareRoot(v.Stats.Variance()) }}
	hash := item{"版本雜湊", func(v *Version) string { return fmt.Sprintf("`%x`", v.Hash) }}
	if r.Versions[0].Feature == nil {
		w.line("理論 RTP 由解析式算出，窮舉走過全部停輪組合、每個都跑真正的判獎；兩者與宣告值精確相等，不相等就不會有這份報告。")
		if r.Versions[0].Cascade != nil {
			w.line("連消的掉落不抽亂數，窮舉的每一組停點都開到停，贏分含每一次掉落。")
		}
		w.line("")
		items := []item{
			{"宣告 RTP", func(v *Version) string { return fractionPercent(v.RTP) }},
			{"理論 RTP", func(v *Version) string { return fractionPercent(v.Analytic) }},
			{"窮舉 RTP", func(v *Version) string { return fractionPercent(v.Stats.RTP()) }},
		}
		if r.Versions[0].Cascade != nil {
			items = append(items,
				item{"其中基本局", func(v *Version) string {
					return fractionPercent(big.NewRat(v.Stats.Sum().Int64()-v.Stats.Later, v.Stats.Cycle*v.Stats.Units))
				}},
				item{"其中掉落後", func(v *Version) string {
					return fractionPercent(big.NewRat(v.Stats.Later, v.Stats.Cycle*v.Stats.Units))
				}},
			)
		}
		r.rows(w, "項目", append(items, []item{
			{"停輪組合數", func(v *Version) string { return comma(v.Stats.Cycle) }},
			{"Σ 贏分（線注）", func(v *Version) string { return group(v.Stats.Sum().String()) }},
			{"Σ 贏分²（線注²）", func(v *Version) string { return group(v.Stats.SumSquares().String()) }},
			{"命中頻率（贏分 > 0）", portion(func(win, _ int64) bool { return win > 0 })},
			{"贏分 ≥ 總押注", portion(func(win, units int64) bool { return win >= units })},
			{"0 < 贏分 < 總押注", portion(func(win, units int64) bool { return win > 0 && win < units })},
			variance, deviation,
			{"最大贏分", func(v *Version) string {
				win, n := v.Stats.Max()
				return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1), comma(n))
			}},
			hash,
		}...))
		return
	}
	if r.Versions[0].Stats.Banked {
		r.bankedSummary(w, variance, deviation, hash)
		return
	}
	name, _, _ := r.Versions[0].Feature.Describe()
	w.line("理論 RTP 是各機制解析式的和。窮舉走過全部停輪組合、每個都跑真正的判獎；%s只看基本局盤面，每組停點依盤面歸類，", name)
	w.line("再乘上%s在那一類的條件期望值與二階動差（複合和，engine.md §11 第 3 項）。兩者與宣告值精確相等，不相等就不會有這份報告。", name)
	w.line("命中頻率與「贏分 ≥ 總押注」把觸發的局整個算進去：觸發的局%s最少就贏到總押注，產生報告時檢查過。", name)
	w.line("")
	whole := func(rate func(s *Stats) *big.Rat) func(v *Version) string {
		return func(v *Version) string {
			p := rate(v.Stats)
			return comma(new(big.Int).Quo(new(big.Int).Mul(p.Num(), big.NewInt(v.Stats.Cycle)), p.Denom()).Int64()) + " = " + fractionPercent(p)
		}
	}
	r.rows(w, "項目", []item{
		{"宣告 RTP", func(v *Version) string { return fractionPercent(v.RTP) }},
		{"理論 RTP", func(v *Version) string { return fractionPercent(v.Analytic) }},
		{"窮舉與複合和 RTP", func(v *Version) string { return fractionPercent(v.Stats.RTP()) }},
		{"其中基本局", func(v *Version) string {
			return fractionPercent(new(big.Rat).SetFrac(v.Stats.Sum(), big.NewInt(v.Stats.Cycle*v.Stats.Units)))
		}},
		{"其中" + name, func(v *Version) string { return fractionPercent(v.FeatureShare()) }},
		{"停輪組合數", func(v *Version) string { return comma(v.Stats.Cycle) }},
		{"Σ 基本局贏分（線注）", func(v *Version) string { return group(v.Stats.Sum().String()) }},
		{"Σ 基本局贏分²（線注²）", func(v *Version) string { return group(v.Stats.SumSquares().String()) }},
		{"基本局命中（贏分 > 0）", portion(func(win, _ int64) bool { return win > 0 })},
		{"基本局贏分 ≥ 總押注", portion(func(win, units int64) bool { return win >= units })},
		{"觸發" + name, whole((*Stats).TriggerRate)},
		{"命中頻率（整局贏分 > 0）", whole((*Stats).HitRate)},
		{"整局贏分 ≥ 總押注", whole((*Stats).GeBetRate)},
		variance, deviation,
		{"最大基本局贏分", func(v *Version) string {
			win, n := v.Stats.Max()
			return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1), comma(n))
		}},
		maxWhole,
		hash,
	})
}

// maxWhole 是一局最多入帳（MaxWin）：有追加流程的款式都用這個列名，GM 調整上限的測試照列名讀（games/slots/internal/app 的 maxWinLineBets）。
var maxWhole = item{"最大整局贏分", func(v *Version) string {
	win := v.Stats.MaxWin()
	return fmt.Sprintf("%s 線注 = %s 總押注", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1))
}}

// bankedSummary 是存起來的追加流程（收集條）的摘要：RTP 與變異數是每局的回報，命中只算基本局，另列滿格的節奏與一局最多入帳。
func (r *Report) bankedSummary(w *writer, variance, deviation, hash item) {
	name, _, _ := r.Versions[0].Feature.Describe()
	w.line("理論 RTP 是各機制解析式的和。窮舉走過全部停輪組合、每個都跑真正的判獎，並數盤面上的收集符號；%s把這一局存入的值記下、滿格才付出，", name)
	w.line("所以這裡的 RTP、變異數是每局的**回報**（基本局贏分 + 這一局存入的值，engine.md §5.8）：回報只由這一局的停點決定、每局同分布；")
	w.line("入帳和%s的狀態有關，長期平均與回報相同（存量有界）。兩者與宣告值精確相等，不相等就不會有這份報告。", name)
	w.line("存入不是這一局的贏分，命中頻率與「贏分 ≥ 總押注」只算基本局。")
	w.line("「最大整局贏分」是一局最多入帳：基本局贏分加上滿格付出的上限（差一格就滿的存量加這一局存入），以線注為單位、假設存量都是用這一局的線注存的；換過線注時，一局最多入帳不超過它乘上最大線注。")
	w.line("")
	r.rows(w, "項目", []item{
		{"宣告 RTP", func(v *Version) string { return fractionPercent(v.RTP) }},
		{"理論 RTP", func(v *Version) string { return fractionPercent(v.Analytic) }},
		{"窮舉與複合和 RTP（每局回報）", func(v *Version) string { return fractionPercent(v.Stats.RTP()) }},
		{"其中基本局", func(v *Version) string {
			return fractionPercent(new(big.Rat).SetFrac(v.Stats.Sum(), big.NewInt(v.Stats.Cycle*v.Stats.Units)))
		}},
		{"其中" + name, func(v *Version) string { return fractionPercent(v.FeatureShare()) }},
		{"停輪組合數", func(v *Version) string { return comma(v.Stats.Cycle) }},
		{"Σ 基本局贏分（線注）", func(v *Version) string { return group(v.Stats.Sum().String()) }},
		{"Σ 基本局贏分²（線注²）", func(v *Version) string { return group(v.Stats.SumSquares().String()) }},
		{"基本局命中（贏分 > 0）", portion(func(win, _ int64) bool { return win > 0 })},
		{"基本局贏分 ≥ 總押注", portion(func(win, units int64) bool { return win >= units })},
		{"有收集符號的局", func(v *Version) string {
			p := v.Stats.TriggerRate()
			return comma(new(big.Int).Quo(new(big.Int).Mul(p.Num(), big.NewInt(v.Stats.Cycle)), p.Denom()).Int64()) + " = " + fractionPercent(p)
		}},
		{"每局滿格（長期）", func(v *Version) string { return "≈ 1/" + new(big.Rat).Inv(v.Fill).FloatString(decimals) }},
		variance, deviation, // 列名不變：營運統計照列名讀變異數（opsstats.Variances），這裡的值是回報的
		{"最大基本局贏分", func(v *Version) string {
			win, n := v.Stats.Max()
			return fmt.Sprintf("%s 線注 = %s 總押注；%s 個組合", comma(win), big.NewRat(win, v.Stats.Units).FloatString(1), comma(n))
		}},
		maxWhole, // 一局最多入帳：每類「最大基本局贏分 + 最多付出」，全程同線注
		hash,
	})
}

// feature 是追加流程每個類別的表：組合數、條件期望值（總押注），加上追加流程自己的欄（例如鎖定重轉的 E[L]）。
func (r *Report) feature(w *writer) {
	f := r.Versions[0].Feature
	if f == nil {
		return
	}
	if r.Versions[0].Stats.Banked {
		r.banked(w)
		return
	}
	name, columns, values := f.Describe()
	w.section("## " + name)
	w.line("每個類別：落在這一類的停輪組合數、追加贏分的條件期望值與上下限（總押注）。類別 0 是沒觸發。")
	for i := range r.Versions {
		v := &r.Versions[i]
		w.section("### " + v.ID)
		w.header(append([]string{"類別", "組合數", "E[追加贏分]", "最少", "最多"}, columns...))
		units := big.NewRat(v.Stats.Units, 1)
		for k, c := range v.Stats.Classes {
			if k == 0 || c.Count == 0 {
				continue
			}
			cells := []string{
				strconv.Itoa(k), comma(c.Count), new(big.Rat).Quo(c.Mean, units).FloatString(decimals + 2),
				big.NewRat(c.Low, v.Stats.Units).FloatString(1), big.NewRat(c.High, v.Stats.Units).FloatString(1),
			}
			for _, x := range values(k) {
				cells = append(cells, x.FloatString(decimals+2))
			}
			w.row(cells)
		}
	}
}

// banked 是存起來的追加流程的表：每個類別（收集符號數）的組合數、機率與存入的值，以及滿格的節奏（engine.md §13 第 3 項）。
func (r *Report) banked(w *writer) {
	name, _, _ := r.Versions[0].Feature.Describe()
	w.section("## " + name)
	w.line("每局盤面上的收集符號數：落在這一類的停輪組合數、機率與存入的值（總押注）。滿格的節奏由這個分布精確算出：")
	w.line("每次滿格後歸零，兩次滿格之間是獨立同分布的一輪，每局滿格的機率是一輪平均局數（含滿格那一局）的倒數；")
	w.line("每次滿格平均付出 = 每局平均存入 ÷ 每局滿格的機率（全程同線注）。")
	for i := range r.Versions {
		v := &r.Versions[i]
		w.section("### " + v.ID)
		units := big.NewRat(v.Stats.Units, 1)
		w.header([]string{"收集符號數", "組合數", "機率", "存入（總押注）"})
		for k, c := range v.Stats.Classes {
			if c.Count > 0 {
				w.row([]string{strconv.Itoa(k), comma(c.Count), fractionPercent(big.NewRat(c.Count, v.Stats.Cycle)), new(big.Rat).Quo(c.Mean, units).FloatString(decimals)})
			}
		}
		w.line("")
		w.line("每局滿格的機率（精確值）：")
		w.line("")
		w.line("```text")
		w.line("%s", v.Fill.RatString())
		w.line("```")
		w.line("")
		payout := new(big.Rat).Quo(v.Stored(), v.Fill)
		w.line("約每 %s 局滿一次；每次滿格平均付出 %s 總押注。", new(big.Rat).Inv(v.Fill).FloatString(decimals), payout.Quo(payout, units).FloatString(decimals))
		w.line("")
		w.header([]string{"滿格時的總格數", "比例"})
		for j, x := range v.AtFill {
			if x.Sign() > 0 {
				w.row([]string{strconv.Itoa(j), percent(x)})
			}
		}
	}
}

// cascade 是連消的掉落次數分布（engine.md §5.7、R-02）。
func (r *Report) cascade(w *writer) {
	if r.Versions[0].Cascade == nil {
		return
	}
	w.section("## 連消")
	w.line("每一組停點掉落幾次：停輪組合數。載入時的剪枝窮舉與上面每一組開到停的窮舉逐項相同，不相同就不會有這份報告。")
	w.line("「碰到上限」是掉到上限那一次還有贏分的組合（照樣付錢、不再消除）。")
	w.line("")
	most := 0
	for _, v := range r.Versions {
		most = max(most, len(v.Cascade.Drops))
	}
	items := make([]item, 0, most+2)
	for k := range most {
		items = append(items, item{strconv.Itoa(k) + " 次", func(v *Version) string {
			if k >= len(v.Cascade.Drops) {
				return "0"
			}
			return comma(v.Cascade.Drops[k]) + " = " + fractionPercent(big.NewRat(v.Cascade.Drops[k], v.Cascade.Combos))
		}})
	}
	items = append(items,
		item{"碰到上限", func(v *Version) string { return comma(v.Cascade.AtCap) }},
		item{"掉落後還有贏分的最大一局", func(v *Version) string {
			return fmt.Sprintf("%s 線注 = %s 總押注", comma(v.Cascade.MaxTotal), big.NewRat(v.Cascade.MaxTotal, v.Stats.Units).FloatString(1))
		}},
	)
	r.rows(w, "掉落次數", items)
}

func (r *Report) distribution(w *writer) {
	switch {
	case r.Versions[0].Feature == nil:
		w.section("## 贏分分布")
		w.line("停輪組合數。")
	case r.Versions[0].Stats.Banked:
		w.section("## 基本局贏分分布")
		w.line("停輪組合數，只算基本局；存入收集條的值不是這一局的贏分，不在這張表。")
	default:
		w.section("## 基本局贏分分布")
		w.line("停輪組合數，只算基本局；追加流程的贏分是隨機的，不在這張表。")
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
			most := big.NewRat(v.Stats.MaxWin(), v.Stats.Units)
			return mark(most.Cmp(lowMaxWin) <= 0, most.FloatString(1))
		}},
	})
}

func (r *Report) shares(w *writer) {
	w.section("## 各符號對 RTP 的貢獻")
	w.line("窮舉裡每一筆中獎的倍數歸給它的符號（路數的一筆是賠付 × 路數）。")
	if r.Versions[0].Cascade != nil {
		w.line("連消每一次掉落的中獎照乘過倍數的贏分算。")
	}
	w.line("")
	items := make([]item, 0, len(r.Title.Model.Symbols)+1)
	for i, s := range r.Title.Model.Symbols {
		items = append(items, item{s.ID, func(v *Version) string { return fractionPercent(v.Shares()[i]) }})
	}
	if f := r.Versions[0].Feature; f != nil {
		name, _, _ := f.Describe()
		items = append(items, item{name, func(v *Version) string { return fractionPercent(v.FeatureShare()) }})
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
	feature, banked := r.Versions[0].Feature != nil, r.Versions[0].Stats.Banked
	header := []string{"版本", "種子", "RTP", "命中頻率", "結果"}
	switch {
	case banked:
		w.line("存起來的追加流程：RTP 用每局回報（入帳的基本局贏分 + 存入的值），另核對收集符號數的總和（第五款規格 §9）。")
		w.line("")
		header = []string{"版本", "種子", "回報 RTP", "基本局命中", "有收集符號", "平均收集符號數", "結果"}
	case feature:
		header = []string{"版本", "種子", "RTP", "命中頻率", "觸發頻率", "結果"}
	}
	w.header(header)
	for i := range r.Versions {
		v := &r.Versions[i]
		for _, s := range v.Samples {
			result := "在範圍內"
			// 沒有追加流程的款式也檢查觸發與存入：連消的款式比對有子局的局數；其他款式窮舉的觸發頻率是 0，CheckTriggers 等於要求樣本裡沒有帶面額、子局或存入的局。
			if rtp, hit := s.Check(v.Stats); !rtp || !hit || !s.CheckTriggers(v.Stats) || !s.CheckCollected(v.Stats) {
				result = "超出範圍"
			}
			returned, _ := s.Returned(v.Stats)
			cells := []string{v.ID, "`" + s.Seed + "`", percent(returned.Quo(returned, big.NewRat(s.Spins*v.Stats.Units, 1))), percent(big.NewRat(s.Hits, s.Spins))}
			if feature {
				cells = append(cells, percent(big.NewRat(s.Triggers, s.Spins)))
			}
			if banked {
				drops := new(big.Rat)
				for k, n := range s.Collected {
					drops.Add(drops, big.NewRat(int64(k)*n, 1))
				}
				cells = append(cells, drops.Quo(drops, big.NewRat(s.Spins, 1)).FloatString(decimals))
			}
			w.row(append(cells, result))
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
