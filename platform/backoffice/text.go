package backoffice

import (
	"regexp"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 遊戲給的文字一律限長度再顯示（SPEC §10 D 列；ADR-0006「類 B 的影響範圍」：冒充遊戲的一方能回任意文字）。
// 跳脫由 html/template 做；這裡只管長度，免得一款回的超長文字撐爆整頁。
const (
	maxNameRunes = 40   // 顯示名稱
	maxCodeRunes = 64   // RTP 版本、下注種類（SPEC §3 的上限）
	maxTextRunes = 2000 // 欄位說明、查詢原文、數學報告路徑
)

// drillIDPattern 是 SPEC §3 的演練編號格式；不合的列不公開（判斷時就跳過）。
var drillIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// clip 留前 n 個字，多的換成「…」。
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// clipDescribe 回傳限好長度的複本，原本的不動。nil 照樣回 nil（呼叫端先擋，見 errEmptyDescribe）。
func clipDescribe(d *opsv1.DescribeResponse) *opsv1.DescribeResponse {
	if d == nil {
		return nil
	}
	c := proto.Clone(d).(*opsv1.DescribeResponse)
	c.DisplayName = clip(c.GetDisplayName(), maxNameRunes)
	for _, s := range c.GetMetricSources() {
		s.Description, s.Query = clip(s.GetDescription(), maxTextRunes), clip(s.GetQuery(), maxTextRunes)
	}
	for _, t := range c.GetTheoreticalRtps() {
		t.MathReportPath = clip(t.GetMathReportPath(), maxTextRunes)
	}
	return c
}
