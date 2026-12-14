package app

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
)

// stepClock 是只會讀的假時鐘：測試自己往前撥。
type stepClock struct{ now time.Time }

func (c *stepClock) Now() time.Time                       { return c.now }
func (c *stepClock) NewTicker(time.Duration) *time.Ticker { panic("不用") }
func (c *stepClock) NewTimer(time.Duration) *time.Timer   { panic("不用") }

// fakeHub 是房間登錄表的替身：Start 只登錄、不跑房間，end 讓房間離開登錄表。
type fakeHub struct{ rooms map[string]*room.Room }

func (h *fakeHub) Start(_ context.Context, r *room.Room) { h.rooms[r.ID()] = r }
func (h *fakeHub) Count() int                            { return len(h.rooms) }
func (h *fakeHub) Active(id string) bool                 { _, ok := h.rooms[id]; return ok }
func (h *fakeHub) Get(id string) (*room.Room, bool)      { r, ok := h.rooms[id]; return r, ok }
func (h *fakeHub) end(id string)                         { delete(h.rooms, id) }

// 完整界線的水位（RULES.md「完整界線」）：還在登錄表裡的房間，最早的開房時刻擋住水位；離開登錄表就不再擋，也不留在記錄裡。
func TestTrackedRoomsFloor(t *testing.T) {
	clk := &stepClock{now: time.UnixMilli(1_000_000)}
	hub := &fakeHub{rooms: map[string]*room.Room{}}
	tr := newTrackedRooms(hub, clk)
	t0 := clk.now.UnixMilli()
	if got := tr.floor(); got != t0 {
		t.Fatalf("沒有房間時是現在 %d，得 %d", t0, got)
	}
	tr.Start(t.Context(), room.New(room.Config{ID: "r1"}))
	clk.now = clk.now.Add(10 * time.Second)
	tr.Start(t.Context(), room.New(room.Config{ID: "r2"}))
	clk.now = clk.now.Add(5 * time.Second)
	if got := tr.floor(); got != t0 {
		t.Errorf("r1 還在：水位應停在它的開房時刻 %d，得 %d", t0, got)
	}
	hub.end("r1")
	if got, want := tr.floor(), t0+10_000; got != want {
		t.Errorf("r1 離開登錄表後應停在 r2 的開房時刻 %d，得 %d", want, got)
	}
	hub.end("r2")
	if got, want := tr.floor(), clk.now.UnixMilli(); got != want {
		t.Errorf("房間都離開後應是現在 %d，得 %d", want, got)
	}
	if n := len(tr.live); n != 0 {
		t.Errorf("離開登錄表的房間應從記錄刪掉，還有 %d 間", n)
	}
	if hub.Count() != tr.Count() || tr.Active("r1") {
		t.Error("Count 與 Active 應照登錄表")
	}
}

// 快審（第 3 項那張）：記憶體儲存不跑續約、不會呼叫 floor，開房時也要清掉已離開登錄表的房間，記錄不會一直長大。
func TestTrackedRoomsPruneOnStart(t *testing.T) {
	clk := &stepClock{now: time.UnixMilli(1_000_000)}
	hub := &fakeHub{rooms: map[string]*room.Room{}}
	tr := newTrackedRooms(hub, clk)
	for k := range 100 {
		id := "r" + strconv.Itoa(k)
		tr.Start(t.Context(), room.New(room.Config{ID: id}))
		hub.end(id)
	}
	if n := len(tr.live); n > 1 {
		t.Errorf("100 間房開完都結束、從沒呼叫 floor：記錄應只剩最後一間以內，得 %d 間", n)
	}
}
