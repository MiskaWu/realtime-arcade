package backoffice_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 版面 B「三款並排」（擁有者 2026-12-10 拍板）：頁首一句大標講有沒有超出，接著各款並排對照，再往下是逐次演練的帳目。

func rtpRow(v backoffice.Verdict, actual float64) backoffice.RTPRow {
	r := backoffice.RTPRow{
		RTPVersion: "r1", BetType: "red", WagerTotal: 40000, PayoutTotal: int64(actual * 40000), Actual: actual,
		Theoretical: &opsv1.TheoreticalRtp{Rtp: 0.96}, Verdict: v,
	}
	if v != backoffice.VerdictNoBand {
		r.Band = &backoffice.Band{Low: 0.945, High: 0.975}
	}
	return r
}

func okGame(id, name string, drills ...backoffice.DrillView) backoffice.GameView {
	return backoffice.GameView{
		ID: id, Name: name, Status: backoffice.StatusOK, CompleteUntil: defaultC,
		Ranges: map[backoffice.RangeKey]*backoffice.RangeView{
			backoffice.RangeAll: {FromUnixMs: openAlign, ToUnixMs: defaultC, EconQuery: `{"groupBy":["DIMENSION_DRILL_ID"]}`, OpsQuery: `{"groupBy":["DIMENSION_DRILL_ID"]}`, Drills: drills},
		},
	}
}

func drillView(id string, wager, payout int64, rounds uint64, peak uint32, rows ...backoffice.RTPRow) backoffice.DrillView {
	return backoffice.DrillView{DrillID: id, WagerTotal: wager, PayoutTotal: payout, HasOps: true, Rounds: rounds, OnlinePeak: peak, OnlineAvg: 1.5, SampleCount: 100, RTP: rows}
}

var cmpRe = regexp.MustCompile(`(?s)<table class="cmp".*?</table>`)

// 各款並排：每款一欄，列是狀態、RTP 判定、演練次數與五個加總數字；加總是這段時間各次演練相加，峰值取最高。
func TestLayoutComparesGamesSideBySide(t *testing.T) {
	v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
		okGame("memory-rush", "搶記憶體",
			drillView("d1", 100000, 96000, 10, 4, rtpRow(backoffice.VerdictInside, 0.96)),
			drillView("d2", 50000, 49000, 5, 6, rtpRow(backoffice.VerdictInsufficient, 0.98))),
		{ID: "slots", Name: "老虎機", Status: backoffice.StatusRegressed},
		{ID: "baccarat", Name: "百家樂", Status: backoffice.StatusClosed},
	}}
	code, _, body := render(t, v, "/ops/?range=all")
	if code != http.StatusOK {
		t.Fatalf("狀態碼 %d", code)
	}
	mustContain(t, body, "三款對照")
	cmp := cmpRe.FindString(body)
	if cmp == "" {
		t.Fatal("找不到各款對照表")
	}
	for _, id := range []string{"memory-rush", "slots", "baccarat"} {
		if !strings.Contains(cmp, `<th scope="col"><a href="#g-`+id+`"`) {
			t.Errorf("對照表應該有 %s 一欄，欄名連到那一款的帳目", id)
		}
	}
	mustContain(t, cmp, "狀態", "RTP 判定", "演練次數", "押注", "派彩", "莊家淨收", "局數", "同時在線峰值",
		"2 次", ">"+formatInt(150000)+"<", ">"+formatInt(145000)+"<", ">"+formatInt(5000)+"<", ">15<", ">6<",
		"1 組在帶內", "1 組樣本不足", "暫停：資料比上次少", "還在檢查，暫不公開")
	if n := strings.Count(cmp, `<details class="metric`); n != 5 {
		t.Errorf("公開中的那款有五個加總數字可以點開看來源，得到 %d 個", n)
	}
	// 窄螢幕不放並排的大表，改在每款帳目的開頭放這款的加總。
	mustContain(t, body, "這段時間 2 次演練的加總")
}

// 頁首大標：有超出時點名是哪幾款並能跳到那一列；有暫停時說誰暫停、其餘沒有超出；都在帶內時說沒有超出。
func TestLayoutAlertHeadline(t *testing.T) {
	cases := []struct {
		name  string
		games []backoffice.GameView
		want  []string
	}{
		{"有超出", []backoffice.GameView{
			okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
			okGame("slots", "老虎機", drillView("e1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96), rtpRow(backoffice.VerdictOutside, 0.99))),
		}, []string{`class="alert tone-danger"`, "老虎機有 RTP 超出容許帶", `href="#r-slots-0"`, "看是哪一列", `<tr class="rtp is-out" role="row" id="r-slots-0-1">`, `<li><a href="#r-slots-0">`}},
		{"有暫停", []backoffice.GameView{
			okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
			{ID: "slots", Name: "老虎機", Status: backoffice.StatusVersionMismatch},
			{ID: "baccarat", Name: "百家樂", Status: backoffice.StatusClosed},
		}, []string{`class="alert tone-neutral"`, "老虎機暫停顯示；搶記憶體沒有超出"}},
		{"都在帶內", []backoffice.GameView{
			okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96), rtpRow(backoffice.VerdictNoBand, 0.9))),
		}, []string{`class="alert tone-ok"`, "這段時間沒有 RTP 超出容許帶"}},
		{"沒有可以比對的", []backoffice.GameView{
			okGame("memory-rush", "搶記憶體"),
			{ID: "baccarat", Name: "百家樂", Status: backoffice.StatusClosed},
		}, []string{`class="alert tone-neutral"`, "這段時間還沒有可以比對的 RTP"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, body := render(t, &backoffice.View{GeneratedAt: nowT, Games: tc.games}, "/ops/?range=all")
			mustContain(t, body, tc.want...)
			if tc.name != "有超出" {
				mustNotContain(t, body, "看是哪一列", "tone-danger")
			}
			assertAnchorsResolve(t, body)
		})
	}
}

var hrefRe = regexp.MustCompile(`href="#([^"]+)"`)

// assertAnchorsResolve：頁面上每個「#…」連結都要有對應的 id，否則點了不會動。
func assertAnchorsResolve(t *testing.T, body string) {
	t.Helper()
	for _, m := range hrefRe.FindAllStringSubmatch(body, -1) {
		if !strings.Contains(body, `id="`+m[1]+`"`) {
			t.Errorf("連結 #%s 找不到對應的 id", m[1])
		}
	}
}

// 頁面的 CSP 只准外部樣式表（style-src 'self'），寫在標記上的 style 會被瀏覽器丟掉，所以 RTP 長條用 SVG 的屬性畫。
func TestLayoutNoInlineStyleAndBars(t *testing.T) {
	v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
		okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1,
			rtpRow(backoffice.VerdictInside, 0.96), rtpRow(backoffice.VerdictOutside, 0.99),
			rtpRow(backoffice.VerdictInsufficient, 0.9), rtpRow(backoffice.VerdictNoBand, 0.9))),
	}}
	_, _, body := render(t, v, "/ops/?range=all")
	mustNotContain(t, body, " style=", "<style")
	bars := regexp.MustCompile(`<svg class="bar"[^>]*role="img"[^>]*aria-label="實際 [^"]+"`).FindAllString(body, -1)
	if len(bars) != 4 {
		t.Errorf("每一列 RTP 都要有一條讀屏念得出來的長條，應該 4 條，得到 %d 條", len(bars))
	}
	if n := strings.Count(body, `class="band-rect`); n != 3 {
		t.Errorf("有容許帶的三列要畫帶，沒有帶的那列不畫，得到 %d 條帶", n)
	}
	mustContain(t, body, `aria-label="實際 90.00%，理論 96.00%，沒有容許帶"`)
}

// 美術線的插圖之後放進來：頁首一個裝飾位置；不能顯示數字的那款有空狀態插圖的位置。兩者讀屏都略過。
func TestLayoutIllustrationSlots(t *testing.T) {
	v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
		okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
		{ID: "baccarat", Name: "百家樂", Status: backoffice.StatusClosed},
	}}
	_, _, body := render(t, v, "/ops/?range=all")
	mustContain(t, body, `<div class="hero" aria-hidden="true"></div>`)
	if n := strings.Count(body, `<div class="empty-art" aria-hidden="true"></div>`); n != 1 {
		t.Errorf("只有不能顯示數字的那款要放空狀態插圖，應該 1 個，得到 %d 個", n)
	}
}

// 每次演練先看判定再看數字：RTP 表在六個數字之前，表的標題寫出是哪款、哪次演練；下注種類為主、RTP 版本放小字（介面審查 2026-12-10）。
func TestLayoutDrillVerdictFirst(t *testing.T) {
	v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
		okGame("slots", "老虎機", drillView("e1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
	}}
	_, _, body := render(t, v, "/ops/?range=all")
	art := regexp.MustCompile(`(?s)<article class="drill" id="r-slots-0".*?</article>`).FindString(body)
	if art == "" {
		t.Fatal("找不到演練 e1 的區塊")
	}
	if strings.Index(art, `<table class="rtp-table"`) > strings.Index(art, `<div class="stats">`) {
		t.Error("RTP 表要在六個數字之前")
	}
	mustContain(t, art, `<caption><span class="vh">老虎機・演練 e1：</span>實際 RTP 對理論值`, `<th scope="row" role="rowheader">red<span class="sub">RTP 版本 <span class="code">r1</span></span><span class="sub">模擬族群</span></th>`)
}

// 「開放以來最多往回算 366 天」整頁只講一次；頁尾的積分聲明後面接說明連結（screens-and-states.md §4）。
func TestLayoutRangeCapOnceAndNoticeLink(t *testing.T) {
	v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
		okGame("memory-rush", "搶記憶體", drillView("d1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
		okGame("slots", "老虎機", drillView("e1", 1, 1, 1, 1, rtpRow(backoffice.VerdictInside, 0.96))),
	}}
	_, _, body := render(t, v, "/ops/?range=all")
	if n := strings.Count(body, "366 天"); n != 2 { // 頁首一次、頁尾「怎麼讀這一頁」不算，見下
		t.Errorf("「366 天」應該只在頁首與頁尾說明各出現一次，得到 %d 次", n)
	}
	mustNotContain(t, body, "（最多 366 天）")
	mustContain(t, body, backoffice.PointsOnlyNotice+`。<a href="#notes-h">說明</a>`)
	assertAnchorsResolve(t, body)
	_, _, body24 := render(t, v, "/ops/?range=24h")
	if n := strings.Count(body24, "366 天"); n != 1 {
		t.Errorf("近 24 小時只在頁尾說明出現一次，得到 %d 次", n)
	}
}
