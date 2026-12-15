package app

import (
	"context"
	"sync"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/room"
)

// roomHub 是房間登錄表（*room.Hub）。
type roomHub interface {
	match.Rooms
	Get(id string) (*room.Room, bool)
}

// trackedRooms 記下每間房開房的時刻，給完整界線的水位用（RULES.md「完整界線」、store.Fence）：
// 房間還在登錄表裡，它的統計資料就可能還沒落庫；它的每一筆紀錄都不早於開房時刻（同一個時鐘）。
type trackedRooms struct {
	hub   roomHub
	clock clock.Clock

	mu   sync.Mutex
	live map[string]int64 // 房間編號 → 開房時刻（毫秒）
}

func newTrackedRooms(hub roomHub, clk clock.Clock) *trackedRooms {
	return &trackedRooms{hub: hub, clock: clk, live: make(map[string]int64)}
}

// Start 記下開房時刻再交給登錄表。鎖著做完兩件事：floor 看到這一筆時，房間一定已在登錄表裡。
func (t *trackedRooms) Start(ctx context.Context, r *room.Room) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked() // 記憶體儲存不跑續約、不呼叫 floor：開房時也清，記錄不會一直長大
	t.live[r.ID()] = t.clock.Now().UnixMilli()
	t.hub.Start(ctx, r)
}

// pruneLocked 刪掉已離開登錄表的房間（呼叫端拿著鎖）。
func (t *trackedRooms) pruneLocked() {
	for id := range t.live {
		if _, ok := t.hub.Get(id); !ok {
			delete(t.live, id)
		}
	}
}

// Count 實作 match.Rooms。
func (t *trackedRooms) Count() int { return t.hub.Count() }

// Active 實作 match.Rooms。
func (t *trackedRooms) Active(id string) bool { return t.hub.Active(id) }

// floor 回傳「現在」與還在登錄表裡的房間最早的開房時刻較早的一個（毫秒），已離開登錄表的房間順便刪掉。
// 房間離開登錄表之前已把結果交給落庫器（store.Writer.Floor 接手），所以呼叫端要先問這裡、再問落庫器。
// 之後才開的房，開房時刻不早於這次讀到的「現在」。
func (t *trackedRooms) floor() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked()
	f := t.clock.Now().UnixMilli()
	for _, at := range t.live {
		f = min(f, at)
	}
	return f
}
