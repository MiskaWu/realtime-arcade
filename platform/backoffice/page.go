package backoffice

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 頁面資料：把 View 轉成樣板直接用的字串，樣板裡不做計算。

type pageData struct {
	Base      string
	Generated string
	Range     RangeKey
	Tabs      []tabData
	Games     []gameData
	Z         string
	MinN      string
	Summary   string
	RangeNote string
	Nav       []navData
	Notice    string
}

type navData struct {
	ID, Name, Line string
}

type tabData struct {
	Href    string
	Label   string
	Current bool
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
	From, To   string
	Drills     []drillData
}

type drillData struct {
	ID    string
	Stats []statData
	Rows  []rtpRowData
}

type statData struct {
	Label  string
	Unit   string
	Metric metricData
	Sub    string
}

type rtpRowData struct {
	Combo   string
	Actual  metricData
	Theo    metricData
	Band    string
	Verdict string
	Tone    string
	Note    string // 判定的白話說明
	Wager   metricData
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

// statusTexts：膠囊（短）、色調、白話主句、小字（內部名稱與原因）。
var statusTexts = map[GameStatus][4]string{
	StatusClosed:          {"檢查中", "muted", "這款遊戲還在檢查，暫不公開。", "狀態：尚未開放。要先證明演練 bot 和真人不會進同一個房間，才會打開這款的公開頁。"},
	StatusVersionMismatch: {"暫停顯示", "warn", "這款遊戲和後台的資料格式對不上，先不顯示。", "狀態：介面版本不符，等兩邊對齊。"},
	StatusRegressed:       {"暫停顯示", "warn", "這款遊戲回報的資料比之前少了，先不顯示，等人工確認。", "狀態：界線倒退（「資料完整到哪裡」比之前還早）。"},
	StatusConfigError:     {"暫停顯示", "warn", "後台對這款遊戲的設定和資料對不上，先不顯示。", "狀態：設定錯誤（上線日的設定和資料不符）。"},
	StatusUnavailable:     {"暫停顯示", "warn", "這次更新沒拿到完整的資料，為了不顯示錯的數字先隱藏，下次更新會再試。", "狀態：暫時無法判斷。"},
	StatusNotYet:          {"等待資料", "muted", "開放之後還沒有已經結算完、不會再變的資料。", "狀態：尚無已完成的資料。"},
}

// verdictCounts 數各種判定。
type verdictCounts struct{ in, out, few, none int }

func (c *verdictCounts) add(v string) {
	switch v {
	case "在帶內":
		c.in++
	case "超出":
		c.out++
	case "樣本不足":
		c.few++
	default:
		c.none++
	}
}

func (c verdictCounts) total() int { return c.in + c.out + c.few + c.none }

// line 把判定寫成一句：「1 組在容許帶內、1 組超出」，零的不寫。
func (c verdictCounts) line() string {
	var parts []string
	for _, p := range []struct {
		n    int
		text string
	}{{c.in, "在容許帶內"}, {c.out, "超出"}, {c.few, "樣本不足"}, {c.none, "沒有容許帶"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d 組%s", p.n, p.text))
		}
	}
	return strings.Join(parts, "、")
}

var kindLabels = map[opsv1.SourceKind]string{
	opsv1.SourceKind_SOURCE_KIND_STORE_QUERY:   "遊戲資料庫的查詢",
	opsv1.SourceKind_SOURCE_KIND_LEDGER_QUERY:  "帳本的查詢",
	opsv1.SourceKind_SOURCE_KIND_CLIENT_REPORT: "用戶端回報",
	opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE: "伺服器取樣",
	opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED:  "未提供",
}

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
	for _, k := range Ranges {
		p.Tabs = append(p.Tabs, tabData{Href: base + "?range=" + string(k), Label: rangeLabels[k], Current: k == rk})
	}
	if rk == RangeAll {
		p.RangeNote = "（最多 366 天）"
	}
	open := 0
	var all verdictCounts
	for _, g := range v.Games {
		gd := buildGameData(g, rk)
		p.Games = append(p.Games, gd)
		nav := navData{ID: g.ID, Name: gd.Name, Line: gd.StatusText}
		if gd.OK {
			open++
			var c verdictCounts
			for _, d := range gd.Drills {
				for _, r := range d.Rows {
					c.add(r.Verdict)
					all.add(r.Verdict)
				}
			}
			nav.Line = fmt.Sprintf("%d 次演練", len(gd.Drills))
			if c.total() > 0 {
				nav.Line += "・" + c.line()
			}
		}
		p.Nav = append(p.Nav, nav)
	}
	switch {
	case open == 0:
		p.Summary = "目前沒有公開中的遊戲。"
	case all.total() == 0:
		p.Summary = fmt.Sprintf("%d 款遊戲公開中；這段時間還沒有可以比對的 RTP。", open)
	default:
		p.Summary = fmt.Sprintf("%d 款遊戲公開中；這段時間 %d 組 RTP 裡，%s。", open, all.total(), all.line())
	}
	return p
}

func buildGameData(g GameView, rk RangeKey) gameData {
	gd := gameData{ID: g.ID, Name: g.Name}
	if g.Status != StatusOK {
		st := statusTexts[g.Status]
		gd.StatusText, gd.StatusTone, gd.Reason, gd.Detail = st[0], st[1], st[2], st[3]
		return gd
	}
	gd.OK, gd.StatusText, gd.StatusTone = true, "公開中", "neutral"
	gd.Complete = formatTime(g.CompleteUntil)
	rv := g.Ranges[rk]
	if rv == nil {
		return gd
	}
	if rv.ToUnixMs > rv.FromUnixMs {
		gd.From, gd.To = formatTime(rv.FromUnixMs), formatTime(rv.ToUnixMs)
	}
	for _, d := range rv.Drills {
		gd.Drills = append(gd.Drills, buildDrillData(g, rv, d))
	}
	return gd
}

func buildDrillData(g GameView, rv *RangeView, d DrillView) drillData {
	who := fmt.Sprintf("演練 %s 的 bot（模擬族群）", d.DrillID)
	src := func(fields ...string) []sourceLine {
		out := make([]sourceLine, 0, len(fields))
		for _, f := range fields {
			s := g.Sources[f]
			line := sourceLine{Field: f, Kind: "遊戲沒有說明這個欄位的來源"}
			if s != nil {
				line.Kind, line.Description, line.Query = kindLabels[s.GetKind()], s.GetDescription(), s.GetQuery()
				if line.Kind == "" {
					line.Kind = s.GetKind().String()
				}
			}
			out = append(out, line)
		}
		return out
	}
	provided := func(fields ...string) bool {
		for _, f := range fields {
			if s := g.Sources[f]; s != nil && s.GetKind() == opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED {
				return false
			}
		}
		return true
	}
	econ := func(value, formula string, fields ...string) metricData {
		if !provided(fields...) {
			value = "無資料"
		}
		return metricData{Value: value, Sources: src(fields...), Formula: formula, Query: rv.EconQuery, Who: who}
	}
	ops := func(value, formula string, fields ...string) metricData {
		if !d.HasOps {
			value = "無資料"
		}
		if !provided(fields...) {
			value = "無資料"
		}
		return metricData{Value: value, Sources: src(fields...), Formula: formula, Query: rv.OpsQuery, Who: who}
	}
	dd := drillData{ID: d.DrillID}
	dd.Stats = []statData{
		{Label: "押注", Unit: "虛擬積分", Metric: econ(formatInt(d.WagerTotal), "", "wager_total")},
		{Label: "派彩", Unit: "虛擬積分", Metric: econ(formatInt(d.PayoutTotal), "", "payout_total")},
		{Label: "莊家淨收", Unit: "虛擬積分", Metric: econ(formatInt(d.WagerTotal-d.PayoutTotal), "押注 − 派彩", "wager_total", "payout_total")},
		{Label: "局數", Metric: ops(formatInt(int64(d.Rounds)), "", "rounds")},
		{
			Label: "同時在線峰值", Unit: "人", Metric: ops(formatInt(int64(d.OnlinePeak)), "", "online_peak"),
			Sub: "",
		},
		{Label: "平均在線", Unit: "人", Metric: ops(fmt.Sprintf("%.2f", d.OnlineAvg),
			fmt.Sprintf("每 10 秒取樣的在線數總和 ÷ 範圍內的取樣時刻數（%s 個）", formatInt(int64(d.SampleCount))), "online_sample_sum")},
	}
	for i := range dd.Stats {
		dd.Stats[i].Metric.Label = dd.Stats[i].Label
	}
	for _, r := range d.RTP {
		row := rtpRowData{Combo: r.RTPVersion + " · " + betLabel(r.BetType)}
		row.Actual = econ(formatPct(r.Actual), "派彩 ÷ 押注", "payout_total", "wager_total")
		row.Wager = econ(formatInt(r.WagerTotal), "", "wager_total")
		if r.Theoretical != nil {
			row.Theo = metricData{
				Value: formatPct(r.Theoretical.GetRtp()), Who: who, Query: rv.EconQuery,
				Formula: "遊戲 Describe 回報的理論值（數學報告的值）",
				Sources: []sourceLine{{Field: "theoretical_rtps", Kind: "數學報告", Report: r.Theoretical.GetMathReportPath()}},
			}
		} else {
			row.Theo = metricData{
				Value: "無資料", Who: who, Query: rv.EconQuery, Formula: "遊戲沒有回報這個組合的理論值",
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
			row.Note = "有效樣本不到 1 萬筆，容許帶僅供參考，還不能判定。"
		case VerdictNoBand:
			row.Band, row.Verdict, row.Tone = "—", "不畫帶", "muted"
			row.Note = "遊戲沒有提供算容許帶需要的數字。"
		}
		dd.Rows = append(dd.Rows, row)
	}
	return dd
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
