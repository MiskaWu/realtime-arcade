package backoffice

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 頁面資料：把 View 轉成樣板直接用的字串，樣板裡不做計算。
// 版面是「三款並排」（擁有者 2026-12-10 拍板）：頁首大標、各款對照表、逐次演練的 RTP 帳目。

// DemoNotice 是示範模式（資料來自契約替身）頁首的標示；正式模式不出現。
const DemoNotice = "示範資料：以下數字由契約替身產生，不是實際營運數字"

type pageData struct {
	Base      string
	Demo      string // 示範模式的標示；空字串是正式模式
	Generated string
	Range     RangeKey
	Tabs      []tabData
	Games     []gameData
	Z         string
	MinN      string
	Summary   string
	RangeNote string
	Notice    string
	Deployed  string // 預備環境用本次部署的版本時，說明只顯示這一版上的演練
	Alert     alertData
	CmpTitle  string
	CmpGames  []navData    // 對照表的欄（寬螢幕）與清單（窄螢幕）
	Cmp       []cmpRowData // 對照表的列
}

type navData struct {
	ID, Name string
	Href     string     // 窄螢幕清單的連結：有超出時連到那次演練，否則連到這款的帳目
	Parts    []partData // 這款的 RTP 判定，或不能顯示的原因
}

type tabData struct {
	Href    string
	Label   string
	Current bool
}

// alertData 是頁首的大標：有沒有 RTP 超出容許帶；有超出時 Href 指到第一列超出的。
type alertData struct {
	Text, Tone, Href string
}

// partData 是一段帶色調的短句，例如「1 組超出」。
type partData struct {
	Text, Tone string
}

type cmpRowData struct {
	Label string
	Cells []cmpCellData
}

// cmpCellData 是對照表的一格：可點開來源的數字（Metric），或一串短句（Parts）。
type cmpCellData struct {
	Metric *metricData
	Unit   string
	Parts  []partData
}

type gameData struct {
	ID         string
	Name       string
	OK         bool
	StatusText string
	StatusTone string // ok、muted、warn、danger
	Reason     string
	Detail     string // 狀態的內部名稱與原因，放小字
	Complete   string
	Memory     bool // 統計只在伺服器記憶體裡：資料完整時刻那句後面寫明重啟後從零重算（SPEC §4）
	From, To   string
	Drills     []drillData
	TotHead    string
	Totals     []statData // 這段時間各次演練的加總；窄螢幕放在帳目開頭，寬螢幕由對照表顯示

	short    string // 對照表裡的一句原因
	paused   bool
	verdict  verdictCounts
	outDrill string // 第一次有超出的演練的錨點
}

type drillData struct {
	ID     string
	Anchor string // 錨點；頁首大標「看是哪一列」連到有超出的那次演練
	Game   string
	Stats  []statData
	Rows   []rtpRowData
}

type statData struct {
	Label  string
	Unit   string
	Metric metricData
}

type rtpRowData struct {
	ID       string // 錨點，頁首大標「看是哪一列」連到這裡
	Combo    string
	Bet      string
	Version  string
	Out      bool
	ByReturn bool // 實際 RTP 以回報計（遊戲帶了回報總額），在實際值旁註明
	Actual   metricData
	Theo     metricData
	Band     string
	Verdict  string
	Tone     string
	Note     string // 判定的白話說明
	Wager    metricData
	Bar      *barData // 沒有實際值（無資料）時是 nil，不畫
}

// barData 是容許帶長條的位置（百分比字串）。CSP 不准內嵌樣式，所以畫成 SVG 的屬性。
type barData struct {
	Aria     string
	ShowBand bool
	Dashed   bool // 樣本不足：帶僅供參考，畫虛線框
	BandX    string
	BandW    string
	ShowTheo bool
	TheoX    string
	DotX     string
	Tone     string
}

// metricData 是一個可以點開看來源的數字（F1），來源裡寫明對象是模擬族群（F3）。
type metricData struct {
	Label   string // 給讀屏念的欄名
	Value   string
	Sources []sourceLine
	Formula string
	Query   string // 後台送出的查詢（protojson）
	Who     string
}

type sourceLine struct {
	Field       string
	Kind        string
	Description string
	Query       string
	Report      string
}

var rangeLabels = map[RangeKey]string{Range24h: "近 24 小時", Range7d: "近 7 天", RangeAll: "開放以來"}

// statusTexts：膠囊（短）、色調、白話主句、小字（內部名稱與原因）、對照表裡的一句。色調是 warn 的算「暫停顯示」。
var statusTexts = map[GameStatus][5]string{
	StatusClosed:          {"檢查中", "muted", "這款遊戲還在檢查，暫不公開。", "狀態：尚未開放。要先證明演練 bot 和真人不會進同一個房間，才會打開這款的公開頁。", "還在檢查，暫不公開"},
	StatusVersionMismatch: {"暫停顯示", "warn", "這款遊戲和後台的資料格式對不上，先不顯示。", "狀態：介面版本不符，等兩邊對齊。", "暫停：格式對不上"},
	StatusRegressed:       {"暫停顯示", "warn", "這款遊戲回報的資料比之前少了，先不顯示，等人工確認。", "狀態：界線倒退（「資料完整到哪裡」比之前還早）。", "暫停：資料比上次少"},
	StatusConfigError:     {"暫停顯示", "warn", "後台對這款遊戲的設定和資料對不上，先不顯示。", "狀態：設定錯誤（上線日的設定和資料不符）。", "暫停：設定對不上"},
	StatusUnavailable:     {"暫停顯示", "warn", "這次更新沒拿到完整的資料，為了不顯示錯的數字先隱藏，下次更新會再試。", "狀態：暫時無法判斷。", "暫停：這次沒拿到完整資料"},
	StatusNotYet:          {"等待資料", "muted", "開放之後還沒有已經結算完、不會再變的資料。", "狀態：尚無已完成的資料。", "還沒有完成的資料"},
}

// verdictCounts 數各種判定。
type verdictCounts struct{ in, out, few, none, missing int }

func (c *verdictCounts) add(v string) {
	switch v {
	case "在帶內":
		c.in++
	case "超出":
		c.out++
	case "樣本不足":
		c.few++
	case "無資料":
		c.missing++
	default:
		c.none++
	}
}

func (c *verdictCounts) merge(o verdictCounts) {
	c.in, c.out, c.few, c.none, c.missing = c.in+o.in, c.out+o.out, c.few+o.few, c.none+o.none, c.missing+o.missing
}

func (c verdictCounts) total() int { return c.in + c.out + c.few + c.none + c.missing }

// line 把判定寫成一句：「1 組在容許帶內、1 組超出」，零的不寫。
func (c verdictCounts) line() string {
	ks := c.kinds("在容許帶內")
	parts := make([]string, 0, len(ks))
	for _, p := range ks {
		parts = append(parts, p.Text)
	}
	return strings.Join(parts, "、")
}

// parts 是對照表用的短寫法，每段帶判定的色調；段與段之間的頓號接在前一段後面。
func (c verdictCounts) parts() []partData {
	ps := c.kinds("在帶內")
	for i := range len(ps) - 1 {
		ps[i].Text += "、"
	}
	return ps
}

func (c verdictCounts) kinds(inside string) []partData {
	var out []partData
	for _, p := range []struct {
		n          int
		text, tone string
	}{{c.in, inside, "ok"}, {c.out, "超出", "danger"}, {c.few, "樣本不足", "neutral"}, {c.none, "沒有容許帶", "neutral"}, {c.missing, "無資料", "neutral"}} {
		if p.n > 0 {
			out = append(out, partData{Text: fmt.Sprintf("%d 組%s", p.n, p.text), Tone: p.tone})
		}
	}
	return out
}

var kindLabels = map[opsv1.SourceKind]string{
	opsv1.SourceKind_SOURCE_KIND_STORE_QUERY:   "遊戲資料庫的查詢",
	opsv1.SourceKind_SOURCE_KIND_LEDGER_QUERY:  "帳本的查詢",
	opsv1.SourceKind_SOURCE_KIND_CLIENT_REPORT: "用戶端回報",
	opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE: "伺服器取樣",
	opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED:  "未提供",
}

// cmpTitles：對照表的標題用中文數字寫款數，超過十款寫「各款」。
var cmpTitles = []string{"", "一", "兩", "三", "四", "五", "六", "七", "八", "九", "十"}

func formatTime(ms int64) string {
	return time.UnixMilli(ms).In(taipei).Format("2006-01-02 15:04")
}

// formatInt 加千分位；負數用減號（U+2212）。
func formatInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "−" + b.String()
	}
	return b.String()
}

func formatPct(x float64) string { return fmt.Sprintf("%.2f%%", x*100) }

func buildPage(v *View, rk RangeKey, base string) pageData {
	p := pageData{
		Base: base, Generated: v.GeneratedAt.In(taipei).Format("2006-01-02 15:04:05"), Range: rk,
		Z: fmt.Sprint(zScore), MinN: formatInt(int64(minEffectiveSamples)),
		Notice: PointsOnlyNotice,
	}
	if v.Demo {
		p.Demo = DemoNotice
	}
	if v.DeployedBuild != "" {
		p.Deployed = fmt.Sprintf("只顯示整次都跑在目前部署版本（%s）上的演練；每次部署新版本，就從新版本的演練重新累計。", v.DeployedBuild)
	}
	for _, k := range Ranges {
		p.Tabs = append(p.Tabs, tabData{Href: base + "?range=" + string(k), Label: rangeLabels[k], Current: k == rk})
	}
	if rk == RangeAll {
		p.RangeNote = "「開放以來」最多只往回算 366 天。"
	}
	var all verdictCounts
	var open, out, paused []string
	firstOut := ""
	for _, g := range v.Games {
		gd := buildGameData(g, rk)
		p.Games = append(p.Games, gd)
		nav := navData{ID: g.ID, Name: gd.Name, Parts: gd.cmpParts(), Href: "#g-" + g.ID}
		if gd.outDrill != "" {
			nav.Href = "#" + gd.outDrill
		}
		p.CmpGames = append(p.CmpGames, nav)
		if gd.OK {
			open = append(open, gd.Name)
			all.merge(gd.verdict)
		}
		if gd.paused {
			paused = append(paused, gd.Name)
		}
		if gd.outDrill != "" {
			out = append(out, gd.Name)
			if firstOut == "" {
				firstOut = gd.outDrill
			}
		}
	}
	switch {
	case len(open) == 0:
		p.Summary = "目前沒有公開中的遊戲。"
	case all.total() == 0:
		p.Summary = fmt.Sprintf("%d 款遊戲公開中；這段時間還沒有可以比對的 RTP。", len(open))
	default:
		p.Summary = fmt.Sprintf("%d 款遊戲公開中；這段時間 %d 組 RTP 裡，%s。", len(open), all.total(), all.line())
	}
	p.Alert = alertOf(out, paused, open, firstOut, all.total()-all.missing) // 無資料的列沒有實際值，不算比對過，大標不說「沒有超出」
	if p.Demo != "" {
		p.Alert.Text = "示範：" + p.Alert.Text // 全頁最大的字，單獨截圖轉傳時也要看得出是示範
	}
	p.CmpTitle = "各款對照"
	if n := len(v.Games); n > 0 && n < len(cmpTitles) {
		p.CmpTitle = cmpTitles[n] + "款對照"
	}
	p.Cmp = buildCmp(p.Games, p.CmpGames)
	return p
}

// alertOf 是頁首大標：有超出就點名；沒有超出但有暫停的，說誰暫停、其餘沒有超出；都沒有就說沒有超出。
func alertOf(out, paused, open []string, firstOut string, rows int) alertData {
	switch {
	case len(out) > 0:
		return alertData{Text: strings.Join(out, "、") + "有 RTP 超出容許帶", Tone: "danger", Href: "#" + firstOut}
	case len(paused) > 0:
		rest := "其他沒有可以比對的"
		if len(open) > 0 {
			rest = strings.Join(open, "、") + "沒有超出"
		}
		return alertData{Text: strings.Join(paused, "、") + "暫停顯示；" + rest, Tone: "neutral"}
	case rows == 0:
		return alertData{Text: "這段時間還沒有可以比對的 RTP", Tone: "neutral"}
	default:
		return alertData{Text: "這段時間沒有 RTP 超出容許帶", Tone: "ok"}
	}
}

// cmpParts 是對照表「RTP 判定」那一格：判定的計數，或不能顯示的原因。
func (gd gameData) cmpParts() []partData {
	switch {
	case !gd.OK:
		return []partData{{Text: gd.short, Tone: "neutral"}}
	case gd.verdict.total() > 0:
		return gd.verdict.parts()
	case len(gd.Drills) > 0:
		return []partData{{Text: "還沒有可以比對的 RTP", Tone: "neutral"}}
	default:
		return []partData{{Text: "這段時間沒有演練", Tone: "neutral"}}
	}
}

// buildCmp 排出對照表：每款一欄，前三列是狀態、判定與演練次數，後五列是可點開來源的加總。
func buildCmp(games []gameData, navs []navData) []cmpRowData {
	text := func(s string) cmpCellData { return cmpCellData{Parts: []partData{{Text: s, Tone: "neutral"}}} }
	totals := []string{"押注", "派彩", "莊家淨收", "局數", "同時在線峰值"}
	rows := make([]cmpRowData, 0, 3+len(totals))
	rows = append(rows, cmpRowData{Label: "狀態"}, cmpRowData{Label: "RTP 判定"}, cmpRowData{Label: "演練次數"})
	for i, g := range games {
		rows[0].Cells = append(rows[0].Cells, text(g.StatusText))
		rows[1].Cells = append(rows[1].Cells, cmpCellData{Parts: navs[i].Parts})
		if g.OK && len(g.Drills) > 0 {
			rows[2].Cells = append(rows[2].Cells, text(fmt.Sprintf("%d 次", len(g.Drills))))
		} else {
			rows[2].Cells = append(rows[2].Cells, text("—"))
		}
	}
	for k, label := range totals {
		row := cmpRowData{Label: label}
		for _, g := range games {
			if len(g.Totals) == 0 {
				row.Cells = append(row.Cells, text("—"))
				continue
			}
			t := g.Totals[k]
			m := t.Metric
			m.Label = g.Name + "的" + label
			row.Cells = append(row.Cells, cmpCellData{Metric: &m, Unit: t.Unit + "・模擬族群"})
		}
		rows = append(rows, row)
	}
	return rows
}

func buildGameData(g GameView, rk RangeKey) gameData {
	gd := gameData{ID: g.ID, Name: g.Name}
	if g.Status != StatusOK {
		st := statusTexts[g.Status]
		gd.StatusText, gd.StatusTone, gd.Reason, gd.Detail, gd.short = st[0], st[1], st[2], st[3], st[4]
		gd.paused = st[1] == "warn"
		return gd
	}
	gd.OK, gd.StatusText, gd.StatusTone = true, "公開中", "neutral"
	gd.Complete = formatTime(g.CompleteUntil)
	gd.Memory = g.MemoryStore
	rv := g.Ranges[rk]
	if rv == nil {
		return gd
	}
	if rv.ToUnixMs > rv.FromUnixMs {
		gd.From, gd.To = formatTime(rv.FromUnixMs), formatTime(rv.ToUnixMs)
	}
	for i, d := range rv.Drills {
		dd := buildDrillData(g, rv, d, fmt.Sprintf("r-%s-%d", g.ID, i))
		for _, r := range dd.Rows {
			gd.verdict.add(r.Verdict)
			if r.Out && gd.outDrill == "" {
				gd.outDrill = dd.Anchor
			}
		}
		gd.Drills = append(gd.Drills, dd)
	}
	if len(rv.Drills) > 0 {
		gd.TotHead = fmt.Sprintf("這段時間 %d 次演練的加總", len(rv.Drills))
		gd.Totals = buildTotals(g, rv)
	}
	return gd
}

// metricMaker 做出一組數字的來源說明；同一組數字的對象（who）與查詢都一樣。
type metricMaker struct {
	g      GameView
	rv     *RangeView
	who    string
	hasOps bool
}

func (mk metricMaker) src(fields ...string) []sourceLine {
	out := make([]sourceLine, 0, len(fields))
	for _, f := range fields {
		srcs := SourcesOf(mk.g.Sources, f)
		if len(srcs) == 0 {
			out = append(out, sourceLine{Field: f, Kind: "遊戲沒有說明這個欄位的來源"})
			continue
		}
		for _, s := range srcs {
			line := sourceLine{Field: f, Kind: kindLabels[s.GetKind()], Description: s.GetDescription(), Query: s.GetQuery()}
			if line.Kind == "" {
				line.Kind = s.GetKind().String()
			}
			out = append(out, line)
		}
	}
	return out
}

// provided 是這幾個欄位都有提供：任一欄位有一筆來源標 NOT_PROVIDED 就是沒提供（SPEC §6「沒提供與 0」），頁面顯示「無資料」。
func (mk metricMaker) provided(fields ...string) bool {
	return NotProvided(mk.g.Sources, fields...) == ""
}

func (mk metricMaker) econ(value, formula string, fields ...string) metricData {
	if !mk.provided(fields...) {
		value = "無資料"
	}
	return metricData{Value: value, Sources: mk.src(fields...), Formula: formula, Query: mk.rv.EconQuery, Who: mk.who}
}

func (mk metricMaker) ops(value, formula string, fields ...string) metricData {
	if !mk.hasOps || !mk.provided(fields...) {
		value = "無資料"
	}
	return metricData{Value: value, Sources: mk.src(fields...), Formula: formula, Query: mk.rv.OpsQuery, Who: mk.who}
}

// buildTotals 是一款遊戲這段時間各次演練的加總：押注、派彩、淨收、局數相加，同時在線峰值取最高。
// 有一次演練沒有營運數字，局數與峰值就寫無資料，不拿部分的數字冒充全部。
func buildTotals(g GameView, rv *RangeView) []statData {
	var wager, payout int64
	var rounds uint64
	var peak uint32
	hasOps := true
	for _, d := range rv.Drills {
		wager, payout, rounds = wager+d.WagerTotal, payout+d.PayoutTotal, rounds+d.Rounds
		peak = max(peak, d.OnlinePeak)
		hasOps = hasOps && d.HasOps
	}
	mk := metricMaker{g: g, rv: rv, who: fmt.Sprintf("%s這段時間 %d 次演練的 bot（模擬族群）", g.Name, len(rv.Drills)), hasOps: hasOps}
	out := []statData{
		{Label: "押注", Unit: "虛擬積分", Metric: mk.econ(formatInt(wager), "各次演練的押注相加", fieldWager)},
		{Label: "派彩", Unit: "虛擬積分", Metric: mk.econ(formatInt(payout), "各次演練的派彩相加", fieldPayout)},
		{Label: "莊家淨收", Unit: "虛擬積分", Metric: mk.econ(formatInt(wager-payout), "押注 − 派彩", fieldWager, fieldPayout)},
		{Label: "局數", Unit: "局", Metric: mk.ops(formatInt(int64(rounds)), "各次演練的局數相加", fieldRounds)},
		{Label: "同時在線峰值", Unit: "人", Metric: mk.ops(formatInt(int64(peak)), "各次演練的同時在線峰值取最高", fieldOnlinePeak)},
	}
	for i := range out {
		out[i].Metric.Label = out[i].Label
	}
	return out
}

func buildDrillData(g GameView, rv *RangeView, d DrillView, idPrefix string) drillData {
	who := fmt.Sprintf("演練 %s 的 bot（模擬族群）", d.DrillID)
	mk := metricMaker{g: g, rv: rv, who: who, hasOps: d.HasOps}
	dd := drillData{ID: d.DrillID, Anchor: idPrefix, Game: g.Name}
	dd.Stats = []statData{
		{Label: "押注", Unit: "虛擬積分", Metric: mk.econ(formatInt(d.WagerTotal), "", fieldWager)},
		{Label: "派彩", Unit: "虛擬積分", Metric: mk.econ(formatInt(d.PayoutTotal), "", fieldPayout)},
		{Label: "莊家淨收", Unit: "虛擬積分", Metric: mk.econ(formatInt(d.WagerTotal-d.PayoutTotal), "押注 − 派彩", fieldWager, fieldPayout)},
		{Label: "局數", Unit: "局", Metric: mk.ops(formatInt(int64(d.Rounds)), "", fieldRounds)},
		{Label: "同時在線峰值", Unit: "人", Metric: mk.ops(formatInt(int64(d.OnlinePeak)), "", fieldOnlinePeak)},
		{Label: "平均在線", Unit: "人", Metric: mk.ops(fmt.Sprintf("%.2f", d.OnlineAvg),
			fmt.Sprintf("每 10 秒取樣的在線數總和 ÷ 範圍內的取樣時刻數（%s 個）", formatInt(int64(d.SampleCount))), fieldOnlineSampleSum)},
	}
	for i := range dd.Stats {
		dd.Stats[i].Metric.Label = dd.Stats[i].Label
	}
	for i, r := range d.RTP {
		dd.Rows = append(dd.Rows, buildRTPRow(r, mk, fmt.Sprintf("%s-%d", idPrefix, i)))
	}
	return dd
}

func buildRTPRow(r RTPRow, mk metricMaker, id string) rtpRowData {
	row := rtpRowData{ID: id, Combo: r.RTPVersion + " · " + betLabel(r.BetType), Bet: betLabel(r.BetType), Version: r.RTPVersion, Out: r.Verdict == VerdictOutside}
	row.Actual = mk.econ(formatPct(r.Actual), "派彩 ÷ 押注", rtpFields(false)...)
	if r.ByReturn { // 回報和入帳不同的遊戲（例如跨局收集條）：RTP 與容許帶用回報，派彩照舊是入帳（SPEC §6.1）
		row.ByReturn = true
		row.Actual = mk.econ(formatPct(r.Actual), "回報 ÷ 押注（回報是這一局的派彩加上存進跨局收集的值；派彩照舊是實際入帳）", rtpFields(true)...)
	}
	row.Wager = mk.econ(formatInt(r.WagerTotal), "", fieldWager)
	if r.Theoretical != nil {
		row.Theo = metricData{
			Value: formatPct(r.Theoretical.GetRtp()), Who: mk.who, Query: mk.rv.EconQuery,
			Formula: "遊戲 Describe 回報的理論值（數學報告的值）",
			Sources: []sourceLine{{Field: "theoretical_rtps", Kind: "數學報告", Report: r.Theoretical.GetMathReportPath()}},
		}
	} else {
		row.Theo = metricData{
			Value: "無資料", Who: mk.who, Query: mk.rv.EconQuery, Formula: "遊戲沒有回報這個組合的理論值",
			Sources: []sourceLine{{Field: "theoretical_rtps", Kind: "未提供"}},
		}
	}
	row.Actual.Label, row.Theo.Label, row.Wager.Label = row.Combo+" 實際 RTP", row.Combo+" 理論 RTP", row.Combo+" 押注"
	switch r.Verdict {
	case VerdictInside:
		row.Band, row.Verdict, row.Tone = bandText(r.Band), "在帶內", "ok"
	case VerdictOutside:
		row.Band, row.Verdict, row.Tone = bandText(r.Band), "超出", "danger"
		row.Note = fmt.Sprintf("偏離理論值超過 %s 個標準差；正常情況下約千分之三的機會，會列入檢查。", fmt.Sprint(zScore))
	case VerdictInsufficient:
		row.Band, row.Verdict, row.Tone = bandText(r.Band)+"（僅供參考）", "樣本不足", "muted"
		row.Note = fmt.Sprintf("有效樣本不到 %s 筆，容許帶僅供參考，還不能判定。", formatInt(int64(minEffectiveSamples)))
	case VerdictNoBand:
		row.Band, row.Verdict, row.Tone = "—", "不畫帶", "muted"
		row.Note = "遊戲沒有提供算容許帶需要的數字。"
	case VerdictNotProvided:
		row.Band, row.Verdict, row.Tone = "—", "無資料", "muted"
		row.Note = fmt.Sprintf("遊戲沒有提供%s，算不出實際 RTP，也不判定。", fieldLabels[r.Missing])
		return row // 沒有實際值，不畫長條
	}
	row.Bar = new(barOf(r, row.Verdict, row.Tone))
	return row
}

// barOf 算長條上各元素的位置：比例尺涵蓋實際值、理論值與容許帶，兩邊各留 15%（至少 0.5 個百分點）。
// 每一列的比例尺不同，頁面上有寫明不能跨列比較。
func barOf(r RTPRow, verdict, tone string) barData {
	lo, hi := r.Actual, r.Actual
	include := func(x float64) { lo, hi = min(lo, x), max(hi, x) }
	b := barData{Tone: tone}
	theo := "沒有理論值"
	if r.Theoretical != nil {
		include(r.Theoretical.GetRtp())
		b.ShowTheo = true
		theo = "理論 " + formatPct(r.Theoretical.GetRtp())
	}
	if r.Band != nil {
		include(r.Band.Low)
		include(r.Band.High)
	}
	pad := max((hi-lo)*0.15, 0.005)
	left, span := lo-pad, hi-lo+2*pad
	at := func(x float64) string { return fmt.Sprintf("%.1f", (x-left)/span*100) }
	b.DotX = at(r.Actual)
	if b.ShowTheo {
		b.TheoX = at(r.Theoretical.GetRtp())
	}
	if r.Band != nil {
		b.ShowBand, b.Dashed = true, r.Verdict == VerdictInsufficient
		b.BandX, b.BandW = at(r.Band.Low), fmt.Sprintf("%.1f", (r.Band.High-r.Band.Low)/span*100)
		b.Aria = fmt.Sprintf("實際 %s，%s，%s", formatPct(r.Actual), theo, verdict) // 容許帶的範圍是旁邊的可見文字，不再念一次
	} else {
		b.Aria = fmt.Sprintf("實際 %s，%s，沒有容許帶", formatPct(r.Actual), theo)
	}
	if b.Tone == "muted" {
		b.Tone = "neutral"
	}
	return b
}

func betLabel(b string) string {
	if b == "" {
		return "（純退款）"
	}
	return b
}

func bandText(b *Band) string {
	if b == nil {
		return "—"
	}
	return formatPct(b.Low) + "～" + formatPct(b.High)
}
