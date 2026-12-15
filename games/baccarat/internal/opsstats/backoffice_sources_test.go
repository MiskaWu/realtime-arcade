package opsstats

import (
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 營運後台照「訊息名.欄位名」找來源（platform/opsmetrics/SPEC.md §9 第 2 項）。拿這款真實的 Describe 走後台實際的查法：
// 公開頁會查的每個欄位都找得到來源，頁面上沒有一個數字落到「遊戲沒有說明這個欄位的來源」。
// 後台原本用短名字（"wager_total"）找，三款寫的都是「EconomyValues.wager_total」，真實頁面的來源全部找不到；
// 後台的測試替身也寫短名字，所以只有拿遊戲真實的 Describe 對後台真實的查法，才抓得到兩邊對不上。
func TestBackofficeFindsEverySource(t *testing.T) {
	idx := backoffice.IndexSources(NewService(NewJournal("b1", 0, time.Now, FromPlayerID{}), "b1", noon).Describe())
	for _, f := range backoffice.ShownFields() {
		if len(backoffice.SourcesOf(idx, f)) == 0 {
			t.Errorf("營運後台找不到 %s 的來源：這款的 metric_sources 沒有用這個名字列", f)
		}
	}
}
