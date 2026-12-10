package opsstats

import (
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// backofficeShape 是營運後台範圍允許的查詢形狀（platform/opsmetrics/SPEC.md §2）：只看 bot、依演練分組。
func backofficeShape(r *pb.QueryStatsRequest) {
	r.Filter = &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_BOT}
	r.GroupBy = append(r.GroupBy, pb.Dimension_DIMENSION_DRILL_ID)
}

// 驗收 m-ops-svclink S2：backoffice 範圍在累加之前排除 drill_id 為空的紀錄（補位 bot 與真人），經濟列、營運列（局數、重複結算）都沒有；
// 「這個時刻有取樣」的分桶照樣回。不排除時同一個查詢有補位 bot 的列，證明列是被排除掉的，不是本來就沒有。
func TestBackofficeExcludesEmptyDrill(t *testing.T) {
	s := amountStore(t)
	svc := NewService(s, "b1", noon)
	req := request(both(minutes, backofficeShape))
	all, err := svc.query(t.Context(), req, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.GetEconomyRows()) == 0 || len(all.GetOperationsRows()) == 0 {
		t.Fatalf("不排除時應有補位 bot 的列：經濟 %d、營運 %d", len(all.GetEconomyRows()), len(all.GetOperationsRows()))
	}
	got, err := svc.query(t.Context(), req, true)
	if err != nil {
		t.Fatal(err)
	}
	if n, m := len(got.GetEconomyRows()), len(got.GetOperationsRows()); n != 0 || m != 0 {
		t.Errorf("backoffice 範圍不得有 drill_id 為空的列：經濟 %d、營運 %d", n, m)
	}
	if len(got.GetBuckets()) != 10 {
		t.Errorf("分桶照樣回 10 個分鐘桶，得 %d", len(got.GetBuckets()))
	}
}

// 驗收 m-ops-svclink S2：排除在列數上限之前。只有補位 bot 的一天，依下注種類、部署版本、演練分組有 14,400 列（超過上限 10,000）：
// 不排除時是 TOO_MANY_ROWS；backoffice 範圍全部排除，回 0 列而不是 400。
func TestBackofficeExclusionComesBeforeRowLimit(t *testing.T) {
	midnight := time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)
	targets := []string{"memory-card", "memory-module", "ssd", "refurb", "gpu-boss"}
	s := store.NewMemory()
	for m := range 1440 { // 1,440 分鐘 × 5 種 × 2 個部署版本 = 14,400 列，全是補位 bot
		at := midnight.Add(time.Duration(m)*time.Minute + 10*time.Second)
		g := newGame(at.Add(20 * time.Second))
		for i, target := range targets {
			g.build = "b1"
			g.shot(0, uint32(i+1), at, at, 1, 0, target)
			g.build = "b2"
			g.shot(1, uint32(i+1), at, at, 1, 0, target)
		}
		if err := s.SaveMatch(t.Context(), g.m); err != nil {
			t.Fatal(err)
		}
	}
	day := func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = ms(midnight), ms(midnight.Add(24*time.Hour)) }
	req := request(both(day, minutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_BUILD_VERSION), backofficeShape))
	svc := NewService(s, "b1", noon)
	if _, err := svc.query(t.Context(), req, false); !errors.Is(err, errTooManyRows) {
		t.Fatalf("不排除時應是 TOO_MANY_ROWS，得 %v", err)
	}
	res, err := svc.query(t.Context(), req, true)
	if err != nil {
		t.Fatalf("backoffice 範圍排除之後沒有列，不該超過上限：%v", err)
	}
	if len(res.GetEconomyRows()) != 0 || len(res.GetOperationsRows()) != 0 {
		t.Errorf("補位 bot 的列應全部排除，得經濟 %d、營運 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()))
	}
}
