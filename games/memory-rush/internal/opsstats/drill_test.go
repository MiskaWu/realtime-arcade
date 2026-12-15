package opsstats

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 驗收 m-drill D4（platform/opsmetrics/SPEC.md §3）：演練登入的玩家算成那個演練的 bot（種類 BOT、演練與族群照玩家），
// 訪客是真人、補位 bot 是 fill；backoffice 範圍只剩演練那一列。三個座位押不同金額，接錯維度就對不上。
func TestDrillSeatsAreDrillBots(t *testing.T) {
	s := store.NewMemory()
	drill, human := ids.UUID(), ids.UUID()
	for _, p := range []store.Player{{ID: drill, Name: "bot", Drill: "d1", Cohort: "a"}, {ID: human, Name: "Alice"}} {
		if err := s.CreatePlayer(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	g := newGame(hms(1, 30))
	g.m.Players[0].PlayerID, g.m.Players[1].PlayerID = drill, human
	g.shot(0, 1, hms(0, 9), hms(0, 10), 2, 0, "ssd").shot(1, 1, hms(0, 9), hms(0, 10), 3, 0, "ssd").shot(2, 1, hms(0, 9), hms(0, 10), 5, 0, "ssd")
	if err := s.SaveMatch(t.Context(), g.m); err != nil {
		t.Fatal(err)
	}
	svc := NewService(s, "b1", noon)
	type who struct {
		kind          pb.PlayerKind
		drill, cohort string
	}
	wagers := func(res *pb.QueryStatsResponse) map[who]int64 {
		out := map[who]int64{}
		for _, r := range res.GetEconomyRows() {
			d := r.GetDimensions()
			out[who{d.GetPlayerKind(), d.GetDrillId(), d.GetBotCohort()}] += r.GetValues().GetWagerTotal()
		}
		return out
	}
	dims := groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID, pb.Dimension_DIMENSION_BOT_COHORT)
	all, err := svc.query(t.Context(), request(dims), false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[who]int64{
		{pb.PlayerKind_PLAYER_KIND_BOT, "d1", "a"}:      2,
		{pb.PlayerKind_PLAYER_KIND_HUMAN, "", ""}:       3,
		{pb.PlayerKind_PLAYER_KIND_BOT, "", fillCohort}: 5,
	}
	if got := wagers(all); len(got) != len(want) || got[who{pb.PlayerKind_PLAYER_KIND_BOT, "d1", "a"}] != 2 ||
		got[who{pb.PlayerKind_PLAYER_KIND_HUMAN, "", ""}] != 3 || got[who{pb.PlayerKind_PLAYER_KIND_BOT, "", fillCohort}] != 5 {
		t.Errorf("internal 範圍各身分的押注應為 %v，得 %v", want, got)
	}
	bo, err := svc.query(t.Context(), request(both(groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_BOT_COHORT), backofficeShape)), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := wagers(bo); len(got) != 1 || got[who{pb.PlayerKind_PLAYER_KIND_BOT, "d1", "a"}] != 2 {
		t.Errorf("backoffice 範圍只剩演練 d1 的 bot（押注 2），得 %v", got)
	}
}
