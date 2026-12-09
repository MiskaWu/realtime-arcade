package app

import (
	"runtime"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/lines"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// containerBudget 是記憶體儲存塞滿時可以用的堆積：容器的 GOMEMLIMIT 96 MiB 的一半，另一半留給連線與執行環境。
const containerBudget = 48 << 20

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// 玩到記憶體儲存上限的兩倍（中間會移除最久沒動的玩家），堆積不得超過預算。不平行跑：量的是整個行程的堆積。
func TestMemoryStoreFitsTheContainer(t *testing.T) {
	reg, err := engine.NewRegistry(lines.New())
	if err != nil {
		t.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	title := cat.Titles()[0]
	svc, err := service(title, "", settle.NewMemory(memoryLimit), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, base, peak := t.Context(), liveHeap(), uint64(0)
	for rounds := 0; rounds < 2*memoryLimit; {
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
				t.Fatalf("第 %d 局：%v", rounds, err)
			}
			if _, err := svc.Ack(ctx, player, r.ID); err != nil {
				t.Fatal(err)
			}
			rounds++
		}
		if rounds%(memoryLimit/4) < 50 {
			if h := liveHeap(); h > base {
				peak = max(peak, h-base)
			}
		}
	}
	t.Logf("上限 %d，堆積最多 %.1f MB", memoryLimit, float64(peak)/(1<<20))
	if peak > containerBudget {
		t.Fatalf("記憶體儲存塞滿時用了 %.1f MB，超過 %d MB", float64(peak)/(1<<20), containerBudget>>20)
	}
}
