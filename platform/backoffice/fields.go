package backoffice

import (
	"slices"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 公開頁查來源用的欄位名：Describe.metric_sources 的 field 寫成「訊息名.欄位名」（opsmetrics SPEC §9 第 2 項）。
// 一律經 opsmetrics.Key 取，不手寫：原本寫成短名字（"wager_total"），和遊戲送的對不上，真實頁面的來源全部找不到；
// 測試替身也寫短名字，兩邊一起錯，測試照樣綠。Key 拼錯就在套件載入時 panic。
var (
	fieldWager           = opsmetrics.Key(&opsv1.EconomyValues{}, "wager_total")
	fieldPayout          = opsmetrics.Key(&opsv1.EconomyValues{}, "payout_total")
	fieldReturn          = opsmetrics.Key(&opsv1.EconomyValues{}, "return_total")
	fieldRefund          = opsmetrics.Key(&opsv1.EconomyValues{}, "refund_total")
	fieldSettlements     = opsmetrics.Key(&opsv1.EconomyValues{}, "settlements")
	fieldEventWagerSqSum = opsmetrics.Key(&opsv1.EconomyValues{}, "event_wager_sq_sum")
	fieldRounds          = opsmetrics.Key(&opsv1.OperationsValues{}, "rounds")
	fieldOnlinePeak      = opsmetrics.Key(&opsv1.OperationsValues{}, "online_peak")
	fieldOnlineSampleSum = opsmetrics.Key(&opsv1.OperationsValues{}, "online_sample_sum")
)

var shownFields = []string{
	fieldWager, fieldPayout, fieldReturn, fieldRefund, fieldSettlements, fieldEventWagerSqSum,
	fieldRounds, fieldOnlinePeak, fieldOnlineSampleSum,
}

// ShownFields 是公開頁會查來源的欄位（「訊息名.欄位名」）。各款的 Describe 測試拿它核對自己真實的 metric_sources。
func ShownFields() []string { return slices.Clone(shownFields) }

// IndexSources 把 Describe 的來源照欄位分組，只留公開頁用到的欄位。同一欄位可以列多筆（SPEC 驗收 F1），都留下。
func IndexSources(d *opsv1.DescribeResponse) map[string][]*opsv1.MetricSource {
	out := map[string][]*opsv1.MetricSource{}
	for _, s := range d.GetMetricSources() {
		if slices.Contains(shownFields, s.GetField()) {
			out[s.GetField()] = append(out[s.GetField()], s)
		}
	}
	return out
}

// SourcesOf 是頁面上一個欄位的來源：遊戲列了就用列的；沒列而且是有預設值的欄位（回報總額）就用預設那一欄的來源
// （SPEC §6「有預設值的欄位」：沒帶時來源就是預設那一欄的來源）。
func SourcesOf(idx map[string][]*opsv1.MetricSource, field string) []*opsv1.MetricSource {
	if s := idx[field]; len(s) > 0 {
		return s
	}
	if to, ok := opsmetrics.DefaultOf(field); ok {
		return idx[to]
	}
	return nil
}

// NotProvided 是這幾個欄位裡第一個沒提供的：照 SourcesOf 的查法，任一筆來源標 NOT_PROVIDED 就是沒提供（SPEC §6「沒提供與 0」）。
// 回傳實際標了沒提供的那一欄（回報沒列自己的來源、沿用派彩的來源時，回傳派彩）；都有提供時回傳空字串。
// 數字格的「無資料」與 RTP 的判定都經這裡：原本只有數字格看來源，判定拿遊戲送的 0 照算，同一列一邊寫無資料、一邊寫超出。
func NotProvided(idx map[string][]*opsv1.MetricSource, fields ...string) string {
	for _, f := range fields {
		owner := f
		if len(idx[f]) == 0 {
			if to, ok := opsmetrics.DefaultOf(f); ok {
				owner = to
			}
		}
		for _, s := range idx[owner] {
			if s.GetKind() == opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED {
				return owner
			}
		}
	}
	return ""
}

// rtpFields 是實際 RTP 用到的兩欄：分子（以回報計的列是回報，其餘是派彩）與押注。判定與頁面上的實際值都用這一組。
func rtpFields(byReturn bool) []string {
	if byReturn {
		return []string{fieldReturn, fieldWager}
	}
	return []string{fieldPayout, fieldWager}
}

// fieldLabels 是說明文字裡欄位的白話名稱。
var fieldLabels = map[string]string{fieldWager: "押注", fieldPayout: "派彩", fieldReturn: "回報"}
