package app

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// containerBudget 是記憶體儲存塞滿時可以用的堆積：容器的 GOMEMLIMIT 96 MiB 的一半，另一半留給統計紀錄（13 MiB 以內，opsstats 的 TestJournalFitsItsBudget）、連線與執行環境。
const containerBudget = 48 << 20

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// steppingClock 每被問一次時間就往前 13 秒，換種子不會碰到每分鐘 5 次的上限。
type steppingClock struct {
	clock.Real
	now time.Time
}

func (c *steppingClock) Now() time.Time {
	c.now = c.now.Add(13 * time.Second)
	return c.now
}

// 堆積不得超過預算。不平行跑：量的是整個行程的堆積。伺服器照開放的款式數平分上限（storeLimit），所以量款式最多的預備環境：
// 每一款各一個儲存、同時活著，每個儲存照下面三段負載塞滿，堆積合計不得超過預算。第三款的局多帶面額與每一轉，一局最重。
//   - 玩到這個儲存上限的兩倍（中間會移除最久沒動的玩家）。一筆裡最大的是局，所以只下注是最重的情況。
//   - 接著 600 位玩家（各款平分）各換 1000 次種子、不下注（資安審查 M1）。修之前揭露的種子全部留著、不算進上限，量到約 83 MB。
//   - 最後每一款一位玩家用最低線注一直轉，到被擋下（記住的局號到上限）或積分用完為止：修剪掉的局號要記住（同一局號最多結算一次），
//     這是單一玩家能讓儲存長到的最大量。上限本身的行為由 settle 的 TestMemoryRefusesNewRoundsWhenFull 測。
func TestMemoryStoreFitsTheContainer(t *testing.T) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	all, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := all.OpenIn(engine.StageNext)
	if err != nil {
		t.Fatal(err)
	}
	n := len(cat.Titles())
	limit := storeLimit(n)
	if n != len(all.Titles()) || n*limit > memoryLimit || limit < 1 {
		t.Fatalf("預備環境開 %d 款（全部 %d 款），每款上限 %d，合計超過 %d", n, len(all.Titles()), limit, memoryLimit)
	}
	clk := &steppingClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	svcs := make([]*settle.Service, n)
	for i, title := range cat.Titles() {
		if svcs[i], err = service(title, "", settle.NewMemory(limit), clk, func() (time.Time, func()) { return clk.Now(), func() {} }, nil); err != nil {
			t.Fatal(err)
		}
	}
	ctx, base, peak := t.Context(), liveHeap(), uint64(0)
	measure := func() float64 {
		if h := liveHeap(); h > base {
			peak = max(peak, h-base)
			return float64(h-base) / (1 << 20)
		}
		return 0
	}
	for i, title := range cat.Titles() {
		svc := svcs[i]
		for rounds := 0; rounds < 2*limit; {
			player := ids.UUID()
			st, err := svc.Open(ctx, player)
			if err != nil {
				t.Fatal(err)
			}
			acc, err := svc.Activate(ctx, player, "memory-test-client-seed", st.Account.Pending.Commit)
			if err != nil {
				t.Fatal(err)
			}
			for range 50 {
				r, err := svc.Spin(ctx, player, settle.SpinRequest{RoundID: ids.UUID(), Title: title.Model.ID, LineBet: 1, Commit: acc.Active.Commit})
				if err != nil {
					t.Fatalf("%s 第 %d 局：%v", title.Model.ID, rounds, err)
				}
				if _, err := svc.Ack(ctx, player, r.ID); err != nil {
					t.Fatal(err)
				}
				rounds++
			}
			if rounds%(limit/4) < 50 {
				measure()
			}
		}
	}
	spins := float64(peak) / (1 << 20)
	for i := range 600 {
		svc := svcs[i%n]
		player := ids.UUID()
		st, err := svc.Open(ctx, player)
		if err != nil {
			t.Fatal(err)
		}
		commit := st.Account.Pending.Commit
		for range 1000 {
			acc, err := svc.Activate(ctx, player, "memory-test-client-seed", commit)
			if err != nil {
				t.Fatal(err)
			}
			commit = acc.Pending.Commit
		}
	}
	churn := measure()
	played := 0
	for i, title := range cat.Titles() {
		played += playUntilStopped(t, svcs[i], title.Model.ID)
	}
	single := measure()
	runtime.KeepAlive(svcs) // 量完才放：否則量的時候儲存已經被回收，量到 0
	t.Logf("%d 款、每款上限 %d：下注時最多 %.1f MB，換種子之後 %.1f MB，每款一位玩家轉到停（共 %d 局）之後 %.1f MB",
		n, limit, spins, churn, played, single)
	if peak > containerBudget {
		t.Fatalf("記憶體儲存塞滿時用了 %.1f MB，超過 %d MB", float64(peak)/(1<<20), containerBudget>>20)
	}
}

// playUntilStopped 讓一位新玩家用最低線注一直轉，到被擋下（記住的局號到上限）或積分用完；回傳轉了幾局。
func playUntilStopped(t *testing.T, svc *settle.Service, titleID string) int {
	t.Helper()
	ctx, player := t.Context(), ids.UUID()
	st, err := svc.Open(ctx, player)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := svc.Activate(ctx, player, "memory-test-client-seed", st.Account.Pending.Commit)
	if err != nil {
		t.Fatal(err)
	}
	for played := 0; played < 100_000; played++ {
		r, err := svc.Spin(ctx, player, settle.SpinRequest{RoundID: ids.UUID(), Title: titleID, LineBet: 1, Commit: acc.Active.Commit})
		var rej *settle.Rejection
		if errors.As(err, &rej) && (rej.Code == settle.TitleUnavailable || rej.Code == settle.InsufficientCredits) {
			return played
		}
		if err != nil {
			t.Fatalf("第 %d 局：%v", played, err)
		}
		if _, err := svc.Ack(ctx, player, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("一位玩家轉了 10 萬局還沒停：記住的局號沒有上限")
	return 0
}
