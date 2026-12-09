package wsconn

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// game-rules §9.1：局訊息帶著免費遊戲的每一轉（轉次、停點、盤面、贏分）；沒有免費遊戲的局 free_spins 是空的。
func TestRoundCarriesFreeSpins(t *testing.T) {
	t.Parallel()
	win := settle.Win{Symbol: "DIAMOND", Count: 5, Multiplier: 7200, Amount: 14400}
	r := &settle.Round{
		ID: "r1", Title: "neon-quarry", LineBet: 2, TotalBet: 50, Stops: []int{4, 24, 7, 28, 6}, Window: []string{"QUEEN"},
		Wins:     []settle.Win{{Symbol: "QUEEN", Count: 3, Multiplier: 3, Amount: 6}, {Symbol: "CART", Count: 3, Multiplier: 125, Amount: 250}},
		Subs:     []settle.Sub{{Index: 1, Stops: []int{28, 5, 3, 22, 13}, Window: []string{"DIAMOND"}}, {Index: 2, Stops: []int{7, 18, 8, 34, 6}, Window: []string{"RUBY"}, Wins: []settle.Win{win}}},
		TotalWin: 14656, At: time.UnixMilli(1),
	}
	want := &pb.Round{
		RoundId: "r1", TitleId: "neon-quarry", Version: version(r.Version), LineBet: 2, TotalBet: 50, Commit: hexOf(r.Commit),
		Stops: []int32{4, 24, 7, 28, 6}, Window: []string{"QUEEN"},
		Wins: []*pb.Win{{Symbol: "QUEEN", Count: 3, Multiplier: 3, Amount: 6}, {Symbol: "CART", Count: 3, Multiplier: 125, Amount: 250}},
		FreeSpins: []*pb.FreeSpin{
			{Index: 1, Stops: []int32{28, 5, 3, 22, 13}, Window: []string{"DIAMOND"}, Wins: []*pb.Win{}},
			{Index: 2, Stops: []int32{7, 18, 8, 34, 6}, Window: []string{"RUBY"}, Wins: []*pb.Win{{Symbol: "DIAMOND", Count: 5, Multiplier: 7200, Amount: 14400}}},
		},
		TotalWin: 14656, TimeMs: 1,
	}
	if got := round(r); !proto.Equal(got, want) {
		t.Errorf("局訊息\n%v\n應為\n%v", got, want)
	}
	r.Subs = nil
	if got := round(r); len(got.GetFreeSpins()) != 0 {
		t.Errorf("沒有免費遊戲的局帶了 %d 轉", len(got.GetFreeSpins()))
	}
}
