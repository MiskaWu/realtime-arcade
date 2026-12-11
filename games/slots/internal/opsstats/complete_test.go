package opsstats

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 完整界線：platform/opsmetrics/SPEC.md §4 的四條性質、§9「完整界線」的黑箱測試。老虎機是記憶體儲存（SPEC §4 過渡規則）：
// 性質只要求同一次啟動之內，所以每個情境都在同一份統計紀錄裡跑；重啟是新的一份，從零開始。
// 只經遊戲的寫入路徑（取局的時刻並占住、寫入、放開；settle 結算一局就是這三步）與統計查詢觀察，不看界線怎麼算。
// 每條性質是一個回傳錯誤的檢查：真的實作要通過，各自的錯誤實作要失敗（L-017）。

// fakeClock 是測試控制的時鐘，可以往回撥。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// subject 是黑箱看得到的東西：寫入路徑與查詢。between 在查詢的內部步驟之間跑（SPEC §9 的步驟鉤子）；nil = 不跑。
type subject interface {
	Stamp() (time.Time, func())
	Record(player string, round *settle.Round, entries []settle.Entry)
	query(req *pb.QueryStatsRequest, between func()) (*pb.QueryStatsResponse, error)
}

// actual 是真的實作。
type actual struct {
	*Journal
	svc *Service
}

func newActual(c *fakeClock) *actual {
	j := NewJournal("b1", 0, c.Now)
	return &actual{j, NewService(j, "b1", noon, nil)}
}

func (a *actual) query(req *pb.QueryStatsRequest, between func()) (*pb.QueryStatsResponse, error) {
	if between != nil {
		a.svc.step = between
		defer func() { a.svc.step = func() {} }()
	}
	return a.svc.query(req, false)
}

// fixedDelay 是性質 1 的錯誤實作：界線只取「現在減一分鐘」，不管還沒寫完的局。
type fixedDelay struct {
	*actual
	clock *fakeClock
}

func (f fixedDelay) query(req *pb.QueryStatsRequest, between func()) (*pb.QueryStatsResponse, error) {
	res, err := f.actual.query(req, between)
	if err == nil {
		res.CompleteUntilUnixMs = floorMinute(f.clock.Now()) - minuteMS
	}
	return res, err
}

// rawStamp 是性質 2 的錯誤實作：局的時刻直接取時鐘，不管回報過的界線；時鐘往回撥時，新的一局落在已完成的桶。
type rawStamp struct {
	*actual
	clock *fakeClock
}

func (r rawStamp) Stamp() (time.Time, func()) {
	_, done := r.actual.Stamp()
	return r.clock.Now(), done
}

// splitRead 是性質 3 的錯誤實作：先讀資料，再另外讀一次界線，兩次讀取點之間寫進去的局，界線越過了、回應卻沒有。
type splitRead struct{ *actual }

func (s splitRead) query(req *pb.QueryStatsRequest, between func()) (*pb.QueryStatsResponse, error) {
	data, err := s.actual.query(req, nil)
	if err != nil {
		return nil, err
	}
	if between != nil {
		between()
	}
	again, err := s.actual.query(req, nil)
	if err != nil {
		return nil, err
	}
	data.CompleteUntilUnixMs = again.GetCompleteUntilUnixMs()
	return data, nil
}

// forgetful 是性質 4 的錯誤實作：界線每次照時鐘重算，不記得回報過的；時鐘往回撥時倒退。
type forgetful struct {
	*actual
	clock *fakeClock
}

func (f forgetful) query(req *pb.QueryStatsRequest, between func()) (*pb.QueryStatsResponse, error) {
	res, err := f.actual.query(req, between)
	if err == nil {
		res.CompleteUntilUnixMs = min(res.GetCompleteUntilUnixMs(), floorMinute(f.clock.Now()))
	}
	return res, err
}

func floorMinute(t time.Time) int64 { return ms(t) - ms(t)%minuteMS }

func clockOf(at int64) string { return time.UnixMilli(at).In(taipei).Format("15:04:05") }

// stall 取了局的時刻就停住（還沒寫進任何東西）；resume 把這一局寫進去並放開。
func stall(s subject, n int) (time.Time, func()) {
	at, done := s.Stamp()
	return at, func() {
		sp := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(n), at: at, bet: 20, win: 30}
		s.Record(sp.player, sp.round(), sp.entries())
		done()
	}
}

// play 照常結算一局，回傳局的時刻。
func play(s subject, n int) time.Time {
	at, resume := stall(s, n)
	resume()
	return at
}

// window 查 11:50 到 12:20 的分鐘桶。
func window() *pb.QueryStatsRequest {
	return request(func(r *pb.QueryStatsRequest) {
		r.Bucket, r.FromUnixMs, r.ToUnixMs = pb.Bucket_BUCKET_MINUTE, ms(hms(-10, 0)), ms(hms(20, 0))
	})
}

func ask(s subject) (*pb.QueryStatsResponse, error) { return s.query(window(), nil) }

// frozen 是界線 c 之前的桶（桶的結束不晚於 c）的列。
func frozen(res *pb.QueryStatsResponse, c int64) []proto.Message {
	var out []proto.Message
	for _, r := range res.GetEconomyRows() {
		if r.GetBucketStartUnixMs()+minuteMS <= c {
			out = append(out, r)
		}
	}
	for _, r := range res.GetOperationsRows() {
		if r.GetBucketStartUnixMs()+minuteMS <= c {
			out = append(out, r)
		}
	}
	return out
}

// sameFrozen 比較兩次回應在界線 c 之前的桶。
func sameFrozen(before, after *pb.QueryStatsResponse, c int64) error {
	a, b := frozen(before, c), frozen(after, c)
	if len(a) != len(b) {
		return fmt.Errorf("界線 %s 之前的列：當時 %d 列，重跑 %d 列", clockOf(c), len(a), len(b))
	}
	for i := range a {
		if !proto.Equal(a[i], b[i]) {
			return fmt.Errorf("界線 %s 之前的第 %d 列變了：當時 %v，重跑 %v", clockOf(c), i, a[i], b[i])
		}
	}
	return nil
}

// reported 取回應的非 0 界線，並確認它之前有列可比（否則這個情境量不到東西）。
func reported(res *pb.QueryStatsResponse) (int64, error) {
	c := res.GetCompleteUntilUnixMs()
	if c == 0 {
		return 0, errors.New("沒有回報界線")
	}
	if len(frozen(res, c)) == 0 {
		return 0, fmt.Errorf("界線 %s 之前沒有任何列，這個情境量不到東西", clockOf(c))
	}
	return c, nil
}

// rerunSame 是性質 1：有一局取了時刻就停住，之後的局照常結算；停住期間回報的界線之前的桶，
// 那一局寫進去、再過幾分鐘重跑，都和當時相同。
func rerunSame(s subject, c *fakeClock) error {
	c.set(hms(-2, 10))
	play(s, 1)
	c.set(hms(0, 30))
	_, resume := stall(s, 2)
	c.set(hms(3, 10))
	play(s, 3)
	first, err := ask(s)
	if err != nil {
		return err
	}
	cu, err := reported(first)
	if err != nil {
		return err
	}
	resume()
	c.set(hms(6, 0))
	play(s, 4)
	again, err := ask(s)
	if err != nil {
		return err
	}
	return sameFrozen(first, again, cu)
}

// noLateData 是性質 2：回報過界線之後，時鐘往回撥到界線之前再結算一局，那一局不得落在界線之前的桶，
// 已完成的桶重跑不變。（停住的局事後恢復的情境在 rerunSame。）
func noLateData(s subject, c *fakeClock) error {
	c.set(hms(4, 10))
	play(s, 1)
	c.set(hms(5, 10))
	play(s, 2)
	first, err := ask(s)
	if err != nil {
		return err
	}
	cu, err := reported(first)
	if err != nil {
		return err
	}
	c.set(hms(4, 50))
	if at := play(s, 3); ms(at) < cu {
		return fmt.Errorf("回報過界線 %s 之後，新的一局的時刻是 %s，早於界線", clockOf(cu), clockOf(ms(at)))
	}
	c.set(hms(7, 0))
	again, err := ask(s)
	if err != nil {
		return err
	}
	return sameFrozen(first, again, cu)
}

// sameReadPoint 是性質 3：一局取了時刻 a 就停住，在一個查詢的內部步驟之間讓它寫進去；
// 回應的界線不晚於 a，或回應裡有那一局；重跑時界線之前的桶相同。
func sameReadPoint(s subject, c *fakeClock) error {
	c.set(hms(-1, 40))
	play(s, 1)
	c.set(hms(0, 20))
	a, resume := stall(s, 2)
	c.set(hms(2, 10))
	play(s, 3)
	res, err := s.query(window(), resume)
	if err != nil {
		return err
	}
	cu, err := reported(res)
	if err != nil {
		return err
	}
	if cu > ms(a) && !hasBucket(res, floorMinute(a)) {
		return fmt.Errorf("界線 %s 越過了停住的那一局（%s），回應裡卻沒有它", clockOf(cu), clockOf(ms(a)))
	}
	again, err := ask(s)
	if err != nil {
		return err
	}
	return sameFrozen(res, again, cu)
}

func hasBucket(res *pb.QueryStatsResponse, start int64) bool {
	for _, r := range res.GetEconomyRows() {
		if r.GetBucketStartUnixMs() == start {
			return true
		}
	}
	return false
}

// neverBackwards 是性質 4：循序查詢（前一個回應收到才送下一個）的非 0 界線不遞減；途中把時鐘往回撥 2 秒，跨過分鐘。
func neverBackwards(s subject, c *fakeClock) error {
	var last int64
	for i, at := range []time.Time{hms(5, 30), hms(6, 1), hms(5, 59), hms(6, 30), hms(7, 5)} {
		c.set(at)
		play(s, i+1)
		res, err := ask(s)
		if err != nil {
			return err
		}
		cu := res.GetCompleteUntilUnixMs()
		if cu != 0 && cu < last {
			return fmt.Errorf("時鐘 %s 的界線 %s 早於之前回報過的 %s", at.Format("15:04:05"), clockOf(cu), clockOf(last))
		}
		last = max(last, cu)
	}
	if last == 0 {
		return errors.New("沒有回報界線")
	}
	return nil
}

// 驗收 c-slots-complete-until C1–C4：四條性質對真的實作成立，各自的錯誤實作被抓到。
func TestCompleteUntil(t *testing.T) {
	for _, p := range []struct {
		name  string
		check func(subject, *fakeClock) error
		wrong func(*actual, *fakeClock) subject
	}{
		{"重跑相同", rerunSame, func(a *actual, c *fakeClock) subject { return fixedDelay{a, c} }},
		{"不會有晚到的資料", noLateData, func(a *actual, c *fakeClock) subject { return rawStamp{a, c} }},
		{"同一個讀取點", sameReadPoint, func(a *actual, _ *fakeClock) subject { return splitRead{a} }},
		{"不倒退", neverBackwards, func(a *actual, c *fakeClock) subject { return forgetful{a, c} }},
	} {
		t.Run(p.name, func(t *testing.T) {
			c := &fakeClock{now: noon}
			if err := p.check(newActual(c), c); err != nil {
				t.Fatalf("真的實作：%v", err)
			}
			c = &fakeClock{now: noon}
			if err := p.check(p.wrong(newActual(c), c), c); err == nil {
				t.Fatal("錯誤實作沒被抓到：這條檢查量不到它要守的性質")
			} else {
				t.Logf("錯誤實作被抓到：%v", err)
			}
		})
	}
}

// 驗收 c-slots-complete-until C5：沒有還沒寫完的局時，界線是現在往前對齊到分鐘；有的話停在最早那一局所在分鐘的開頭。
func TestCompleteUntilStopsAtTheEarliestHeldSpin(t *testing.T) {
	c := &fakeClock{now: hms(3, 40)}
	a := newActual(c)
	if got, _ := ask(a); got.GetCompleteUntilUnixMs() != ms(hms(3, 0)) {
		t.Fatalf("沒有還沒寫完的局：界線 %s，應該是 12:03:00", clockOf(got.GetCompleteUntilUnixMs()))
	}
	c.set(hms(4, 20))
	_, first := stall(a, 1)
	c.set(hms(5, 50))
	_, second := stall(a, 2)
	c.set(hms(8, 10))
	for _, step := range []struct {
		release func()
		want    time.Time
	}{{nil, hms(4, 0)}, {first, hms(5, 0)}, {second, hms(8, 0)}} {
		if step.release != nil {
			step.release()
		}
		if got, _ := ask(a); got.GetCompleteUntilUnixMs() != ms(step.want) {
			t.Fatalf("界線 %s，應該是 %s", clockOf(got.GetCompleteUntilUnixMs()), step.want.Format("15:04:05"))
		}
	}
}

// 驗收 c-slots-complete-until C6：統計紀錄到了上限丟掉最舊的一塊，之前回報過的桶就變了：
// 從那一刻起這次啟動不再提供界線（回 0，SPEC §4：0 是「不提供」，不算倒退）。
func TestNoCompleteUntilAfterDrop(t *testing.T) {
	c := &fakeClock{now: hms(5, 0)}
	j := NewJournal("b1", chunkSize, c.Now)
	svc := NewService(j, "b1", noon, nil)
	sp := spin{player: human1, title: "neon-orchard", version: "rtp96", at: hms(1, 0), bet: 10}
	for n := 1; j.Dropped() == 0; n++ {
		sp.id = rid(n)
		sp.record(j)
		if n == 1 {
			if res, err := svc.query(window(), false); err != nil || res.GetCompleteUntilUnixMs() == 0 {
				t.Fatalf("還沒丟之前要有界線：%v %v", res.GetCompleteUntilUnixMs(), err)
			}
		}
	}
	for _, at := range []time.Time{hms(5, 0), hms(9, 0)} {
		c.set(at)
		res, err := svc.query(window(), false)
		if err != nil || res.GetCompleteUntilUnixMs() != 0 {
			t.Fatalf("丟過紀錄之後（時鐘 %s）不再提供界線，得 %v %v", at.Format("15:04"), res.GetCompleteUntilUnixMs(), err)
		}
	}
}
