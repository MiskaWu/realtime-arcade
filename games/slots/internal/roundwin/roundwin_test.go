package roundwin_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/roundwin"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// 總贏分的組成（game-rules §9.1–§9.4，settle.Round.TotalWin）：基本局的每一筆、追加流程每一轉的每一筆，再加收集條滿格的付出。
func TestSum(t *testing.T) {
	t.Parallel()
	w := func(amounts ...int64) []*pb.Win {
		out := make([]*pb.Win, len(amounts))
		for i, a := range amounts {
			out[i] = &pb.Win{Amount: a}
		}
		return out
	}
	cases := []struct {
		name string
		r    *pb.Round
		want int64
	}{
		{"沒有局", nil, 0},
		{"沒有贏分", &pb.Round{}, 0},
		{"基本局的每一筆", &pb.Round{Wins: w(5, 7)}, 12},
		{"追加流程的每一轉（沒中的那一轉是空的）", &pb.Round{Wins: w(5), FreeSpins: []*pb.FreeSpin{{Index: 1}, {Index: 2, Wins: w(30, 2)}}}, 37},
		{"只有收集條的付出（滿格那一局判獎沒有贏分）", &pb.Round{MeterPaid: 152}, 152},
		{"三項都有", &pb.Round{Wins: w(4), FreeSpins: []*pb.FreeSpin{{Index: 1, Wins: w(30)}}, MeterPaid: 152}, 186},
	}
	for _, c := range cases {
		if got := roundwin.Sum(c.r); got != c.want {
			t.Errorf("%s：%d，應為 %d", c.name, got, c.want)
		}
	}
}
