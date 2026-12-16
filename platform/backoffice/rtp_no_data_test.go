package backoffice_test

import (
	"regexp"
	"testing"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

var actualRTP = regexp.MustCompile(`<span class="vh">[^<]*實際 RTP：</span><span class="num">([^<]*)</span>`)

// 驗收 d-ops-rtp-no-data RN1–RN2：實際 RTP 用到的欄位（派彩，或以回報計時的回報）標 NOT_PROVIDED，遊戲照協定送 0（SPEC §6「沒提供與 0」）。
// 那一列的實際值顯示「無資料」，判定、長條與頁首大標也不能拿那個 0 算：0 ÷ 押注是 0%，一定落在帶外，頁首會喊「有 RTP 超出容許帶」。
// 回報沒列自己的來源時用派彩的來源（SPEC §6「有預設值的欄位」），所以派彩標沒提供時，以回報計的列也是無資料。
// 對照組是同一筆資料、派彩有提供：必須判定超出，證明這筆資料真的會被誤判，不是本來就判不出來。
func TestRTPWithoutPayoutShowsNoData(t *testing.T) {
	cases := []struct {
		name string
		rec  statsfake.Record
	}{
		{"派彩 ÷ 押注", drillRec(at(5), "d1", 10000, 0)},
		{"以回報計，回報沿用派彩的來源", returnRec(at(5), "d1", 10000, 0, proto.Int64(0))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 對照組：派彩有提供，0% 落在帶外
			_, _, body := render(t, pageWith(t, c.rec, false), "/ops/?range=all")
			mustContain(t, body, ">超出<", "搶記憶體有 RTP 超出容許帶")

			_, _, body = render(t, pageWith(t, c.rec, true), "/ops/?range=all")
			ms := actualRTP.FindAllStringSubmatch(body, -1)
			if len(ms) == 0 {
				t.Fatal("頁面上找不到實際 RTP 的值")
			}
			for _, m := range ms {
				if m[1] != "無資料" {
					t.Errorf("派彩標了 NOT_PROVIDED，實際 RTP 應該顯示「無資料」，得到 %q", m[1])
				}
			}
			mustNotContain(t, body,
				">超出<",             // 那一列的判定
				"搶記憶體有 RTP 超出容許帶",  // 頁首大標
				"這段時間沒有 RTP 超出容許帶", // 也不能說沒有超出：唯一的一組沒有實際值，沒有比對過
				"實際 0.00%",         // 長條的說明不念出拿 0 算的值
				"1 組超出",            // 對照表的判定計數
				`class="bar-dot`,   // 沒有實際值就沒有點
			)
			mustContain(t, body, "遊戲沒有提供派彩，算不出實際 RTP", "這段時間還沒有可以比對的 RTP", "1 組無資料")
		})
	}
}

// pageWith 是只有這一筆演練資料的頁面；noPayout 時派彩的來源標 NOT_PROVIDED，回報不列自己的來源。
func pageWith(t *testing.T, r statsfake.Record, noPayout bool) *backoffice.View {
	t.Helper()
	d := describe()
	if noPayout {
		for _, s := range d.MetricSources {
			if s.Field == "EconomyValues.payout_total" {
				s.Kind, s.Description, s.Query = opsv1.SourceKind_SOURCE_KIND_NOT_PROVIDED, "還沒接派彩", ""
			}
		}
	}
	h := newHarness(t, true)
	h.fake = statsfake.New(d)
	h.fake.SetCompleteUntil(defaultC)
	h.fake.Add(r)
	return h.build()
}
