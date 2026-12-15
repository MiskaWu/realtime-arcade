package backoffice_test

import (
	"math"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

// returnRec 是演練 bot 的一筆，帶回報總額（nil 是不帶）。
func returnRec(at int64, drill string, wager, payout int64, ret *int64) statsfake.Record {
	return rec{
		at: at, kind: opsv1.PlayerKind_PLAYER_KIND_BOT, drill: drill, cohort: "steady", build: "b1",
		rtp: "r1", bet: "red", wager: wager, payout: payout, ret: ret, settlements: uint64(wager), rounds: 3, peak: 4, sampleSum: 24,
		sqSum: float64(wager),
	}.record()
}

func rtpOf(t *testing.T, v *backoffice.View, drill string) (backoffice.DrillView, backoffice.RTPRow) {
	t.Helper()
	for _, d := range v.Games[0].Ranges[backoffice.RangeAll].Drills {
		if d.DrillID == drill && len(d.RTP) == 1 {
			return d, d.RTP[0]
		}
	}
	t.Fatalf("找不到演練 %s 恰好一列的 RTP", drill)
	return backoffice.DrillView{}, backoffice.RTPRow{}
}

// SPEC §6.1：實際 RTP 與容許帶用回報總額（沒帶等於派彩）；押注、派彩、莊家淨收照舊是實際入帳。
// 理論 0.96、σ²=1、Q=10,000、押注 10,000：容許帶 0.93–0.99。回報 9,600 在帶內；照派彩 9,000 算是 0.90，會標超出。
func TestRTPByReturn(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(returnRec(at(5), "d1", 10000, 9000, proto.Int64(9600)))
	h.fake.Add(returnRec(at(5), "d2", 10000, 9000, nil))
	// 同一個（版本, 種類）一筆帶、一筆不帶：不帶的那筆當成它的派彩再加（SPEC §6 合併規則）
	h.fake.Add(returnRec(at(5), "d3", 10000, 9000, proto.Int64(9600)))
	h.fake.Add(returnRec(at(6), "d3", 10000, 9500, nil))
	v := h.build()

	d, r := rtpOf(t, v, "d1")
	if d.PayoutTotal != 9000 || r.PayoutTotal != 9000 {
		t.Errorf("派彩是實際入帳，應該照舊是 9000，得到演練 %d、列 %d", d.PayoutTotal, r.PayoutTotal)
	}
	if r.ReturnTotal != 9600 || !r.ByReturn || math.Abs(r.Actual-0.96) > 1e-12 || r.Verdict != backoffice.VerdictInside {
		t.Errorf("帶了回報：實際 RTP 應該是 9600/10000、標以回報計、在帶內，得到回報 %d、以回報計 %v、%v、判定 %v", r.ReturnTotal, r.ByReturn, r.Actual, r.Verdict)
	}

	_, r = rtpOf(t, v, "d2")
	if r.ReturnTotal != 9000 || r.ByReturn || math.Abs(r.Actual-0.90) > 1e-12 || r.Verdict != backoffice.VerdictOutside {
		t.Errorf("沒帶回報：照派彩算 0.90、不標以回報計、超出，得到回報 %d、以回報計 %v、%v、判定 %v", r.ReturnTotal, r.ByReturn, r.Actual, r.Verdict)
	}

	d, r = rtpOf(t, v, "d3")
	if d.PayoutTotal != 18500 || r.ReturnTotal != 19100 || !r.ByReturn || math.Abs(r.Actual-0.955) > 1e-12 {
		t.Errorf("一筆帶、一筆不帶：派彩 18500、回報 9600+9500=19100、以回報計，得到派彩 %d、回報 %d、以回報計 %v、%v", d.PayoutTotal, r.ReturnTotal, r.ByReturn, r.Actual)
	}

	_, _, body := render(t, v, "/ops/?range=all")
	if n := strings.Count(body, byReturnMark); n != 2 {
		t.Errorf("帶了回報的兩列（d1、d3）各標一次「以回報計」，得到 %d 次", n)
	}
	mustContain(t, body, "回報 ÷ 押注")
}

// byReturnMark 是實際值旁的註明（頁面說明文字也提到「以回報計」，所以比對這個標記本身）。
const byReturnMark = `<span class="sub by-return">以回報計</span>`

// 沒有任何一款帶回報時，每一列和以前一樣：實際值旁沒有「以回報計」。
func TestRTPWithoutReturnUnchanged(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(returnRec(at(5), "d1", 10000, 9000, nil))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	mustNotContain(t, body, byReturnMark)
	mustContain(t, body, "派彩 ÷ 押注")
}
