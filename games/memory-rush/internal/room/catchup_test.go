package room

import (
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// histogram 讀出指定直方圖的樣本數與總和（只經 Gather，不多加 testutil 依賴）。
func histogram(t *testing.T, reg *prometheus.Registry, name string) (uint64, float64) {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() == name {
			h := mf.GetMetric()[0].GetHistogram()
			return h.GetSampleCount(), h.GetSampleSum()
		}
	}
	t.Fatalf("找不到指標 %s", name)
	return 0, 0
}

// room 依牆上時間決定該跑到第幾個 tick（netcode.md §2：把「牆上時間」變成「第幾個 tick 的輸入」）。
// actor 忙或被排程延遲時，醒來可能已過了好幾個 tick 的排程時刻；醒來只跑一個的話，整局在牆上時間被拉長，
// 用戶端以 S×50+e 估的伺服器時鐘被迫跳動。tick 延遲指標要量每一個 tick 實際跑的時刻與排程差。
// 2026-12-05 L5：每 tick 只花 0.2 ms，延遲 p99 卻到 728 ms——丟掉的 tick 從沒補回，延遲一路累積。
func TestRoomCatchesUpMissedTicks(t *testing.T) {
	var seats [rules.Seats]Seat
	for i := range seats {
		seats[i] = Seat{Name: "bot", IsBot: true}
	}
	reg := prometheus.NewRegistry()
	r := New(Config{
		ID: "r1", MatchID: "m1", Seats: seats, Clock: clock.Real{}, Persister: &countingPersister{},
		Metrics: NewMetrics(reg),
		Logger:  slog.New(slog.DiscardHandler),
	})
	ctx := t.Context()
	t0 := clock.Real{}.Now()
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	at0 := func(tick int) time.Time { return at(tick * 50) }
	r.begin(ctx, t0)

	wake := func(ms int, want uint32, why string) {
		t.Helper()
		r.onTick(ctx, at(ms))
		if r.state.Tick != want {
			t.Fatalf("%s：%d ms 醒來後應在 tick %d，實際 %d", why, ms, want, r.state.Tick)
		}
	}
	wake(50, 1, "準時")
	wake(100, 2, "準時")
	wake(400, 8, "卡住 300 ms，中間的 tick 被丟掉")
	n, sum := histogram(t, reg, "mr_tick_lateness_seconds")
	if n != 8 {
		t.Errorf("每跑一個 tick 記一筆延遲，應有 8 筆，實際 %d", n)
	}
	// 補跑的 tick 3–8 排程在 150…400 ms，都在 400 ms 才跑：延遲 250+200+150+100+50+0 = 750 ms。
	if math.Abs(sum-0.75) > 1e-6 {
		t.Errorf("延遲總和應為 0.75 秒（每個補跑的 tick 各記實際與排程差），實際 %v", sum)
	}
	wake(449, 8, "排程時刻（450 ms）還沒到就不跑")
	wake(450, 9, "剛好到期就跑")
	wake(520, 10, "晚 20 ms 醒來：只有 tick 10 到期，不多跑")
	// 上限照規格寫死成字面值（netcode §2、§13：一次最多 10 個），不引用實作的常數。
	wake(520+10_000, 20, "落後太多時一次最多補 10 個，不讓 actor 卡在補跑裡")
	if at, ok := r.nextWake(); !ok || !at.Equal(at0(21)) {
		t.Fatalf("補到上限後，下一次喚醒應是還沒跑的 tick 21（已過期，會立刻再醒），實際 %v（ok=%v）", at.Sub(t0), ok)
	}

	// 補跑跨過局終時停在 1800，不多跑；結算後房間關閉。
	for ms := 20_000; !r.closed; ms += 50 * 10 {
		r.onTick(ctx, at(ms))
	}
	if r.state.Tick != rules.RoundTicks || r.state.Phase != rules.PhaseSettling {
		t.Fatalf("局終應停在 tick %d、SETTLING，實際 tick %d、階段 %d", rules.RoundTicks, r.state.Tick, r.state.Phase)
	}
}
