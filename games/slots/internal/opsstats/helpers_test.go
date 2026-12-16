package opsstats

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var taipei = time.FixedZone("Asia/Taipei", 8*3600)

// noon 是台北 2026-12-09 12:00；測試的時刻都寫成「12:mm:ss」相對它。
var noon = time.Date(2026, 12, 9, 12, 0, 0, 0, taipei)

// hms 是台北 12:mm:ss。
func hms(minute, second int) time.Time {
	return noon.Add(time.Duration(minute)*time.Minute + time.Duration(second)*time.Second)
}

func ms(t time.Time) int64 { return t.UnixMilli() }

// rid 是第 n 個局號（小寫 UUID）。
func rid(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// 玩家：訪客是 UUID（真人），演練 bot 是「bot.<演練>.<族群>.<UUID>」（drill.NewPlayer）。
const (
	human1 = "6f1c2a3b-0000-4000-8000-000000000001"
	human2 = "6f1c2a3b-0000-4000-8000-000000000002"
	botD1A = "bot.d1.a.6f1c2a3b-0000-4000-8000-000000000003"
	botD1B = "bot.d1.b.6f1c2a3b-0000-4000-8000-000000000004"
	botD2A = "bot.d2.a.6f1c2a3b-0000-4000-8000-000000000005"
	botD2X = "bot.d2.a.6f1c2a3b-0000-4000-8000-000000000006"
)

// spin 是一局：局紀錄加上結算寫下的分錄。
type spin struct {
	player, title, version string
	id                     string
	at                     time.Time
	bet, win               int64
	bank                   []int64 // 收集條的存量：局前、局後（第五款）；沒有收集條的款式是 nil
}

func (s spin) round() *settle.Round {
	r := &settle.Round{ID: s.id, Title: s.title, Version: settle.Version{ID: s.version}, TotalBet: s.bet, TotalWin: s.win, At: s.at}
	if s.bank != nil {
		r.MeterBefore, r.MeterAfter = &settle.Meter{Banked: s.bank[0]}, &settle.Meter{Banked: s.bank[1]}
	}
	return r
}

// ret 是這一局的回報（SPEC §6.1、engine.md §5.8）：判獎贏分加這一局存入的值。總贏分含滿格的付出，
// 付出等於局前存量加這一局存入、局後歸零，所以回報 = 總贏分 + 局後存量 − 局前存量；沒有收集條的局等於總贏分。
func (s spin) ret() int64 {
	if s.bank == nil {
		return s.win
	}
	return s.win + s.bank[1] - s.bank[0]
}

// wager、payout 是結算寫下的兩種分錄（settle 的 entries：押注一筆，有贏分再一筆派彩，帳戶名稱照 playerAccount、houseAccount）。
func (s spin) wager() settle.Entry {
	return settle.Entry{From: "player/" + s.player, To: "house/" + s.title, Amount: s.bet, Round: s.id, At: s.at}
}

func (s spin) payout() settle.Entry {
	return settle.Entry{From: "house/" + s.title, To: "player/" + s.player, Amount: s.win, Round: s.id, At: s.at}
}

func (s spin) entries() []settle.Entry {
	out := []settle.Entry{s.wager()}
	if s.win > 0 {
		out = append(out, s.payout())
	}
	return out
}

func (s spin) record(j *Journal) { j.Record(s.player, s.round(), s.entries()) }

// request 是預設的查詢：12:00 到 12:10、BUCKET_ALL、不分組；mod 改它。
func request(mod func(*pb.QueryStatsRequest)) *pb.QueryStatsRequest {
	r := &pb.QueryStatsRequest{InterfaceVersion: InterfaceVersion, FromUnixMs: ms(hms(0, 0)), ToUnixMs: ms(hms(10, 0)), Bucket: pb.Bucket_BUCKET_ALL}
	if mod != nil {
		mod(r)
	}
	return r
}

func query(t *testing.T, j *Journal, mod func(*pb.QueryStatsRequest)) *pb.QueryStatsResponse {
	t.Helper()
	res, err := NewService(j, "b1", noon, nil).query(request(mod), false)
	if err != nil {
		t.Fatalf("查詢被拒：%v", err)
	}
	return res
}

func queryErr(t *testing.T, j *Journal, mod func(*pb.QueryStatsRequest)) *opsmetrics.Error {
	t.Helper()
	res, err := NewService(j, "b1", noon, nil).query(request(mod), false)
	var e *opsmetrics.Error
	if !errors.As(err, &e) {
		t.Fatalf("應該被拒（*Error），得回應 %v、錯誤 %v", res, err)
	}
	if res != nil {
		t.Fatalf("被拒時不得帶部分結果，得 %v", res)
	}
	return e
}

// top 是查詢範圍兩端的上限 2^53 毫秒（game-rules §17）。
const top = int64(1) << 53

// extremes 是兩端都對齊分鐘、差值超過 int64 的範圍（-9×10^18 到 9×10^18 毫秒）。
func extremes(b pb.Bucket) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, -9e18, 9e18 }
}

func groupBy(d ...pb.Dimension) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) { r.GroupBy = d }
}

// minutes 改成分鐘桶。
func minutes(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket_BUCKET_MINUTE }

func both(fs ...func(*pb.QueryStatsRequest)) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) {
		for _, f := range fs {
			f(r)
		}
	}
}

// sum 是手算的一組局。
type sum struct {
	wager, payout int64
	ret           int64 // 回報總額
	settlements   uint64
	sq            int64
	players       map[string]bool
}

func total(spins []spin, keep func(spin) bool) sum {
	s := sum{players: map[string]bool{}}
	for _, x := range spins {
		if keep != nil && !keep(x) {
			continue
		}
		s.wager += x.bet
		s.payout += x.win
		s.ret += x.ret()
		s.settlements++
		s.sq += x.bet * x.bet
		s.players[x.player] = true
	}
	return s
}

// econTotal 把經濟列逐列相加（不同玩家數不能相加，不在這裡）。
func econTotal(rows []*pb.EconomyRow) sum {
	var s sum
	for _, r := range rows {
		s.wager += r.GetValues().GetWagerTotal()
		s.payout += r.GetValues().GetPayoutTotal()
		s.ret += opsmetrics.ReturnOf(r.GetValues()) // SPEC §6 的合併規則：逐列有帶用帶的、沒帶用派彩，再相加
		s.settlements += r.GetValues().GetSettlements()
		s.sq += int64(r.GetValues().GetEventWagerSqSum())
	}
	return s
}

// opsTotal 把營運列逐列相加：局數、重複結算、三個帳本值。
type opsSum struct {
	rounds, dups                  uint64
	ledgerWager, ledgerPayout, rf int64
}

func opsTotal(rows []*pb.OperationsRow) opsSum {
	var s opsSum
	for _, r := range rows {
		v := r.GetValues()
		s.rounds += v.GetRounds()
		s.dups += v.GetDuplicateSettlements()
		s.ledgerWager += v.GetLedgerWagerTotal()
		s.ledgerPayout += v.GetLedgerPayoutTotal()
		s.rf += v.GetLedgerRefundTotal()
	}
	return s
}

// dupsByMinute 是每個分鐘桶（相對 12:00 的分鐘數）的重複結算次數。
func dupsByMinute(res *pb.QueryStatsResponse) map[int]uint64 {
	out := map[int]uint64{}
	for _, r := range res.GetOperationsRows() {
		if n := r.GetValues().GetDuplicateSettlements(); n > 0 {
			out[int((r.GetBucketStartUnixMs()-ms(noon))/minuteMS)] += n
		}
	}
	return out
}

// only 回傳唯一一列經濟列的值；不是剛好一列就失敗（不讓索引當掉整個測試行程）。
func only(t *testing.T, res *pb.QueryStatsResponse) *pb.EconomyValues {
	t.Helper()
	if n := len(res.GetEconomyRows()); n != 1 {
		t.Fatalf("應該剛好一列經濟列，得 %d 列", n)
	}
	return res.GetEconomyRows()[0].GetValues()
}

// testNow 是一般測試的統計紀錄時鐘：12:10:30，完整界線因此是 12:10（complete_test 自己控制時鐘）。
var testNow = hms(10, 30)

// newJournal 是時鐘固定在 testNow 的統計紀錄。
func newJournal(build string, limit int) *Journal {
	return NewJournal(build, limit, func() time.Time { return testNow })
}
