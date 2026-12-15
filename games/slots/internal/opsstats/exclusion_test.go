package opsstats

import (
	"errors"
	"fmt"
	"testing"
	"time"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 驗收 c-slots-ops-svclink S2：backoffice 範圍（外殼給的 Exclusion）在累加之前排除 drill_id 為空的紀錄。
// 老虎機沒有補位 bot，drill_id 為空的就是真人；不排除時同一個查詢有真人的列，證明列是被排除掉的，不是本來就沒有。
func TestBackofficeExcludesEmptyDrill(t *testing.T) {
	j := NewJournal("b1", 0)
	spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: hms(1, 0), bet: 10, win: 5}.record(j)
	spin{player: botD1A, title: "neon-orchard", version: "rtp96", id: rid(2), at: hms(2, 0), bet: 10, win: 0}.record(j)
	svc := NewService(j, "b1", noon, nil)
	req := request(both(minutes, groupBy(pb.Dimension_DIMENSION_DRILL_ID)))

	all, err := svc.query(req, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(all.GetEconomyRows()); n != 2 {
		t.Fatalf("不排除時應有真人與演練 bot 各一列，得 %d 列", n)
	}
	got, err := svc.query(req, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.GetEconomyRows() {
		if r.GetDimensions().GetDrillId() == "" {
			t.Errorf("排除後不得有 drill_id 為空的經濟列：%v", r)
		}
	}
	for _, r := range got.GetOperationsRows() {
		if r.GetDimensions().GetDrillId() == "" {
			t.Errorf("排除後不得有 drill_id 為空的營運列：%v", r)
		}
	}
	if n := len(got.GetEconomyRows()); n != 1 {
		t.Errorf("排除後只剩演練 bot 一列，得 %d 列", n)
	}
	if len(got.GetBuckets()) != 10 {
		t.Errorf("分桶照樣回 10 個分鐘桶，得 %d", len(got.GetBuckets()))
	}
}

// 驗收 c-slots-ops-svclink S2：排除在列數上限之前。只有真人的一天，依下注種類分組有 1,440 × 8 = 11,520 列（超過上限 10,000）：
// 不排除時是 TOO_MANY_ROWS；backoffice 範圍全部排除，回 0 列而不是 400。
func TestBackofficeExclusionComesBeforeRowLimit(t *testing.T) {
	midnight := time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)
	j := NewJournal("b1", 0)
	n := 0
	for m := range 1440 {
		for k := range 8 {
			n++
			spin{player: human1, title: fmt.Sprintf("title-%d", k), version: "rtp96", id: rid(n), at: midnight.Add(time.Duration(m)*time.Minute + 10*time.Second), bet: 1}.record(j)
		}
	}
	day := func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = ms(midnight), ms(midnight.Add(24*time.Hour)) }
	req := request(both(day, minutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE)))
	svc := NewService(j, "b1", noon, nil)
	_, err := svc.query(req, false)
	var e *opsmetrics.Error
	if !errors.As(err, &e) || e.Code != pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS {
		t.Fatalf("不排除時應是 TOO_MANY_ROWS，得 %v", err)
	}
	res, err := svc.query(req, true)
	if err != nil {
		t.Fatalf("backoffice 範圍排除之後沒有列，不該超過上限：%v", err)
	}
	if len(res.GetEconomyRows()) != 0 || len(res.GetOperationsRows()) != 0 {
		t.Errorf("真人的列應全部排除，得經濟 %d、營運 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()))
	}
}
