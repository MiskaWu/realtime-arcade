package opsstats

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

var (
	taipei = time.FixedZone("Asia/Taipei", 8*60*60)
	noon   = time.Date(2026, 12, 10, 12, 0, 0, 0, taipei)
)

// hms 是台北 12:mm:ss；ms 是 Unix 毫秒。
func hms(m, s int) time.Time {
	return noon.Add(time.Duration(m)*time.Minute + time.Duration(s)*time.Second)
}
func ms(t time.Time) int64 { return t.UnixMilli() }

// game 組一場的營運紀錄：humans 列出真人坐的座位，其餘是補位 bot。所有紀錄的部署版本預設 b1。
type game struct {
	m     *store.Match
	build string
}

func newGame(end time.Time, humans ...uint8) *game {
	g := &game{m: &store.Match{ID: ids.UUID(), RulesVersion: 1, StartedAt: end.Add(-90 * time.Second), EndedAt: end}, build: "b1"}
	for _, s := range humans {
		g.m.Players[s].PlayerID = ids.UUID()
	}
	for i := range g.m.Players {
		g.m.Players[i].Seat = uint8(i)
	}
	return g
}

func (g *game) entry(seat uint8, seq uint32, at time.Time, k opsrec.EntryKind, amount uint64) *game {
	g.m.Ops.Ledger = append(g.m.Ops.Ledger, opsrec.LedgerEntry{Seat: seat, ClientSeq: seq, AtMS: ms(at), Kind: k, Amount: amount, Build: g.build})
	return g
}

func (g *game) settle(seat uint8, seq uint32, at time.Time, bet, payout uint64, target string) *game {
	g.m.Ops.Settlements = append(g.m.Ops.Settlements, opsrec.Settlement{Seat: seat, ClientSeq: seq, AtMS: ms(at), Bet: bet, Payout: payout, Target: target, Build: g.build})
	return g
}

func (g *game) refundRec(seat uint8, seq uint32, at time.Time, amount uint64) *game {
	g.m.Ops.Refunds = append(g.m.Ops.Refunds, opsrec.Refund{Seat: seat, ClientSeq: seq, AtMS: ms(at), Amount: amount, Build: g.build})
	return g
}

// shot 是一發照寫入路徑走完的命中：開火時押注分錄，命中時結算紀錄加一筆結果分錄（有派彩是派彩，沒有是輸）。
func (g *game) shot(seat uint8, seq uint32, fire, hit time.Time, bet, payout uint64, target string) *game {
	g.entry(seat, seq, fire, opsrec.EntryWager, bet).settle(seat, seq, hit, bet, payout, target)
	if payout > 0 {
		return g.entry(seat, seq, hit, opsrec.EntryPayout, payout)
	}
	return g.entry(seat, seq, hit, opsrec.EntryLose, bet)
}

// refund 是一發照寫入路徑走完的退款：開火時押注分錄，退款時退款紀錄加一筆純退款分錄。
func (g *game) refund(seat uint8, seq uint32, fire, at time.Time, bet uint64) *game {
	return g.entry(seat, seq, fire, opsrec.EntryWager, bet).refundRec(seat, seq, at, bet).entry(seat, seq, at, opsrec.EntryRefund, bet)
}

func storeOf(t *testing.T, games ...*game) *store.Memory {
	t.Helper()
	s := store.NewMemory()
	for _, g := range games {
		if err := s.SaveMatch(t.Context(), g.m); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// amountGame：一場，座位 0 是真人、座位 1 是補位 bot，五發命中（擊殺、未擊殺、假貨、跨分鐘的擊殺、bot 擊殺 Boss）與兩發退款（逾時、局終）。
// 手算：押注 2+5+1+2+1 = 11、派彩 4+10+100 = 114、結算 5 筆、退款 2+1 = 3；帳本押注 14、派彩 114、退款 3；押注平方和 4+25+1+4+1 = 35。
func amountGame() *game {
	return newGame(hms(1, 30), 0).
		shot(0, 1, hms(0, 9), hms(0, 10), 2, 4, "memory-card").
		shot(0, 2, hms(0, 19), hms(0, 20), 5, 0, "ssd").
		shot(0, 3, hms(0, 29), hms(0, 30), 1, 0, "refurb").
		shot(0, 5, hms(0, 58), hms(1, 1), 2, 10, "memory-module").
		shot(1, 1, hms(0, 39), hms(0, 40), 1, 100, "gpu-boss").
		refund(0, 4, hms(0, 55), hms(1, 10), 2).
		refund(1, 2, hms(1, 25), hms(1, 30), 1)
}

func amountStore(t *testing.T) *store.Memory { t.Helper(); return storeOf(t, amountGame()) }

// request 是 12:00–12:10 整段一桶、不分組的查詢，mod 再調整。
func request(mod func(*pb.QueryStatsRequest)) *pb.QueryStatsRequest {
	r := &pb.QueryStatsRequest{InterfaceVersion: InterfaceVersion, FromUnixMs: ms(noon), ToUnixMs: ms(hms(10, 0)), Bucket: pb.Bucket_BUCKET_ALL}
	if mod != nil {
		mod(r)
	}
	return r
}

func both(mods ...func(*pb.QueryStatsRequest)) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) {
		for _, m := range mods {
			m(r)
		}
	}
}

func minutes(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket_BUCKET_MINUTE }

func groupBy(d ...pb.Dimension) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) { r.GroupBy = d }
}

func filter(f *pb.DimensionFilter) func(*pb.QueryStatsRequest) {
	return func(r *pb.QueryStatsRequest) { r.Filter = f }
}

func query(t *testing.T, s Reader, mod func(*pb.QueryStatsRequest)) *pb.QueryStatsResponse {
	t.Helper()
	res, err := NewService(s, "b1", noon).Query(t.Context(), request(mod), opsmetrics.Exclusion{})
	if err != nil {
		t.Fatalf("查詢失敗：%v", err)
	}
	return res
}

func queryErr(t *testing.T, s Reader, mod func(*pb.QueryStatsRequest)) *opsmetrics.Error {
	t.Helper()
	_, err := NewService(s, "b1", noon).Query(t.Context(), request(mod), opsmetrics.Exclusion{})
	var e *opsmetrics.Error
	if !errors.As(err, &e) {
		t.Fatalf("應回 *opsmetrics.Error，得 %v", err)
	}
	return e
}

// opsTotal 是營運列某個值的總和；minute ≥ 0 時只算那一分鐘。
func opsTotal(res *pb.QueryStatsResponse, minute int, f func(*pb.OperationsValues) uint64) uint64 {
	var n uint64
	for _, r := range res.GetOperationsRows() {
		if minute < 0 || r.GetBucketStartUnixMs() == ms(hms(minute, 0)) {
			n += f(r.GetValues())
		}
	}
	return n
}

func dups(v *pb.OperationsValues) uint64 { return v.GetDuplicateSettlements() }

// failingReader 模擬資料庫掛掉。
type failingReader struct{}

func (failingReader) EachOpsMatch(context.Context, int64, int64, func(*store.OpsMatch) error) (int64, error) {
	return 0, errors.New("資料庫掛了")
}
