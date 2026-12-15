package opsstats

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 完整界線的黑箱性質測試（platform/opsmetrics/SPEC.md §4 四條性質、§9「完整界線」；記憶體儲存的過渡規則：
// 只在同一個行程的同一次開機之內）。只經 Service.Query 與統計紀錄正常的寫入觀察，時鐘由測試推。
// 每條性質各有會讓它失敗的錯誤做法（lessons L-017），TestBoundaryCatchesWrongRules 確認同一組檢查對它們會紅。

// boundaryLog 是一次情境的經過。tick 是邏輯時鐘：請求送出、回應送達、寫入生效各佔一格，用來判斷先後（性質 2、4）。
type boundaryLog struct {
	tick   int
	resps  []sentResp
	writes []applied
	final  *pb.QueryStatsResponse // 全部落定之後重跑
}

type sentResp struct {
	sent, delivered int
	at              time.Time // 讀取點的時刻（給失敗訊息）
	r               *pb.QueryStatsResponse
}

// applied 是一次寫入：在 tick 生效，歸屬時刻 at；wager 是它讓 at 那個桶的經濟押注多出的量（性質 3 檢查用，0 表示不查）。
type applied struct {
	tick  int
	at    int64
	wager int64
	what  string
}

// boundaryScenario 跑一次情境：同一個 Service、同一份統計紀錄。
//
//	12:00:10 r1 收下兩注（alice、bob）；12:00:40 發完牌，帳本了結 alice 那注，bob 那注卡住（牌桌重試）。
//	卡住期間查 4 次；12:02:10 的查詢取完快照之後、回應之前，bob 那注寫進去（r1 的結算紀錄跟著寫），
//	而且另一個查詢在這中間從頭跑完、先送達（重疊的請求）。
//	12:02:35 r2 收下一注，12:03:00 結算（發牌 12:02:58）。之後查兩次，再把時鐘往回撥 1 秒查一次。
//	12:06:00 全部落定，重跑一次。
func boundaryScenario(t *testing.T, b bounder) *boundaryLog {
	t.Helper()
	f := newFixture(t)
	s := NewService(f.j, "b1", noon)
	s.bound = b
	lg := &boundaryLog{}
	ask := func() *pb.QueryStatsResponse {
		t.Helper()
		lg.tick++
		sent, at := lg.tick, f.now
		res, err := s.Query(t.Context(), request(minutes), opsmetrics.Exclusion{})
		if err != nil {
			t.Fatalf("%s 的查詢被拒：%v", clock(ms(at)), err)
		}
		lg.tick++
		lg.resps = append(lg.resps, sentResp{sent: sent, delivered: lg.tick, at: at, r: res})
		return res
	}
	wrote := func(at time.Time, wager int64, what string) {
		lg.tick++
		lg.writes = append(lg.writes, applied{tick: lg.tick, at: ms(at), wager: wager, what: what})
	}

	dealt := hms(0, 40)
	f.now = hms(0, 10)
	w1, w2 := f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", bob, rules.AreaBanker, 200)
	wrote(dealt, 0, "r1 的兩注") // 押注歸發牌時刻（SPEC §4）
	res := f.results(rules.BankerWins, []wager{w1, w2})
	f.now = dealt
	f.j.Posted(w1.entry(res[0].Kind, res[0].Return))
	wrote(dealt, 0, "alice 那注的結果分錄")
	for _, at := range []time.Time{hms(0, 50), hms(1, 5), hms(1, 30), hms(2, 5)} {
		f.now = at
		ask()
	}

	f.now = hms(2, 10)
	armed := true
	s.step = func() {
		if !armed {
			return
		}
		armed = false
		f.j.Posted(w2.entry(res[1].Kind, res[1].Return))
		f.j.Settled("r1", dealt, res)
		wrote(dealt, 300, "bob 那注的結果分錄與 r1 的結算紀錄")
		ask() // 讀取點比外面那個晚、卻先送達
	}
	ask()
	s.step = nil

	f.now = hms(2, 35)
	w3 := f.bet("r2", carol, rules.AreaPlayer, 100)
	wrote(hms(2, 58), 0, "r2 的押注")
	f.now = hms(3, 0)
	f.settle(hms(2, 58), rules.PlayerWins, w3)
	wrote(hms(2, 58), 0, "r2 的結算")
	for _, at := range []time.Time{hms(3, 30), hms(5, 0).Add(500 * time.Millisecond), hms(4, 59).Add(500 * time.Millisecond)} {
		f.now = at
		ask()
	}

	f.now = hms(6, 0)
	res2, err := s.Query(t.Context(), request(minutes), opsmetrics.Exclusion{})
	if err != nil {
		t.Fatal(err)
	}
	lg.final = res2
	return lg
}

// violations 對一次情境的經過檢查四條性質，回傳每一處違反。
func (lg *boundaryLog) violations() []string {
	var out []string
	for i, a := range lg.resps {
		c := a.r.GetCompleteUntilUnixMs()
		// 性質 1：界線之前的桶，全部落定之後重跑相同。
		for _, b := range a.r.GetBuckets() {
			start := b.GetBucketStartUnixMs()
			if c != 0 && start+minuteMs <= c && !sameBucket(a.r, lg.final, start) {
				out = append(out, fmt.Sprintf("性質 1（重跑相同）：第 %d 個回應（%s）的界線 %s 之前的桶 %s 重跑不同", i, clock(ms(a.at)), clock(c), clock(start)))
			}
		}
		for _, w := range lg.writes {
			// 性質 2：回應送達之後生效的寫入，歸屬時刻不早於它回報的界線。
			if w.tick > a.delivered && w.at < c {
				out = append(out, fmt.Sprintf("性質 2（不會有晚到的資料）：第 %d 個回應（%s）回報 %s 之後，%s 才生效，歸屬 %s", i, clock(ms(a.at)), clock(c), w.what, clock(w.at)))
			}
			// 性質 3：回應送達之前已生效的寫入，界線越過它時回應裡一定有它。
			if w.wager > 0 && w.tick < a.delivered && w.at < c && wagerIn(a.r, w.at) < w.wager {
				out = append(out, fmt.Sprintf("性質 3（同一個讀取點）：第 %d 個回應（%s）的界線 %s 越過 %s，回應裡卻沒有它", i, clock(ms(a.at)), clock(c), w.what))
			}
		}
		// 性質 4：送出之前已送達的回應，非 0 界線不比它們早；重疊的請求不互相比較。
		for j, b := range lg.resps {
			if b.delivered < a.sent && c != 0 && c < b.r.GetCompleteUntilUnixMs() {
				out = append(out, fmt.Sprintf("性質 4（不倒退）：第 %d 個回應（%s）的界線 %s 早於先送達的第 %d 個的 %s", i, clock(ms(a.at)), clock(c), j, clock(b.r.GetCompleteUntilUnixMs())))
			}
		}
	}
	return out
}

// sameBucket：兩個回應在 start 那個桶的經濟列與營運列完全相同。
func sameBucket(a, b *pb.QueryStatsResponse, start int64) bool {
	econ := func(r *pb.QueryStatsResponse) []*pb.EconomyRow {
		return slices.DeleteFunc(slices.Clone(r.GetEconomyRows()), func(x *pb.EconomyRow) bool { return x.GetBucketStartUnixMs() != start })
	}
	ops := func(r *pb.QueryStatsResponse) []*pb.OperationsRow {
		return slices.DeleteFunc(slices.Clone(r.GetOperationsRows()), func(x *pb.OperationsRow) bool { return x.GetBucketStartUnixMs() != start })
	}
	return slices.EqualFunc(econ(a), econ(b), func(x, y *pb.EconomyRow) bool { return proto.Equal(x, y) }) &&
		slices.EqualFunc(ops(a), ops(b), func(x, y *pb.OperationsRow) bool { return proto.Equal(x, y) })
}

// wagerIn 是 at 所在分鐘桶的經濟押注合計。
func wagerIn(r *pb.QueryStatsResponse, at int64) int64 {
	var sum int64
	for _, x := range r.GetEconomyRows() {
		if x.GetBucketStartUnixMs() == at-at%minuteMs {
			sum += x.GetValues().GetWagerTotal()
		}
	}
	return sum
}

// clock 把 Unix 毫秒寫成台北的 15:04:05.000。
func clock(at int64) string { return time.UnixMilli(at).In(taipei).Format("15:04:05.000") }

// 驗收 C1–C4：正式的做法四條性質都不違反，而且界線停在卡住的那一手之前、落定之後往前走。
func TestBoundaryProperties(t *testing.T) {
	t.Parallel()
	lg := boundaryScenario(t, &memBound{})
	if v := lg.violations(); len(v) > 0 {
		t.Fatalf("違反：\n%s", strings.Join(v, "\n"))
	}
	got := make([]string, 0, len(lg.resps)+1)
	for _, a := range lg.resps {
		got = append(got, clock(a.r.GetCompleteUntilUnixMs()))
	}
	got = append(got, clock(lg.final.GetCompleteUntilUnixMs()))
	want := []string{
		"12:00:00.000",                                 // 12:00:50：對齊到分鐘
		"12:00:10.000", "12:00:10.000", "12:00:10.000", // 卡住期間停在那一手最早的紀錄
		"12:02:00.000", // 重疊的查詢：取快照時那一手已經寫進去
		"12:00:10.000", // 外面那個：讀取點在寫入之前，不借用先送達的界線
		"12:03:00.000", "12:05:00.000",
		"12:05:00.000", // 時鐘往回撥 1 秒：不倒退
		"12:06:00.000",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("界線依序是 %v，應為 %v", got, want)
	}
}

// rule 是沒有記憶的界線做法：測試用的錯誤做法都是它。
type rule func(j *Journal, v *view) int64

func (rule) before() int64                              { return 0 }
func (r rule) bound(j *Journal, v *view, _ int64) int64 { return r(j, v) }

// lateMax 記最大值，卻在取快照之後才讀它。
type lateMax struct{ memBound }

func (*lateMax) before() int64 { return 0 }
func (b *lateMax) bound(j *Journal, v *view, _ int64) int64 {
	return b.memBound.bound(j, v, b.memBound.before())
}

// 驗收 C5：每個錯誤做法都讓它要抓的那幾條性質紅；四條性質各至少有一個錯誤做法接住（SPEC §9）。
func TestBoundaryCatchesWrongRules(t *testing.T) {
	t.Parallel()
	floor := func(v *view) int64 { return v.now - v.now%minuteMs }
	cases := []struct {
		name string
		b    bounder
		want []string
	}{
		{"對齊到分鐘、不看還沒了結的注", rule(func(_ *Journal, v *view) int64 { return floor(v) }), []string{"性質 2"}},
		// 卡住的那一手落定時，回報過「完整」的桶變了：重跑不同、晚到的資料
		{"固定往前退一分鐘", rule(func(_ *Journal, v *view) int64 { return floor(v) - minuteMs }), []string{"性質 1", "性質 2"}},
		{"資料與界線各取一次快照", rule(func(j *Journal, _ *view) int64 { v := j.snapshot(); return v.complete() }), []string{"性質 3"}},
		{"最大值在快照之後才讀", &lateMax{}, []string{"性質 3"}},
		{"不記回報過的最大值", rule(func(_ *Journal, v *view) int64 { return v.complete() }), []string{"性質 4"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v := boundaryScenario(t, c.b).violations()
			for _, want := range c.want {
				if !slices.ContainsFunc(v, func(s string) bool { return strings.HasPrefix(s, want) }) {
					t.Errorf("錯誤做法應該違反%s，得 %q", want, v)
				}
			}
		})
	}
}

// 驗收 C6：統計紀錄到了上限、丟過最舊的紀錄之後，這次開機一律回 0（舊桶已經變了，重跑相同做不到）。
func TestBoundaryAfterDrop(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.j = NewJournal("b1", chunkSize, func() time.Time { return f.now }, FromPlayerID{})
	s := NewService(f.j, "b1", noon)
	f.now = hms(1, 0)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != ms(hms(1, 0)) {
		t.Fatalf("還沒丟過紀錄時界線應為 12:01:00，得 %s", clock(c))
	}
	for i := range chunkSize + 1 {
		f.j.Voided(fmt.Sprintf("v%d", i), f.now)
	}
	if f.j.Dropped() == 0 {
		t.Fatal("情境錯了：應該已經丟過紀錄")
	}
	f.now = hms(2, 0)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != 0 {
		t.Fatalf("丟過紀錄之後應回 0（不提供），得 %s", clock(c))
	}
}

func (f *fixture) queryOn(s *Service) *pb.QueryStatsResponse {
	f.t.Helper()
	res, err := s.Query(f.t.Context(), request(nil), opsmetrics.Exclusion{})
	if err != nil {
		f.t.Fatalf("查詢被拒：%v", err)
	}
	return res
}

// 驗收 C1：作廢之後退款晚寫，界線停在那一注之前；退款寫進去之後才往前走（退款歸作廢的時刻，SPEC §4）。
func TestBoundaryWaitsForRefund(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := NewService(f.j, "b1", noon)
	f.now = hms(0, 10)
	w := f.bet("r1", alice, rules.AreaPlayer, 100)
	f.now = hms(0, 20)
	f.j.Voided("r1", f.now)
	f.now = hms(1, 30)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != ms(hms(0, 10)) {
		t.Fatalf("退款還沒寫時界線應停在 12:00:10，得 %s", clock(c))
	}
	f.now = hms(1, 40)
	f.refund(w)
	f.now = hms(2, 10)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != ms(hms(2, 0)) {
		t.Fatalf("退款寫進去之後界線應為 12:02:00，得 %s", clock(c))
	}
}

// 驗收 C1：帳本重試到發牌後快一分鐘才了結、牌桌的結算紀錄還沒寫時，界線停在那一注最早的紀錄之前，
// 不是停在帳本了結的時刻（那時已經晚過發牌時刻，結算紀錄寫進來會是晚到的資料）。
func TestBoundaryWaitsForSettledRecord(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := NewService(f.j, "b1", noon)
	dealt := hms(0, 40)
	f.now = hms(0, 10)
	w := f.bet("r1", alice, rules.AreaPlayer, 100)
	res := f.results(rules.PlayerWins, []wager{w})
	f.now = hms(1, 20)
	f.j.Posted(w.entry(res[0].Kind, res[0].Return))
	f.now = hms(1, 30)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != ms(hms(0, 10)) {
		t.Fatalf("結算紀錄還沒寫時界線應停在 12:00:10，得 %s", clock(c))
	}
	f.now = hms(1, 35)
	f.j.Settled("r1", dealt, res)
	f.now = hms(2, 10)
	if c := f.queryOn(s).GetCompleteUntilUnixMs(); c != ms(hms(2, 0)) {
		t.Fatalf("結算紀錄寫進去之後界線應為 12:02:00，得 %s", clock(c))
	}
}
