package opsstats

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var taipei = time.FixedZone("Asia/Taipei", 8*3600)

// noon 是台北 2026-12-10 12:00；測試的時刻都寫成「12:mm:ss」相對它。
var noon = time.Date(2026, 12, 10, 12, 0, 0, 0, taipei)

// hms 是台北 12:mm:ss。
func hms(minute, second int) time.Time {
	return noon.Add(time.Duration(minute)*time.Minute + time.Duration(second)*time.Second)
}

func ms(t time.Time) int64 { return t.UnixMilli() }

const (
	alice, bob, carol ledger.PlayerID = "alice", "bob", "carol"
	botD1A            ledger.PlayerID = "bot.d1.a.1"
	botD1B            ledger.PlayerID = "bot.d1.b.2"
	botD2A            ledger.PlayerID = "bot.d2.a.3"
)

// testPlayers：「bot.<演練>.<族群>.<編號>」是 bot，其餘是真人。正式的玩家維度現在全部是真人（Humans），
// 測試要有 bot 才分得出列。
type testPlayers struct{}

func (testPlayers) Dims(p ledger.PlayerID) PlayerDims {
	parts := strings.SplitN(string(p), ".", 4)
	if len(parts) == 4 && parts[0] == "bot" {
		return PlayerDims{Bot: true, Drill: parts[1], Cohort: parts[2]}
	}
	return PlayerDims{}
}

// fixture 是一份統計紀錄加上它的時鐘；寫入的順序照正式路徑：帳本先寫分錄，牌桌後寫紀錄。
type fixture struct {
	t   *testing.T
	j   *Journal
	now time.Time
	n   int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, now: noon}
	f.j = NewJournal("b1", 0, func() time.Time { return f.now }, testPlayers{})
	return f
}

// wager 是一注。
type wager struct {
	round string
	p     ledger.PlayerID
	id    ledger.BetID
	area  rules.Area
	stake int64
}

func (w wager) ref() ledger.Ref { return ledger.Ref{Player: w.p, Bet: w.id} }

func (w wager) entry(k sim.Kind, amount int64) ledger.Entry {
	return ledger.Entry{Ref: w.ref(), Round: ledger.RoundID(w.round), Area: w.area, Kind: k, Amount: amount}
}

// bet：扣款生效（帳本寫押注分錄），牌桌記下收下；時刻都是 now。
func (f *fixture) bet(round string, p ledger.PlayerID, area rules.Area, stake int64) wager {
	f.n++
	w := wager{round: round, p: p, id: ledger.BetID(fmt.Sprintf("%032x", f.n)), area: area, stake: stake}
	f.j.Posted(w.entry(sim.KindBet, stake))
	f.j.Accepted(round, p, w.id, f.now)
	return w
}

// results 是這幾注在結果 o 下的結算。
func (f *fixture) results(o rules.Outcome, ws []wager) []table.SettledBet {
	f.t.Helper()
	out := make([]table.SettledBet, 0, len(ws))
	for _, w := range ws {
		st, err := sim.Settle(w.area, w.stake, o)
		if err != nil {
			f.t.Fatal(err)
		}
		out = append(out, table.SettledBet{Player: w.p, Bet: w.id, Area: w.area, Stake: w.stake, Kind: st.Kind, Return: st.Return()})
	}
	return out
}

// settle：帳本逐注寫結果分錄（時刻 now），牌桌在全部了結後寫一筆結算紀錄（時刻 dealt：發完牌）。
func (f *fixture) settle(dealt time.Time, o rules.Outcome, ws ...wager) {
	f.t.Helper()
	bets := f.results(o, ws)
	for i, w := range ws {
		f.j.Posted(w.entry(bets[i].Kind, bets[i].Return))
	}
	f.j.Settled(ws[0].round, dealt, bets)
}

// refund：帳本寫純退款分錄（時刻 now）。
func (f *fixture) refund(w wager) { f.j.Posted(w.entry(sim.KindRefund, w.stake)) }

// request 是預設的查詢：12:00 到 12:10、BUCKET_ALL、不分組；mod 改它。
func request(mod func(*pb.QueryStatsRequest)) *pb.QueryStatsRequest {
	r := &pb.QueryStatsRequest{InterfaceVersion: InterfaceVersion, FromUnixMs: ms(hms(0, 0)), ToUnixMs: ms(hms(10, 0)), Bucket: pb.Bucket_BUCKET_ALL}
	if mod != nil {
		mod(r)
	}
	return r
}

func (f *fixture) query(mod func(*pb.QueryStatsRequest)) *pb.QueryStatsResponse {
	f.t.Helper()
	res, err := NewService(f.j, "b1", noon).Query(f.t.Context(), request(mod), opsmetrics.Exclusion{})
	if err != nil {
		f.t.Fatalf("查詢被拒：%v", err)
	}
	return res
}

func (f *fixture) queryErr(mod func(*pb.QueryStatsRequest)) *opsmetrics.Error {
	f.t.Helper()
	res, err := NewService(f.j, "b1", noon).Query(f.t.Context(), request(mod), opsmetrics.Exclusion{})
	var e *opsmetrics.Error
	if !errors.As(err, &e) {
		f.t.Fatalf("應該被拒（*opsmetrics.Error），得回應 %v、錯誤 %v", res, err)
	}
	if res != nil {
		f.t.Fatalf("被拒時不得帶部分結果，得 %v", res)
	}
	return e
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

// econSum 把經濟列逐列相加（不同玩家數不能相加，不在這裡）。
type econSum struct {
	wager, payout, refund int64
	settlements           uint64
	sq                    float64
}

func econTotal(rows []*pb.EconomyRow) econSum {
	var s econSum
	for _, r := range rows {
		v := r.GetValues()
		s.wager += v.GetWagerTotal()
		s.payout += v.GetPayoutTotal()
		s.refund += v.GetRefundTotal()
		s.settlements += v.GetSettlements()
		s.sq += v.GetEventWagerSqSum()
	}
	return s
}

// opsSum 把營運列逐列相加：局數、重複結算、三個帳本值。
type opsSum struct {
	rounds, dups                      uint64
	ledgerWager, ledgerPayout, refund int64
}

func opsTotal(rows []*pb.OperationsRow) opsSum {
	var s opsSum
	for _, r := range rows {
		v := r.GetValues()
		s.rounds += v.GetRounds()
		s.dups += v.GetDuplicateSettlements()
		s.ledgerWager += v.GetLedgerWagerTotal()
		s.ledgerPayout += v.GetLedgerPayoutTotal()
		s.refund += v.GetLedgerRefundTotal()
	}
	return s
}

// byMinute 把每一列依分鐘桶（相對 12:00 的分鐘數）分開。
func econByMinute(res *pb.QueryStatsResponse) map[int]econSum {
	out := map[int]econSum{}
	for _, r := range res.GetEconomyRows() {
		m := int((r.GetBucketStartUnixMs() - ms(noon)) / minuteMS)
		s := econTotal([]*pb.EconomyRow{r})
		cur := out[m]
		cur.wager, cur.payout, cur.refund = cur.wager+s.wager, cur.payout+s.payout, cur.refund+s.refund
		cur.settlements += s.settlements
		cur.sq += s.sq
		out[m] = cur
	}
	return out
}

func opsByMinute(res *pb.QueryStatsResponse) map[int]opsSum {
	out := map[int]opsSum{}
	for _, r := range res.GetOperationsRows() {
		m := int((r.GetBucketStartUnixMs() - ms(noon)) / minuteMS)
		s := opsTotal([]*pb.OperationsRow{r})
		cur := out[m]
		cur.rounds, cur.dups = cur.rounds+s.rounds, cur.dups+s.dups
		cur.ledgerWager, cur.ledgerPayout, cur.refund = cur.ledgerWager+s.ledgerWager, cur.ledgerPayout+s.ledgerPayout, cur.refund+s.refund
		out[m] = cur
	}
	return out
}

// only 回傳唯一一列經濟列的值；不是剛好一列就失敗。
func only(t *testing.T, res *pb.QueryStatsResponse) *pb.EconomyValues {
	t.Helper()
	if n := len(res.GetEconomyRows()); n != 1 {
		t.Fatalf("應該剛好一列經濟列，得 %d 列：%v", n, res.GetEconomyRows())
	}
	return res.GetEconomyRows()[0].GetValues()
}

// diffs 是三個對帳差額（SPEC §6.3）：押注、派彩、退款。
func diffs(e econSum, o opsSum) [3]int64 {
	return [3]int64{e.wager + e.refund - o.ledgerWager, e.payout - o.ledgerPayout, e.refund - o.refund}
}
