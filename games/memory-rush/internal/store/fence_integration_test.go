//go:build integration

package store_test

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 完整界線的黑箱測試（platform/opsmetrics/SPEC.md §4 的四條性質與 §9「完整界線」；docs/acceptance/m-complete-until.md）。
// 只經統計端點（opsstats.Service.Query）與正常的寫入路徑（store.Writer → SaveMatch）觀察，不看界線怎麼產生。
// 時鐘全由測試注入：資料庫的時鐘（登記、租約、封頂）與每個執行個體的本機時鐘（場的時刻）。
// 每條性質各有一個會讓它失敗的錯誤實作（L-017），斷言對應的檢查抓得到。
//
// 搶記憶體沒有、所以不跑的擾動情境（RULES.md「完整界線」）：帳本由別的服務寫、作廢後退款一直重試（分錄和場同一個交易寫）；
// 在線取樣與工作階段的重連寬限（這些欄位標 SOURCE_KIND_NOT_PROVIDED，沒有落庫）。

var fenceBase = time.Date(2026, 12, 11, 4, 0, 0, 0, time.UTC) // 台北 12:00

const (
	fenceLease = 30 * time.Second
	minuteMS   = int64(time.Minute / time.Millisecond)
)

// impl 是被測的界線做法：正確的就是統計端點本身，錯誤實作在它外面改一處。
type impl struct {
	name string
	// query 回傳一個統計回應。
	query func(h *harness, i *inst) *pb.QueryStatsResponse
	// unguarded：執行個體不登記，寫入不過守門（錯誤實作「恢復後照原本的時刻補寫」）。
	unguarded bool
	// retime：歸屬時刻早於已回報界線的場，整場平移到現在再寫（錯誤實作「改到新的時刻寫入」）。
	retime bool
}

func endpoint(h *harness, i *inst) *pb.QueryStatsResponse {
	h.t.Helper()
	req := &pb.QueryStatsRequest{
		InterfaceVersion: opsstats.InterfaceVersion, Bucket: pb.Bucket_BUCKET_MINUTE,
		FromUnixMs: fenceBase.UnixMilli(), ToUnixMs: fenceBase.Add(30 * time.Minute).UnixMilli(),
	}
	res, err := opsstats.NewService(i.pg, "t", fenceBase).Query(h.t.Context(), req, opsmetrics.Exclusion{})
	if err != nil {
		h.t.Fatalf("%s 的統計請求：%v", i.name, err)
	}
	return res
}

var (
	correctImpl = impl{name: "正確", query: endpoint}
	// 性質 1 的錯誤實作：界線只取「現在減一個固定延遲」，落庫卡住超過這個延遲時會失敗。
	wrongDelay = impl{name: "界線取現在減固定延遲", query: func(h *harness, i *inst) *pb.QueryStatsResponse {
		r := endpoint(h, i)
		r.CompleteUntilUnixMs = h.now.Load() - 5000
		return r
	}}
	// 性質 2 的錯誤實作：寫入不過守門，凍住的執行個體恢復後照原本的時刻補寫。
	wrongLate = impl{name: "恢復後照原本的時刻補寫", query: endpoint, unguarded: true}
	// 性質 2 的另一個錯誤實作：被擋下的場改到新的時刻寫入（守門擋下的場本來不該被讀到）。
	wrongRetime = impl{name: "被擋下的場改到新的時刻寫入", query: endpoint, unguarded: true, retime: true}
	// 性質 3 的錯誤實作：先讀資料、再另外算界線。
	wrongTwoReads = impl{name: "先讀資料、再另外算界線", query: func(h *harness, i *inst) *pb.QueryStatsResponse {
		data := endpoint(h, i)
		data.CompleteUntilUnixMs = endpoint(h, i).GetCompleteUntilUnixMs()
		return data
	}}
	// 性質 4 的錯誤實作：各執行個體各自用本機時鐘算、不記得已回報的值。
	wrongLocal = impl{name: "各自用本機時鐘、不記得回報過的值", query: func(h *harness, i *inst) *pb.QueryStatsResponse {
		r := endpoint(h, i)
		r.CompleteUntilUnixMs = i.floor()
		return r
	}}
)

// harness 是一個情境：一個資料庫 schema、幾個執行個體、測試控制的時鐘，以及依送出順序記下的每一個回應。
type harness struct {
	t     *testing.T
	impl  impl
	url   string
	now   atomic.Int64 // 資料庫的現在（毫秒）
	insts []*inst
	log   []*pb.QueryStatsResponse
	bet   uint64
	want  uint64 // 落定後應看得到的押注總額（每場一筆結算，押注各不相同）
	lossy bool   // 情境裡有因時鐘落後而被守門擋下的場，不檢查總額

	reported atomic.Int64 // 回報過的最大界線（落庫器的 goroutine 也會讀）
}

func newHarness(t *testing.T, im impl) *harness {
	t.Helper()
	_, url := storetest.OpenIsolatedURL(t)
	h := &harness{t: t, impl: im, url: url}
	h.now.Store(fenceBase.UnixMilli())
	return h
}

func (h *harness) advance(d time.Duration) { h.now.Add(d.Milliseconds()) }

// inst 是一個伺服器行程：自己的連線池、落庫器、續約迴圈（由測試一次一次推）與本機時鐘。
type inst struct {
	h      *harness
	name   string
	pg     *store.Postgres
	saver  *gatedSaver
	w      *store.Writer
	fence  *store.Fence
	offset atomic.Int64 // 本機時鐘比資料庫快多少（毫秒，可為負）

	mu    sync.Mutex
	rooms map[string]int64 // 還在打的場 → 開房時刻
}

func (h *harness) start(name string, offset time.Duration) *inst {
	h.t.Helper()
	ctx := h.t.Context()
	pg, err := store.OpenPostgres(ctx, h.url)
	if err != nil {
		h.t.Fatal(err)
	}
	store.SetFenceClock(pg, func() time.Time { return time.UnixMilli(h.now.Load()) })
	store.SetFenceLease(pg, fenceLease)
	if !h.impl.unguarded {
		if err := pg.Register(ctx); err != nil {
			h.t.Fatal(err)
		}
	}
	logger := slog.New(slog.DiscardHandler)
	i := &inst{h: h, name: name, pg: pg, saver: &gatedSaver{pg: pg, saved: make(chan string, 64)}, rooms: map[string]int64{}}
	if h.impl.retime {
		i.saver.retime = h.retime
	}
	i.offset.Store(offset.Milliseconds())
	i.w = store.NewWriter(i.saver, clock.Real{}, logger, nil)
	store.SetReleaseHook(i.w, func(m *store.Match) { i.saver.saved <- m.ID }) // 下限放開之後才算寫完
	i.fence = store.NewFence(pg, i.floor, clock.Real{}, logger)
	done := make(chan struct{})
	go func() {
		defer close(done)
		i.w.Run(context.WithoutCancel(ctx))
	}()
	h.t.Cleanup(func() {
		i.saver.resume()
		i.w.Close()
		<-done
		pg.Close()
		if errs := i.saver.errors(); len(errs) > 0 {
			h.t.Errorf("%s 寫入失敗：%v", name, errs)
		}
	})
	h.insts = append(h.insts, i)
	return i
}

func (i *inst) now() int64 { return i.h.now.Load() + i.offset.Load() }

// floor 和 app.opsFloor 相同：先看還在打的場，再看落庫器還沒寫完的場。
func (i *inst) floor() int64 {
	i.mu.Lock()
	f := i.now()
	for _, at := range i.rooms {
		f = min(f, at)
	}
	i.mu.Unlock()
	if w, ok := i.w.Floor(); ok {
		f = min(f, w)
	}
	return f
}

// tick 續約並推進水位一次（正式環境是 store.Fence.Run 每 5 秒一次）。
func (i *inst) tick() {
	if !i.h.impl.unguarded {
		i.fence.Tick(i.h.t.Context())
	}
}

// open 開一間房：記下開房時刻。
func (i *inst) open() string {
	id := ids.UUID()
	i.mu.Lock()
	i.rooms[id] = i.now()
	i.mu.Unlock()
	return id
}

// finish 結束一場：一筆結算在開房後 after 的時刻，交給落庫器。stall 時這一場的寫入停住，直到 resume。
func (i *inst) finish(id string, after time.Duration, stall bool) *store.Match {
	i.h.t.Helper()
	i.mu.Lock()
	start := i.rooms[id]
	i.mu.Unlock()
	i.h.bet++
	i.h.want += i.h.bet
	m := &store.Match{
		ID: id, RulesVersion: 1, StartedAt: time.UnixMilli(start), EndedAt: time.UnixMilli(i.now()),
		Ops: opsrec.Records{Settlements: []opsrec.Settlement{{Seat: 0, ClientSeq: 1, AtMS: start + after.Milliseconds(), Bet: i.h.bet, Payout: 0, Target: "memory-card", Build: "t"}}},
	}
	m.Seed[0], m.Commit[0] = 1, 2
	for s := range m.Players {
		m.Players[s] = store.MatchPlayer{Seat: uint8(s)}
	}
	if stall {
		i.saver.stall()
	}
	if !i.w.Enqueue(m) {
		i.h.t.Fatal("落庫佇列滿")
	}
	// 和房間一樣：先把結果交給落庫器，才離開登錄表。
	i.mu.Lock()
	delete(i.rooms, id)
	i.mu.Unlock()
	if !stall {
		i.saver.wait(i.h.t, id)
	}
	return m
}

// retime 把最早歸屬時刻早於已回報界線的場整場平移到現在（錯誤實作用）。
func (h *harness) retime(m *store.Match) {
	if m.OpsFloorMS() >= h.reported.Load() {
		return
	}
	d := time.Duration(h.now.Load()-m.OpsFloorMS()) * time.Millisecond
	m.StartedAt, m.EndedAt = m.StartedAt.Add(d), m.EndedAt.Add(d)
	for k := range m.Ops.Settlements {
		m.Ops.Settlements[k].AtMS += d.Milliseconds()
	}
}

// lost 標記 m 應被守門擋下（統計不讀）。
func (h *harness) lost(m *store.Match) { h.want -= m.Ops.Settlements[0].Bet }

// resume 放行停住的寫入並等它寫完。
func (i *inst) resume(id string) {
	i.saver.resume()
	i.saver.wait(i.h.t, id)
}

// retire 是正常關機：落庫排空之後把自己標成下線。
func (i *inst) retire() {
	if err := i.pg.Retire(i.h.t.Context()); err != nil {
		i.h.t.Fatal(err)
	}
	i.h.insts = slices.DeleteFunc(i.h.insts, func(x *inst) bool { return x == i })
}

// crash 是行程當掉：不再續約、不再寫，也不標下線。
func (i *inst) crash() {
	i.h.insts = slices.DeleteFunc(i.h.insts, func(x *inst) bool { return x == i })
}

// gatedSaver 讓測試把一場的寫入停住（模擬資料庫卡住、行程凍住），之後再放行。
type gatedSaver struct {
	pg     *store.Postgres
	saved  chan string
	retime func(*store.Match) // 只有錯誤實作「改到新的時刻寫入」用

	mu   sync.Mutex
	gate chan struct{}
	errs []error
}

func (g *gatedSaver) SaveMatch(ctx context.Context, rec *store.Match) error {
	g.mu.Lock()
	gate := g.gate
	g.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if g.retime != nil {
		g.retime(rec)
	}
	err := g.pg.SaveMatch(context.WithoutCancel(ctx), rec)
	if err != nil {
		g.mu.Lock()
		g.errs = append(g.errs, err)
		g.mu.Unlock()
	}
	return err
}

func (g *gatedSaver) stall() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gate == nil {
		g.gate = make(chan struct{})
	}
}

func (g *gatedSaver) resume() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gate != nil {
		close(g.gate)
		g.gate = nil
	}
}

func (g *gatedSaver) wait(t *testing.T, id string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case got := <-g.saved:
			if got == id {
				return
			}
		case <-timeout:
			t.Fatalf("等不到 %s 寫完", id)
		}
	}
}

func (g *gatedSaver) errors() []error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.errs)
}

// query 送出一個統計請求（前一個回應收到之後才送，循序），記下回應。
func (h *harness) query(i *inst) *pb.QueryStatsResponse {
	h.t.Helper()
	r := h.impl.query(h, i)
	h.log = append(h.log, r)
	if c := r.GetCompleteUntilUnixMs(); c > h.reported.Load() {
		h.reported.Store(c)
	}
	return r
}

// settle 讓資料全部落定（放行停住的寫入、每個執行個體續約），再從每個執行個體重跑一次。
func (h *harness) settle() []*pb.QueryStatsResponse {
	h.t.Helper()
	h.advance(time.Second)
	out := make([]*pb.QueryStatsResponse, 0, len(h.insts))
	for _, i := range h.insts {
		i.tick()
	}
	for _, i := range h.insts {
		out = append(out, h.impl.query(h, i))
	}
	return out
}

// prefix 是回應裡結束不晚於 c 的桶的列，序列化後比較（SPEC §4「界線 C 之前的桶」）。
func prefix(r *pb.QueryStatsResponse, c int64) []string {
	var out []string
	enc := proto.MarshalOptions{Deterministic: true}
	for _, row := range r.GetEconomyRows() {
		if row.GetBucketStartUnixMs()+minuteMS <= c {
			b, _ := enc.Marshal(row)
			out = append(out, "E"+string(b))
		}
	}
	for _, row := range r.GetOperationsRows() {
		if row.GetBucketStartUnixMs()+minuteMS <= c {
			b, _ := enc.Marshal(row)
			out = append(out, "O"+string(b))
		}
	}
	return out
}

// findings 是四條性質各自抓到的違反。
type findings struct {
	rerun, late, regress, missing []string
}

// check 檢查性質 1、2、4：
//   - 重跑相同（性質 1）：情境進行中，每個回報過的 C，之後的每一個回應裡 C 之前的桶都和當時相同。
//   - 不會有晚到的資料（性質 2）：資料全部落定後，每個執行個體重跑，C 之前的桶仍和回報 C 那次相同。
//   - 不倒退（性質 4）：循序送出的回應，非 0 界線依送出順序不遞減。
func (h *harness) check(final []*pb.QueryStatsResponse) findings {
	var f findings
	for j, o := range h.log {
		c := o.GetCompleteUntilUnixMs()
		if c == 0 {
			continue
		}
		want := prefix(o, c)
		for k := j + 1; k < len(h.log); k++ {
			if !slices.Equal(prefix(h.log[k], c), want) {
				f.rerun = append(f.rerun, fmt.Sprintf("第 %d 個回應的界線 %s 之前的桶，第 %d 個回應不同", j, at(c), k))
			}
		}
		for k, r := range final {
			if !slices.Equal(prefix(r, c), want) {
				f.late = append(f.late, fmt.Sprintf("第 %d 個回應的界線 %s 之前的桶，落定後第 %d 個執行個體重跑不同", j, at(c), k))
			}
		}
	}
	for k, r := range final {
		var got int64
		for _, row := range r.GetEconomyRows() {
			got += row.GetValues().GetWagerTotal()
		}
		if !h.lossy && got != int64(h.want) {
			f.missing = append(f.missing, fmt.Sprintf("落定後第 %d 個執行個體重跑：押注總額 %d，應為 %d（不該被擋的場不見了，或該擋的進來了）", k, got, h.want))
		}
	}
	var hi int64
	for k, o := range h.log {
		c := o.GetCompleteUntilUnixMs()
		if c == 0 {
			continue
		}
		if c < hi {
			f.regress = append(f.regress, fmt.Sprintf("第 %d 個回應的界線 %s 早於之前回報過的 %s", k, at(c), at(hi)))
		}
		hi = max(hi, c)
	}
	return f
}

func at(ms int64) string { return time.UnixMilli(ms).UTC().Format("15:04:05.000") }

// lastC 是最後一個回應的界線。
func (h *harness) lastC() int64 { return h.log[len(h.log)-1].GetCompleteUntilUnixMs() }

// scenario 是一種擾動情境；live 是正確實作在情境結束時界線至少要到的時刻（防止「永遠回很小的界線」的做法混過）。
type scenario struct {
	name string
	run  func(h *harness)
	live time.Duration
}

var scenarios = []scenario{
	{"落庫卡住、之後才寫進去", stuckWrite, 5 * time.Minute},
	{"寫入前停住、執行個體恢復", frozenThenBack, 2 * time.Minute},
	{"寫入前停住、執行個體當掉", frozenForever, 2 * time.Minute},
	{"兩個執行個體同時寫、查詢輪流", twoWriters, 3 * time.Minute},
	{"執行個體重啟", restart, 3 * time.Minute},
	{"兩個執行個體時鐘差 5 秒、途中再往回撥 2 秒", skewedClocks, 3 * time.Minute},
}

// 落庫卡住：m1 在 12:00:20 開房，結束後寫入停住 4 分多鐘；期間一直查。
func stuckWrite(h *harness) {
	a := h.start("A", 0)
	m0 := a.open()
	h.advance(20 * time.Second)
	a.finish(m0, 10*time.Second, false)
	a.tick()
	h.query(a)
	m1 := a.open()
	h.advance(30 * time.Second)
	a.finish(m1, 20*time.Second, true)
	for range 9 {
		h.advance(30 * time.Second)
		a.tick()
		h.query(a)
	}
	a.resume(m1)
	a.tick()
	h.query(a)
}

// A 開了一場之後凍住（不續約、寫入停住）超過租約，B 照常寫與查；A 恢復後把那一場寫進來、重新登記、照常打。
func frozenThenBack(h *harness) {
	a, b := h.start("A", 0), h.start("B", 0)
	ma := a.open()
	h.advance(10 * time.Second)
	mb := b.open()
	h.advance(20 * time.Second)
	b.finish(mb, 5*time.Second, false)
	for range 8 {
		h.advance(10 * time.Second)
		b.tick()
		h.query(b)
	}
	h.lost(a.finish(ma, 5*time.Second, false)) // A 恢復：那一場最早的歸屬時刻已在回報過的界線之前，被守門擋下
	a.tick()                                   // 發現自己被標成下線，重新登記
	m2 := a.open()
	h.advance(20 * time.Second)
	a.finish(m2, 5*time.Second, false)
	a.tick()
	b.tick()
	h.query(a)
	h.query(b)
}

// A 開了一場之後當掉、不再回來；B 照常寫與查，租約過期後界線越過 A 那一場。
func frozenForever(h *harness) {
	a, b := h.start("A", 0), h.start("B", 0)
	a.open()
	a.crash()
	for range 12 {
		m := b.open()
		h.advance(10 * time.Second)
		b.finish(m, 3*time.Second, false)
		b.tick()
		h.query(b)
	}
}

// A、B 交錯開房與結束，查詢輪流打到兩邊。
func twoWriters(h *harness) {
	a, b := h.start("A", 0), h.start("B", 0)
	ma := a.open()
	for k := range 18 {
		h.advance(5 * time.Second)
		mb := b.open()
		h.advance(5 * time.Second)
		a.finish(ma, 2*time.Second, false)
		ma = a.open()
		h.advance(5 * time.Second)
		b.finish(mb, 4*time.Second, false)
		a.tick()
		b.tick()
		h.query([]*inst{a, b}[k%2])
	}
	a.finish(ma, time.Second, false)
}

// A 打了一陣子後正常關機（標成下線），新的 A2 登記接手；查詢依序打到 A、B、A2。
func restart(h *harness) {
	a, b := h.start("A", 0), h.start("B", 0)
	for range 6 {
		m := a.open()
		h.advance(10 * time.Second)
		a.finish(m, 2*time.Second, false)
		a.tick()
		b.tick()
		h.query(a)
	}
	a.retire()
	a2 := h.start("A2", 0)
	for k := range 12 {
		m := a2.open()
		h.advance(10 * time.Second)
		a2.finish(m, 2*time.Second, false)
		a2.tick()
		b.tick()
		h.query([]*inst{a2, b}[k%2])
	}
}

// B 的時鐘比 A 慢 5 秒，途中再往回撥 2 秒；兩邊都開房，每一輪查詢輪流打到兩邊（中間時間不走，時鐘差才看得出來）。
func skewedClocks(h *harness) {
	h.lossy = true // B 落後的那幾秒開的場早於自己的水位，被擋下（只會少算）
	a, b := h.start("A", 0), h.start("B", -5*time.Second)
	for k := range 20 {
		if k == 10 {
			b.offset.Add(-2000)
		}
		ma, mb := a.open(), b.open()
		h.advance(10 * time.Second)
		a.finish(ma, 2*time.Second, false)
		b.finish(mb, 2*time.Second, false)
		a.tick()
		b.tick()
		first, second := a, b
		if k%2 == 1 {
			first, second = b, a
		}
		h.query(first)
		h.query(second)
	}
}

func TestCompleteUntilProperties(t *testing.T) {
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			h := newHarness(t, correctImpl)
			sc.run(h)
			f := h.check(h.settle())
			for _, v := range slices.Concat(f.rerun, f.late, f.regress, f.missing) {
				t.Error(v)
			}
			if c := h.lastC(); c < fenceBase.Add(sc.live).UnixMilli() {
				t.Errorf("情境結束時界線應至少到 %s，得 %s", at(fenceBase.Add(sc.live).UnixMilli()), at(c))
			}
		})
	}
}

// 每條性質的錯誤實作在指定的情境裡一定被抓到（L-017）。
func TestCompleteUntilWrongImplementationsFail(t *testing.T) {
	for _, c := range []struct {
		im    impl
		sc    func(*harness)
		which func(findings) []string
	}{
		{wrongDelay, stuckWrite, func(f findings) []string { return f.rerun }},
		{wrongLate, frozenThenBack, func(f findings) []string { return f.late }},
		{wrongRetime, frozenThenBack, func(f findings) []string { return f.missing }},
		{wrongLocal, skewedClocks, func(f findings) []string { return f.regress }},
	} {
		t.Run(c.im.name, func(t *testing.T) {
			h := newHarness(t, c.im)
			c.sc(h)
			if got := c.which(h.check(h.settle())); len(got) == 0 {
				t.Errorf("錯誤實作「%s」應被抓到，卻通過了", c.im.name)
			}
		})
	}
}

// 性質 3（同一個讀取點）：m1 的寫入停住、界線停在它之前；在統計請求的每一個內部步驟之間放行寫入並推進水位，
// 回應的界線不晚於 m1 的開房時刻，或回應裡有 m1。
func TestCompleteUntilSameReadPoint(t *testing.T) {
	gaps := func(im impl) (int, []string) {
		var bad []string
		for gap := 0; ; gap++ {
			h := newHarness(t, im)
			a := h.start("A", 0)
			h.advance(10 * time.Second)
			m1 := a.open()
			start := a.now()
			h.advance(20 * time.Second)
			a.finish(m1, 5*time.Second, true)
			h.advance(2 * time.Minute)
			a.tick()
			calls := 0
			store.SetStepHook(a.pg, func(step string) {
				if step == "guarded" {
					return
				}
				if calls == gap {
					a.resume(m1)
					a.tick()
				}
				calls++
			})
			r := h.query(a)
			store.SetStepHook(a.pg, nil)
			if gap >= calls {
				return gap, bad
			}
			if c := r.GetCompleteUntilUnixMs(); c > start && settlementsAt(r, start) == 0 {
				bad = append(bad, fmt.Sprintf("第 %d 個間隙放行：界線 %s 越過 m1 的開房時刻 %s，回應卻沒有 m1", gap, at(c), at(start)))
			}
		}
	}
	t.Run("正確", func(t *testing.T) {
		n, bad := gaps(correctImpl)
		if n < 4 {
			t.Errorf("統計請求應至少有 4 個間隙，只有 %d 個", n)
		}
		for _, b := range bad {
			t.Error(b)
		}
	})
	t.Run(wrongTwoReads.name, func(t *testing.T) {
		if _, bad := gaps(wrongTwoReads); len(bad) == 0 {
			t.Errorf("錯誤實作「%s」應被抓到，卻通過了", wrongTwoReads.name)
		}
	})
}

// settlementsAt 是回應裡含 ms 那一分鐘的結算筆數。
func settlementsAt(r *pb.QueryStatsResponse, ms int64) uint64 {
	var n uint64
	for _, row := range r.GetEconomyRows() {
		if s := row.GetBucketStartUnixMs(); s <= ms && ms < s+minuteMS {
			n += row.GetValues().GetSettlements()
		}
	}
	return n
}

// 寫入已過守門、在交易裡停住超過租約（例如垃圾回收停頓）：標成下線要等它提交，這段期間界線停在它的水位；
// 它提交之後才標下線、界線越過它，它的資料在界線之前。拿掉守門的共享鎖時，界線會在它提交之前越過，資料晚到。
func TestCompleteUntilWriteStalledInsideGuard(t *testing.T) {
	h := newHarness(t, correctImpl)
	a, b := h.start("A", 0), h.start("B", 0)
	m1 := a.open()
	h.advance(10 * time.Second)
	inside, release := make(chan struct{}), make(chan struct{})
	store.SetStepHook(a.pg, func(step string) {
		if step == "guarded" {
			close(inside)
			<-release
		}
	})
	a.finish(m1, 2*time.Second, true)
	a.saver.resume() // 放行 gatedSaver，停在守門之後
	<-inside
	h.advance(fenceLease + 10*time.Second) // A 的租約過期
	b.tick()
	h.query(b) // 標成下線等不到鎖（等鎖上限 1 秒）就這次不標：界線停在 A 的水位
	if c := h.lastC(); c > fenceBase.UnixMilli() {
		t.Errorf("A 的寫入還在交易裡，界線不應越過它的開房時刻 %s，得 %s", at(fenceBase.UnixMilli()), at(c))
	}
	close(release)
	a.saver.wait(t, m1)
	store.SetStepHook(a.pg, nil)
	h.advance(time.Second)
	b.tick()
	h.query(b) // A 的寫入已提交：標成下線、界線越過，資料在
	if c := h.lastC(); c <= fenceBase.UnixMilli() {
		t.Errorf("A 的寫入提交、租約過期之後，界線應越過 %s，得 %s", at(fenceBase.UnixMilli()), at(c))
	}
	f := h.check(h.settle())
	for _, v := range slices.Concat(f.rerun, f.late, f.regress, f.missing) {
		t.Error(v)
	}
}

// 卡在交易裡的連線由資料庫結束（鎖放掉，界線不會被它一直擋住）：連線池的每條連線都帶閒置交易上限。
func TestPoolSetsIdleInTransactionTimeout(t *testing.T) {
	pg := storetest.OpenIsolated(t)
	got, err := store.ShowSetting(t.Context(), pg, "idle_in_transaction_session_timeout")
	if err != nil {
		t.Fatal(err)
	}
	if got != "30s" { // store.FenceIdleInTx
		t.Errorf("idle_in_transaction_session_timeout 應為 30s，得 %q", got)
	}
}

// 快審（第 3 項那張）：統計請求讀資料時不拿著已發布界線那一列的鎖。後台跑長查詢時換版，新行程的登記照樣幾毫秒完成；
// 原本整段讀資料都鎖著（最長 30 秒），登記只等 10 秒，新行程會起不來。
func TestRegisterNotBlockedByLongStatsQuery(t *testing.T) {
	ctx := t.Context()
	a, url := storetest.OpenIsolatedURL(t)
	if err := a.Register(ctx); err != nil {
		t.Fatal(err)
	}
	inside, release := make(chan struct{}), make(chan struct{})
	store.SetStepHook(a, func(step string) {
		if step == "read" {
			close(inside)
			<-release
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := a.EachOpsMatch(context.WithoutCancel(ctx), 0, 60_000, func(*store.OpsMatch) error { return nil })
		done <- err
	}()
	<-inside // 統計請求停在讀資料
	b, err := store.OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rerr := b.Register(rctx)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rerr != nil {
		t.Errorf("統計請求讀資料期間，新行程的登記應不必等它：%v", rerr)
	}
}

// 快審（第 3 項那張）：被擋下的場在交易提交之後才計數；同一場寫到一半失敗（落庫器會重試）不多算。
func TestFencedCountedAfterCommit(t *testing.T) {
	ctx := t.Context()
	pg := storetest.OpenIsolated(t)
	if err := pg.Register(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pg.Retire(ctx); err != nil { // 標成下線之後的寫入都被擋下
		t.Fatal(err)
	}
	m := &store.Match{ID: ids.UUID(), RulesVersion: 1, StartedAt: fenceBase, EndedAt: fenceBase.Add(90 * time.Second), Replay: []byte{1}}
	m.Seed[0], m.Commit[0] = 1, 2
	for s := range m.Players {
		m.Players[s] = store.MatchPlayer{Seat: uint8(s)}
	}
	if err := pg.SaveMatch(ctx, m); err == nil { // 重播的結果欄是 NULL：寫完場次之後才失敗
		t.Fatal("重播缺結果時應寫入失敗")
	}
	if n := pg.Fenced(); n != 0 {
		t.Errorf("交易失敗時不應計數，得 %d", n)
	}
	m.Result = []byte{2}
	if err := pg.SaveMatch(ctx, m); err != nil {
		t.Fatal(err)
	}
	if n := pg.Fenced(); n != 1 {
		t.Errorf("重試成功之後應恰好計 1，得 %d", n)
	}
}

// 時鐘偏差（RULES.md「完整界線」）：行程比資料庫慢 5 秒時，登記之後約 5 秒內開的場被擋下（照寫、統計不讀），之後開的照常。
func TestSlowClockFencesOnlyFirstSeconds(t *testing.T) {
	h := newHarness(t, correctImpl)
	b := h.start("B", -5*time.Second)
	early := b.open()
	h.advance(2 * time.Second)
	b.finish(early, time.Second, false)
	if n := b.pg.Fenced(); n != 1 {
		t.Errorf("登記後馬上開的場（行程時間早於登記時資料庫的現在）應被擋下，擋下 %d 場", n)
	}
	h.advance(5 * time.Second)
	b.tick()
	late := b.open()
	h.advance(2 * time.Second)
	b.finish(late, time.Second, false)
	b.tick()
	if n := b.pg.Fenced(); n != 1 {
		t.Errorf("偏差的秒數過了之後開的場不應被擋下，共擋下 %d 場", n)
	}
}
