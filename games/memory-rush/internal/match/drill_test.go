package match

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
)

func joinAs(ctx context.Context, m *Manager, p Player) <-chan joined {
	ch := make(chan joined, 1)
	go func() {
		t, err := m.Join(ctx, p)
		ch <- joined{t, err, time.Now()} // synctest 假時鐘
	}()
	return ch
}

// roomsMixed 回報有沒有哪一間房同時坐了不同組的人（真人一組、每個演練各一組）；group 是玩家編號 → 演練編號。
// startedCount 是已開的房數（manager 的 goroutine 會同時寫，要拿鎖讀）。
func startedCount(f *fakeRooms) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.started)
}

func roomsMixed(f *fakeRooms, group map[string]string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.started {
		first, seen := "", false
		for _, s := range r.Seats() {
			if s.IsBot {
				continue
			}
			g, ok := group[s.PlayerID]
			if !ok {
				return fmt.Sprintf("房 %s 坐了沒排過隊的 %q", r.ID(), s.PlayerID)
			}
			if seen && g != first {
				return fmt.Sprintf("房 %s 混了演練 %q 與 %q：%+v", r.ID(), first, g, r.Seats())
			}
			first, seen = g, true
		}
	}
	return ""
}

// 驗收 m-drill S4（SPEC §9「演練與真人不同房」）：只差一個座位就滿房時來了演練，也不會被配進真人房；
// 真人照樣等滿 Wait 由 bot 補位，演練自己一房。
func TestDrillDoesNotFillHumanRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		start := time.Now() // synctest 假時鐘
		humans := make([]<-chan joined, 0, 3)
		for i := range 3 {
			humans = append(humans, joinAs(t.Context(), m, Player{ID: fmt.Sprintf("h%d", i), Name: "h"}))
			synctest.Wait()
		}
		drill := joinAs(t.Context(), m, Player{ID: "d", Name: "d", Drill: "d1"})
		synctest.Wait()
		if n := startedCount(rooms); n != 0 {
			t.Fatalf("演練補上第 4 個座位不該開房，實際開了 %d 間", n)
		}
		for _, ch := range append(humans, drill) {
			j := <-ch
			if j.err != nil {
				t.Fatal(j.err)
			}
			if got := j.at.Sub(start); got != 3*time.Second {
				t.Errorf("應等滿 3 秒才開房，實際 %v", got)
			}
		}
		if n := startedCount(rooms); n != 2 {
			t.Fatalf("真人與演練應各一房，實際 %d 間", n)
		}
		if msg := roomsMixed(rooms, map[string]string{"h0": "", "h1": "", "h2": "", "d": "d1"}); msg != "" {
			t.Error(msg)
		}
	})
}

// 同一個演練的不同族群坐同一房（族群互相比較就靠這個）；不同演練各自一房。
func TestDrillGroupsByDrillID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 10)
		stop := run(m)
		defer stop()
		start := time.Now() // synctest 假時鐘
		group := map[string]string{}
		var chs []<-chan joined
		for i := range 4 {
			id := fmt.Sprintf("a%d", i)
			group[id] = "d1"
			chs = append(chs, joinAs(t.Context(), m, Player{ID: id, Name: id, Drill: "d1"}))
			synctest.Wait()
			if i == 1 {
				group["x"] = "d2"
				chs = append(chs, joinAs(t.Context(), m, Player{ID: "x", Name: "x", Drill: "d2"}))
				synctest.Wait()
			}
		}
		if n := startedCount(rooms); n != 1 {
			t.Fatalf("同一個演練湊滿 4 人應立刻開房，實際 %d 間", n)
		}
		for _, ch := range chs {
			if j := <-ch; j.err != nil {
				t.Fatal(j.err)
			} else if j.t.RoomID == "" || j.at.Sub(start) > 3*time.Second {
				t.Errorf("座位或等待不對：%+v 等了 %v", j.t, j.at.Sub(start))
			}
		}
		if msg := roomsMixed(rooms, group); msg != "" {
			t.Error(msg)
		}
	})
}

// 每一組排隊中的人都會開一間房，所以排隊的組數也算進房間上限。
func TestPendingGroupsCountTowardRoomLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{count: 1}
		m := newManager(t, rooms, 2)
		stop := run(m)
		defer stop()
		human := joinAs(t.Context(), m, Player{ID: "h", Name: "h"})
		synctest.Wait()
		if j := <-joinAs(t.Context(), m, Player{ID: "d", Name: "d", Drill: "d1"}); !errors.Is(j.err, ErrBusy) {
			t.Errorf("已有 1 間房、1 組排隊，上限 2：新的一組應回 ErrBusy，得 %v", j.err)
		}
		if j := <-human; j.err != nil {
			t.Fatal(j.err)
		}
	})
}

// 性質測試（SPEC §9「演練與真人不同房」，可中途入座的三種順序）：真人與兩個演練隨機交錯抵達、取消、斷線重連、房間結束，
// 任何時候開出的房都只有同一組的人。固定種子加一個隨機種子；失敗時印出種子。
func TestDrillLobbiesNeverMix(t *testing.T) {
	seeds := []uint64{1, 2, 3, 4, 5, 6, 7, 8, 42, 1234, ids.Uint64()}
	for _, seed := range seeds {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { neverMix(t, seed) })
		})
	}
}

func neverMix(t *testing.T, seed uint64) {
	t.Helper()
	rng := splitmix(seed)
	rooms := &fakeRooms{}
	m := newManager(t, rooms, 1000)
	stop := run(m)
	defer stop()
	drills := []string{"", "", "d1", "d2"} // 真人與演練各半
	group := map[string]string{}
	type pending struct {
		p      Player
		ch     <-chan joined
		cancel context.CancelFunc
	}
	var live []pending
	var seated []Player
	for step := range 200 {
		switch k := rng.intn(10); {
		case k < 6: // 新的人來排隊
			p := Player{ID: fmt.Sprintf("p%d", step), Name: "p", Drill: drills[rng.intn(len(drills))]}
			group[p.ID] = p.Drill
			ctx, cancel := context.WithCancel(t.Context())
			live = append(live, pending{p, joinAs(ctx, m, p), cancel})
		case k < 7 && len(live) > 0: // 排隊中的人斷線
			live[rng.intn(len(live))].cancel()
		case k < 9 && len(seated) > 0: // 已入座的人斷線後重連
			p := seated[rng.intn(len(seated))]
			ctx, cancel := context.WithCancel(t.Context())
			live = append(live, pending{p, joinAs(ctx, m, p), cancel})
		default: // 一間房結束
			rooms.mu.Lock()
			if n := len(rooms.started); n > 0 {
				id := rooms.started[rng.intn(n)].ID()
				rooms.mu.Unlock()
				rooms.end(id)
			} else {
				rooms.mu.Unlock()
			}
		}
		time.Sleep(time.Duration(rng.intn(1500)) * time.Millisecond) // synctest 假時鐘
		synctest.Wait()
		rest := live[:0]
		for _, q := range live {
			select {
			case j := <-q.ch:
				q.cancel()
				if j.err == nil {
					seated = append(seated, q.p)
				}
			default:
				rest = append(rest, q)
			}
		}
		live = rest
		if msg := roomsMixed(rooms, group); msg != "" {
			t.Fatalf("種子 %d 第 %d 步：%s", seed, step, msg)
		}
	}
	for _, q := range live {
		q.cancel()
	}
	time.Sleep(4 * time.Second) // synctest 假時鐘：讓還在排隊的組到期開房
	synctest.Wait()
	if msg := roomsMixed(rooms, group); msg != "" {
		t.Fatalf("種子 %d 結束時：%s", seed, msg)
	}
	if n := startedCount(rooms); n < 10 {
		t.Fatalf("種子 %d 只開了 %d 間房，情境太少，測不到混房", seed, n)
	}
}

// splitmix 是測試用的決定性亂數（全 repo 規則不准 math/rand；種子印在子測試名稱與失敗訊息裡）。
type splitmix uint64

func (s *splitmix) intn(n int) int {
	*s += 0x9e3779b97f4a7c15
	z := uint64(*s)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return int((z ^ (z >> 31)) % uint64(n))
}

// roomOf 回傳坐著 player 的那間房的編號。
func roomOf(t *testing.T, f *fakeRooms, player string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.started {
		for _, s := range r.Seats() {
			if s.PlayerID == player {
				return r.ID()
			}
		}
	}
	t.Fatalf("找不到 %s 的房間", player)
	return ""
}

// 資安快審（演練那張）：持演練憑證的人用很多個演練編號，最多只能占到房間上限的四分之一（打著的加排隊中的），真人不受影響；
// 演練的房間結束後才空出名額。
func TestDrillRoomsCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rooms := &fakeRooms{}
		m := newManager(t, rooms, 8) // 演練最多 2 間
		stop := run(m)
		defer stop()
		d1 := joinAs(t.Context(), m, Player{ID: "a", Name: "a", Drill: "d1"})
		d2 := joinAs(t.Context(), m, Player{ID: "b", Name: "b", Drill: "d2"})
		synctest.Wait()
		if j := <-joinAs(t.Context(), m, Player{ID: "c", Name: "c", Drill: "d3"}); !errors.Is(j.err, ErrBusy) {
			t.Errorf("兩組演練排隊中：第三個演練應回 ErrBusy，得 %v", j.err)
		}
		human := joinAs(t.Context(), m, Player{ID: "h", Name: "h"})
		for _, ch := range []<-chan joined{d1, d2, human} {
			if j := <-ch; j.err != nil {
				t.Fatalf("演練占滿名額時，排隊中的組與真人照常開房：%v", j.err)
			}
		}
		if j := <-joinAs(t.Context(), m, Player{ID: "c", Name: "c", Drill: "d3"}); !errors.Is(j.err, ErrBusy) {
			t.Errorf("兩間演練房還在打：第三個演練應回 ErrBusy，得 %v", j.err)
		}
		rooms.end(roomOf(t, rooms, "a"))
		d3 := joinAs(t.Context(), m, Player{ID: "c", Name: "c", Drill: "d3"})
		if j := <-d3; j.err != nil {
			t.Errorf("一間演練房結束後應空出名額，得 %v", j.err)
		}
	})
}
