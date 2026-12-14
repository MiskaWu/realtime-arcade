package opsstats

import (
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 驗收 B1：營運後台範圍的查詢，外殼帶「排除演練編號為空的紀錄」（platform/opsmetrics/SPEC.md §2）：真人與補位 bot
// 在累加之前就排除，經濟與營運兩組列都是，數字裡也沒有它們。零值的排除條件（internal 範圍）照常算進去。
func TestBackofficeExcludesEmptyDrill(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	const fill ledger.PlayerID = "bot..fill.9" // 補位 bot：演練編號是空的
	f.j.players = withFill{fill}               // 百家樂沒有補位 bot（演練登入一定帶演練編號），外殼的排除條件只能用測試的維度驗
	ws := []wager{
		f.bet("r1", alice, rules.AreaPlayer, 100),
		f.bet("r1", botD1A, rules.AreaBanker, 200),
		f.bet("r1", fill, rules.AreaPlayer, 300),
	}
	f.settle(hms(1, 0), rules.PlayerWins, ws...)
	bots := func(r *pb.QueryStatsRequest) {
		r.Filter = &pb.DimensionFilter{PlayerKind: bot}
		r.GroupBy = []pb.Dimension{pb.Dimension_DIMENSION_DRILL_ID}
	}
	svc := NewService(f.j, "b1", noon)
	type got struct {
		econ, ops []string
		wager     int64
		ledger    int64
	}
	read := func(res *pb.QueryStatsResponse) got {
		var g got
		for _, r := range res.GetEconomyRows() {
			g.econ = append(g.econ, r.GetDimensions().GetDrillId())
			g.wager += r.GetValues().GetWagerTotal()
		}
		for _, r := range res.GetOperationsRows() {
			g.ops = append(g.ops, r.GetDimensions().GetDrillId())
			g.ledger += r.GetValues().GetLedgerWagerTotal()
		}
		return g
	}
	check := func(what string, g got, drills []string, wager int64) {
		t.Helper()
		if !slices.Equal(g.econ, drills) || !slices.Equal(g.ops, drills) || g.wager != wager || g.ledger != wager {
			t.Fatalf("%s：經濟列 %q、營運列 %q、押注 %d、帳本押注 %d；要列 %q、押注 %d", what, g.econ, g.ops, g.wager, g.ledger, drills, wager)
		}
	}
	res, err := svc.query(request(bots), false)
	if err != nil {
		t.Fatal(err)
	}
	check("不排除", read(res), []string{"", "d1"}, 500)
	if res, err = svc.query(request(bots), true); err != nil {
		t.Fatal(err)
	}
	check("排除演練編號為空", read(res), []string{"d1"}, 200)
	// 公開的介面：零值的排除條件等於不排除。
	if res, err = svc.Query(t.Context(), request(bots), opsmetrics.Exclusion{}); err != nil {
		t.Fatal(err)
	}
	check("零值的排除條件", read(res), []string{"", "d1"}, 500)
	var _ opsmetrics.Backend = svc
}

// withFill 是正式的玩家維度，外加一位演練編號為空的 bot（補位 bot 的形狀；SPEC §2 的排除條件要排的就是它）。
type withFill struct{ fill ledger.PlayerID }

func (w withFill) Dims(p ledger.PlayerID) PlayerDims {
	if p == w.fill {
		return PlayerDims{Bot: true, Cohort: "fill"}
	}
	return FromPlayerID{}.Dims(p)
}
