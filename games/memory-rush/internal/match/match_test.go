package match

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
)

type fakeRooms struct {
	mu      sync.Mutex
	started []*room.Room
	at      []time.Time
	count   int
	ended   map[string]bool
}

// end 模擬房間結束（從登錄表移除）。
func (f *fakeRooms) end(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ended == nil {
		f.ended = map[string]bool{}
	}
	f.ended[id] = true
}

func (f *fakeRooms) Active(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.started {
		if r.ID() == id {
			return !f.ended[id]
		}
	}
	return false
}

func (f *fakeRooms) Start(_ context.Context, r *room.Room) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, r)
	f.at = append(f.at, time.Now()) // synctest 假時鐘
}

func (f *fakeRooms) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.count
}

func newManager(t *testing.T, rooms *fakeRooms, maxRooms int) *Manager {
	t.Helper()
	n := 0
	var mu sync.Mutex
	return New(Config{
		Wait: 3 * time.Second, HelloWait: 5 * time.Second, MaxRooms: maxRooms, Clock: clock.Real{}, Rooms: rooms,
		RoomMetrics: room.NewMetrics(nil), Logger: slog.New(slog.DiscardHandler),
		NewID: func() string {
			mu.Lock()
			defer mu.Unlock()
			n++
			return fmt.Sprintf("id-%d", n)
		},
		NewSeed:    func() prf.Seed { return prf.Seed{1} },
		NewBotSeed: func() uint64 { return 7 },
	}, nil)
}

// run 在 bubble 內啟動 manager，回傳停止函式（停止後才離開 bubble，避免 goroutine 洩漏）。
func run(m *Manager) func() {
	ctx, cancel := context.WithCancel(context.Background())
	go m.Run(ctx)
	return func() {
		cancel()
		<-m.done
	}
}

type joined struct {
	t   Ticket
	err error
	at  time.Time
}

func joinAsync(ctx context.Context, m *Manager, id string) <-chan joined {
	ch := make(chan joined, 1)
	go func() {
		t, err := m.Join(ctx, Player{ID: id, Name: id})
		ch <- joined{t, err, time.Now()} // synctest 假時鐘
	}()
	return ch
}

func TestFourPlayersStartWithoutWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		start := time.Now() // synctest 假時鐘
		chs := make([]<-chan joined, 0, 4)
		for i := range 4 {
			chs = append(chs, joinAsync(t.Context(), m, fmt.Sprintf("p%d", i)))
			synctest.Wait()
		}
		seen := map[uint8]bool{}
		for _, ch := range chs {
			j := <-ch
			if j.err != nil {
				t.Fatalf("join: %v", j.err)
			}
			if j.at != start {
				t.Errorf("湊滿 4 人應立刻開房，實際等了 %v", j.at.Sub(start))
			}
			if j.t.RoomID != chs2room(rooms) || seen[j.t.Seat] {
				t.Errorf("座位重複或房間不一致：%+v", j.t)
			}
			seen[j.t.Seat] = true
		}
		if len(rooms.started) != 1 {
			t.Fatalf("應只建立 1 間房，實際 %d", len(rooms.started))
		}
		for i, s := range rooms.started[0].Seats() {
			if s.IsBot || s.PlayerID != fmt.Sprintf("p%d", i) {
				t.Errorf("座位 %d 應是依抵達順序的真人，實際 %+v", i, s)
			}
		}
	})
}

func chs2room(f *fakeRooms) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.started) == 0 {
		return ""
	}
	return f.started[0].ID()
}

func TestBotsFillAfterWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		start := time.Now() // synctest 假時鐘
		j := <-joinAsync(t.Context(), m, "solo")
		if j.err != nil {
			t.Fatal(j.err)
		}
		if got := j.at.Sub(start); got != 3*time.Second {
			t.Errorf("單人應等滿 3 秒才開房，實際 %v", got)
		}
		seats := rooms.started[0].Seats()
		if seats[0].IsBot || seats[0].PlayerID != "solo" || j.t.Seat != 0 {
			t.Errorf("真人應坐 0 號：%+v seat=%d", seats[0], j.t.Seat)
		}
		for i := 1; i < 4; i++ {
			if !seats[i].IsBot || seats[i].PlayerID != "" {
				t.Errorf("座位 %d 應由 bot 補位：%+v", i, seats[i])
			}
		}
	})
}

func TestBusyWhenRoomLimitReached(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{count: 2}
		m := newManager(t, rooms, 2)
		stop := run(m)
		defer stop()
		j := <-joinAsync(t.Context(), m, "late")
		if !errors.Is(j.err, ErrBusy) {
			t.Fatalf("房間數達上限應回 ErrBusy，實際 %v", j.err)
		}
		if len(rooms.started) != 0 {
			t.Fatal("不應建立房間")
		}
	})
}

func TestDrainRejectsQueuedAndNew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		queued := joinAsync(t.Context(), m, "queued")
		synctest.Wait()
		m.Drain()
		if j := <-queued; !errors.Is(j.err, ErrShuttingDown) {
			t.Fatalf("排隊中的請求應回 ErrShuttingDown，實際 %v", j.err)
		}
		if j := <-joinAsync(t.Context(), m, "after"); !errors.Is(j.err, ErrShuttingDown) {
			t.Fatalf("關機後的新請求應回 ErrShuttingDown，實際 %v", j.err)
		}
		if len(rooms.started) != 0 {
			t.Fatal("關機中不應建立房間")
		}
	})
}

func TestCancelledRequestLeavesLobby(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		start := time.Now() // synctest 假時鐘
		ctx, cancel := context.WithCancel(t.Context())
		gone := joinAsync(ctx, m, "gone")
		time.Sleep(time.Second) // synctest 假時鐘
		cancel()
		if j := <-gone; j.err == nil {
			t.Fatal("取消的請求應回錯誤")
		}
		time.Sleep(500 * time.Millisecond) // synctest 假時鐘
		j := <-joinAsync(t.Context(), m, "stay")
		if j.err != nil {
			t.Fatal(j.err)
		}
		if got := j.at.Sub(start); got != 4500*time.Millisecond {
			t.Errorf("等待應從留下的人重新計時（1.5 秒＋3 秒），實際 %v", got)
		}
		seats := rooms.started[0].Seats()
		if seats[0].PlayerID != "stay" || !seats[1].IsBot {
			t.Errorf("取消者不應佔座位：%+v", seats)
		}
	})
}

func TestSamePlayerTwiceKeepsOneSeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		first := joinAsync(t.Context(), m, "dup")
		synctest.Wait()
		second := joinAsync(t.Context(), m, "dup")
		if j := <-first; !errors.Is(j.err, ErrSuperseded) {
			t.Fatalf("舊請求應回 ErrSuperseded，實際 %v", j.err)
		}
		if j := <-second; j.err != nil {
			t.Fatal(j.err)
		}
		humans := 0
		for _, s := range rooms.started[0].Seats() {
			if !s.IsBot {
				humans++
			}
		}
		if humans != 1 {
			t.Errorf("同一位玩家只能佔一個座位，實際 %d", humans)
		}
	})
}

// 已坐在進行中房間的玩家再配對一次，立即回原座位，不排隊、不開新房（protocol.md §4）。
// 2026-12-05 安全審查：同一個訪客反覆配對，每 3 秒開一間由 bot 補滿的新房，很快就把房間上限佔滿。
func TestRejoinWhileSeatedReturnsSameSeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		first := <-joinAsync(t.Context(), m, "p1")
		if first.err != nil {
			t.Fatal(first.err)
		}
		start := time.Now() // synctest 假時鐘
		again := <-joinAsync(t.Context(), m, "p1")
		if again.err != nil || again.t != first.t {
			t.Fatalf("應回原座位 %+v，實際 %+v（%v）", first.t, again.t, again.err)
		}
		if again.at != start {
			t.Errorf("回原座位不必排隊，實際等了 %v", again.at.Sub(start))
		}
		if len(rooms.started) != 1 {
			t.Fatalf("不應再開房，實際 %d 間", len(rooms.started))
		}

		rooms.end(first.t.RoomID)
		next := <-joinAsync(t.Context(), m, "p1")
		if next.err != nil || next.t.RoomID == first.t.RoomID || len(rooms.started) != 2 {
			t.Errorf("原房間結束後應照常配對新房：%+v（%v），共 %d 間", next.t, next.err, len(rooms.started))
		}
	})
}

// 關機排空開始後不再開房：Drained 關閉之後不會再有 Rooms.Start，Hub.Wait 才不會和新房間的登錄競爭
// （backend.md §8 第 1 步）。Drain 剛好落在湊人計時器到期的同一瞬間，最容易競爭。
func TestNoRoomStartsAfterDrained(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		ch := joinAsync(t.Context(), m, "p1")
		synctest.Wait()
		time.Sleep(3 * time.Second) // synctest 假時鐘：湊人計時器此刻到期
		m.Drain()
		<-m.Drained()
		rooms.mu.Lock()
		n := len(rooms.started)
		rooms.mu.Unlock()
		<-ch
		time.Sleep(10 * time.Second) // synctest 假時鐘
		rooms.mu.Lock()
		defer rooms.mu.Unlock()
		if len(rooms.started) != n {
			t.Errorf("Drained 之後又開了房：%d → %d", n, len(rooms.started))
		}
	})
}
