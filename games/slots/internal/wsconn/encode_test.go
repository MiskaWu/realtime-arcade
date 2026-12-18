package wsconn

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/roundwin"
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
	sumsToTotal(t, round(r))
	r.Subs = nil
	if got := round(r); len(got.GetFreeSpins()) != 0 {
		t.Errorf("沒有免費遊戲的局帶了 %d 轉", len(got.GetFreeSpins()))
	}
}

// game-rules §9.2、engine.md §11：鎖定重轉的局帶著基本局的面額（values）與每一轉的面額（free_spins 的 values，沒有停點、盤面與贏分）；
// 沒有面額的局兩處都是空的，舊用戶端忽略也不會錯。
func TestRoundCarriesValues(t *testing.T) {
	t.Parallel()
	r := &settle.Round{
		ID: "r2", Title: "neon-geode", LineBet: 1, TotalBet: 25, Stops: []int{1, 2, 3, 4, 5}, Window: []string{"CLUSTER", "ACE"},
		Wins:     []settle.Win{{Symbol: "CLUSTER", Count: 2, Multiplier: 75, Amount: 75}},
		Values:   []int64{50, 0},
		Subs:     []settle.Sub{{Index: 1, Values: []int64{50, 0}}, {Index: 2, Values: []int64{50, 25}}},
		TotalWin: 75, At: time.UnixMilli(2),
	}
	got := round(r)
	if !slices.Equal(got.GetValues(), []int64{50, 0}) || len(got.GetFreeSpins()) != 2 {
		t.Fatalf("局訊息的面額 %v、%d 轉", got.GetValues(), len(got.GetFreeSpins()))
	}
	sumsToTotal(t, got)
	if f := got.GetFreeSpins()[1]; f.GetIndex() != 2 || !slices.Equal(f.GetValues(), []int64{50, 25}) || len(f.GetStops()) != 0 || len(f.GetWindow()) != 0 || len(f.GetWins()) != 0 {
		t.Errorf("第 2 轉 %v", f)
	}
	r.Values, r.Subs = nil, nil
	if got := round(r); len(got.GetValues()) != 0 || len(got.GetFreeSpins()) != 0 {
		t.Errorf("沒有面額的局帶了 %v、%d 轉", got.GetValues(), len(got.GetFreeSpins()))
	}
}

// game-rules §9.4：有收集條的局帶局前、局後、花蜜數與付出（局前的上一局是前一局、局後的是這一局）；
// 沒有收集條的局四個欄位都沒有，舊用戶端忽略也不會錯。
func TestRoundCarriesMeter(t *testing.T) {
	t.Parallel()
	r := &settle.Round{
		ID: "r3", Title: "neon-hive", LineBet: 10, TotalBet: 250, Stops: []int{1, 2, 3, 4, 5}, Window: []string{"NECTAR", "ACE"},
		TotalWin: 672, At: time.UnixMilli(3),
		MeterBefore: &settle.Meter{Cells: 17, Banked: 512, Last: "r2"}, MeterAfter: &settle.Meter{Last: "r3"}, MeterDrops: 2, MeterPaid: 672,
	}
	got := round(r)
	if !proto.Equal(got.GetMeterBefore(), &pb.Meter{Cells: 17, Banked: 512, LastRoundId: "r2"}) || !proto.Equal(got.GetMeterAfter(), &pb.Meter{LastRoundId: "r3"}) ||
		got.GetMeterDrops() != 2 || got.GetMeterPaid() != 672 || got.GetTotalWin() != 672 {
		t.Fatalf("局訊息的收集條 %v、%v、%d、%d", got.GetMeterBefore(), got.GetMeterAfter(), got.GetMeterDrops(), got.GetMeterPaid())
	}
	sumsToTotal(t, got)
	r.MeterBefore, r.MeterAfter, r.MeterDrops, r.MeterPaid = nil, nil, 0, 0
	if got := round(r); got.MeterBefore != nil || got.MeterAfter != nil || got.MeterDrops != 0 || got.MeterPaid != 0 {
		t.Errorf("沒有收集條的局帶了 %v、%v、%d、%d", got.MeterBefore, got.MeterAfter, got.MeterDrops, got.MeterPaid)
	}
}

// sumsToTotal：局訊息的贏分明細照用戶端的加法（roundwin.Sum）加起來等於總贏分。bot 與演練日拿這個加總對帳，
// 伺服器送出的局對不上就是兩邊對總贏分的組成看法不同（L-1608）。
func sumsToTotal(t *testing.T, r *pb.Round) {
	t.Helper()
	if got := roundwin.Sum(r); got != r.GetTotalWin() {
		t.Errorf("贏分明細加總 %d ≠ 總贏分 %d", got, r.GetTotalWin())
	}
}

// game-rules §9.4：Welcome 帶目前的收集條（重新整理、重連後畫面從它恢復），空的收集條也要帶（0 格和「沒有收集條」不同）；
// 沒有收集條的款式沒有這個欄位。
func TestWelcomeCarriesMeter(t *testing.T) {
	t.Parallel()
	st := settle.State{Account: settle.Account{Balance: 100, Meter: settle.Meter{Cells: 5, Banked: 40, Last: "r9"}}}
	if got := welcome(st, settle.Info{Meter: true}).GetMeter(); !proto.Equal(got, &pb.Meter{Cells: 5, Banked: 40, LastRoundId: "r9"}) {
		t.Errorf("Welcome 的收集條 %v", got)
	}
	if got := welcome(settle.State{}, settle.Info{Meter: true}).Meter; got == nil || got.GetCells() != 0 {
		t.Errorf("空的收集條沒帶：%v", got)
	}
	if got := welcome(st, settle.Info{}).Meter; got != nil {
		t.Errorf("沒有收集條的款式帶了 %v", got)
	}
}
