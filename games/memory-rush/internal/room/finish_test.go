package room

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
)

// syncPersister 模擬落庫佇列已滿：Enqueue 一律回 false，記下每次同步寫入時房間的狀態。
type syncPersister struct {
	r      *Room
	calls  int
	closed []bool
	ended  []bool
	replay []bool
}

func (p *syncPersister) Enqueue(*Outcome) bool { return false }

func (p *syncPersister) SaveNow(_ context.Context, o *Outcome) error {
	p.calls++
	p.closed = append(p.closed, p.r.closed)
	p.ended = append(p.ended, p.r.Ended())
	p.replay = append(p.replay, o.Replay != nil)
	return errors.New("資料庫掛了")
}

// 落庫佇列滿時，局終結果改走同步寫入（backend.md §4）。房間要先送完結算、關線，再同步寫；
// 重試規則只在落庫器一處（store.Writer），房間不自己重試。
// 2026-12-05 審查：房間原本先在 actor 裡自己重試最多 15 秒才關線，期間重連的玩家拿不到結算。
func TestFinishClosesBeforeSyncPersist(t *testing.T) {
	p := &syncPersister{}
	var seats [rules.Seats]Seat
	for i := range seats {
		seats[i] = Seat{Name: "bot", IsBot: true}
	}
	r := New(Config{
		ID: "r1", MatchID: "m1", Seats: seats, Clock: clock.Real{}, Persister: p,
		Metrics: NewMetrics(prometheus.NewRegistry()),
		Logger:  slog.New(slog.DiscardHandler),
	})
	p.r = r
	now := clock.Real{}.Now()
	r.begin(t.Context(), now)
	r.finish(t.Context(), now)

	if p.calls != 1 {
		t.Fatalf("房間只交給落庫器一次（重試在落庫器裡），實際 %d 次", p.calls)
	}
	if !p.closed[0] {
		t.Error("同步寫入時房間應已關線，玩家不必等資料庫")
	}
	if !p.ended[0] {
		t.Error("同步寫入期間房間應已對外標成結束，配對才不會把玩家送回這間已關的房")
	}
	if p.replay[0] {
		t.Error("佇列滿時應丟掉重播、只寫局終結果")
	}
}

// countingPersister 記錄房間有沒有把結果交出來。
type countingPersister struct{ n int }

func (p *countingPersister) Enqueue(*Outcome) bool                   { p.n++; return true }
func (p *countingPersister) SaveNow(context.Context, *Outcome) error { p.n++; return nil }

// 等滿 HelloWait 都沒有任何真人連上時，房間直接關閉：不開局、不落庫（game-rules.md §2 WAITING）。
// 2026-12-05 安全審查：配對後不連線，房間照樣由 bot 打完 90 秒，配對灌房的成本極低。
func TestRoomClosesWhenNoHumanConnects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &countingPersister{}
		seats := [rules.Seats]Seat{{PlayerID: "p1", Name: "p1"}}
		for i := 1; i < rules.Seats; i++ {
			seats[i] = Seat{Name: "bot", IsBot: true}
		}
		r := New(Config{
			ID: "r1", MatchID: "m1", Seats: seats, HelloWait: 5 * time.Second, Clock: clock.Real{}, Persister: p,
			Metrics: NewMetrics(prometheus.NewRegistry()),
			Logger:  slog.New(slog.DiscardHandler),
		})
		start := time.Now() // synctest 假時鐘
		ctx, cancel := context.WithCancel(t.Context())
		defer func() { cancel(); <-r.Done() }()
		go r.Run(ctx)
		select {
		case <-r.Done():
		case <-time.After(10 * time.Second): // synctest 假時鐘
			t.Fatal("沒有真人連上，房間應在 HelloWait 後關閉")
		}
		if got := time.Since(start); got > 5*time.Second+TickInterval { // synctest 假時鐘
			t.Errorf("應在 HelloWait 到期時關閉，實際 %v", got)
		}
		if p.n != 0 {
			t.Errorf("沒開局的房間不落庫，實際交出 %d 次", p.n)
		}
	})
}
