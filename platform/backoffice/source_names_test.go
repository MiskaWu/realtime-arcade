package backoffice_test

import (
	"regexp"
	"testing"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

func specSource(field string, kind opsv1.SourceKind, desc string) *opsv1.MetricSource {
	return &opsv1.MetricSource{Field: field, Kind: kind, Description: desc, Query: "SELECT …", CodePath: "games/x/internal/opsstats"}
}

// SPEC §9 第 2 項：metric_sources 的 field 寫成「訊息名.欄位名」，三款真實的遊戲都這樣寫。後台照這個名字找來源：
// 頁面上每個數字的來源都顯示遊戲寫的說明，不出現「遊戲沒有說明這個欄位的來源」；同一欄位列多筆就都列出（SPEC 驗收 F1）；
// 標 NOT_PROVIDED 的欄位顯示「無資料」（SPEC §6「沒提供與 0」）；回報總額沒列來源時用派彩的來源（SPEC §6「有預設值的欄位」）。
// 名字照 SPEC 逐字寫，不從後台或 opsmetrics 取：測試和程式共用同一份名字時，兩邊一起寫錯也照樣綠（替身原本寫成短名字，就是這樣沒抓到）。
func TestSourcesBySpecNames(t *testing.T) {
	const (
		store  = opsv1.SourceKind_SOURCE_KIND_STORE_QUERY
		ledger = opsv1.SourceKind_SOURCE_KIND_LEDGER_QUERY
		sample = opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE
		none   = opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED
	)
	d := describe()
	d.MetricSources = []*opsv1.MetricSource{
		specSource("EconomyValues.wager_total", store, "押注來源甲"),
		specSource("EconomyValues.wager_total", ledger, "押注來源乙"),
		specSource("EconomyValues.payout_total", store, "派彩來源"),
		specSource("EconomyValues.event_wager_sq_sum", store, "平方和來源"),
		specSource("OperationsValues.rounds", store, "局數來源"),
		specSource("OperationsValues.online_peak", none, "在線峰值還沒做"),
		specSource("OperationsValues.online_sample_sum", sample, "在線取樣來源"),
	}
	h := newHarness(t, true)
	h.fake = statsfake.New(d)
	h.fake.SetCompleteUntil(defaultC)
	h.fake.Add(drillRec(at(5), "d1", 10000, 9600))
	h.fake.Add(returnRec(at(5), "d2", 10000, 9000, proto.Int64(9600)))
	_, _, body := render(t, h.build(), "/ops/?range=all")

	mustContain(t, body, "押注來源甲", "押注來源乙", "派彩來源", "局數來源", "在線取樣來源")
	mustNotContain(t, body, "遊戲沒有說明這個欄位的來源")
	peak := regexp.MustCompile(`<span class="vh">同時在線峰值：</span><span class="num">([^<]*)</span>`).FindAllStringSubmatch(body, -1)
	if len(peak) == 0 {
		t.Fatal("頁面上找不到「同時在線峰值」的值")
	}
	for _, m := range peak {
		if m[1] != "無資料" {
			t.Errorf("同時在線峰值標了 NOT_PROVIDED，應該顯示「無資料」，得到 %q", m[1])
		}
	}
}
