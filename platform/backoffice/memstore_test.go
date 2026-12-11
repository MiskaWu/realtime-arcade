package backoffice_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

// stubClient 回固定的界線，並回報回應者的開機編號（像經過 svclink 的用戶端那樣，statsapi.ReportOrigin）。
type stubClient struct {
	mu   sync.Mutex
	boot string
	cu   int64
}

func (s *stubClient) set(boot string, cu int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boot, s.cu = boot, cu
}

func (s *stubClient) Describe(ctx context.Context, _ *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	statsapi.ReportOrigin(ctx, statsapi.Origin{Slot: "a", Boot: s.boot})
	return &opsv1.DescribeResponse{InterfaceVersion: statsapi.InterfaceVersion}, nil
}

func (s *stubClient) QueryStats(ctx context.Context, _ *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	statsapi.ReportOrigin(ctx, statsapi.Origin{Slot: "a", Boot: s.boot})
	return &opsv1.QueryStatsResponse{CompleteUntilUnixMs: s.cu}, nil
}

func openTracker(t *testing.T) *backoffice.Tracker {
	t.Helper()
	tr, err := backoffice.OpenTracker(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// 驗收 BR10：SPEC §4 記憶體儲存的取用端例子。換了開機編號，M 從零重記、不標倒退；同一個開機編號之內倒退照標；
// 標記不因之後又換了開機編號而清掉。沒標記憶體儲存的遊戲換了開機編號照舊比較。
func TestMemoryStoreBootResetsBoundary(t *testing.T) {
	ctx := t.Context()
	query := func(t *testing.T, cl statsapi.Client) {
		t.Helper()
		if _, err := cl.QueryStats(ctx, &opsv1.QueryStatsRequest{}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("記憶體儲存", func(t *testing.T) {
		tr := openTracker(t)
		stub := &stubClient{}
		cl := tr.Track(gameID, true, stub)
		stub.set("b1", 130)
		query(t, cl)
		stub.set("b2", 90)
		query(t, cl)
		if tr.Regressed(gameID) {
			t.Fatal("換了開機編號（b1 → b2），回 90 不算倒退")
		}
		if m := tr.Begin(gameID); m != 90 {
			t.Fatalf("換了開機編號後 M 要從零重記，應該是 90，得到 %d", m)
		}
		stub.set("b2", 80)
		query(t, cl)
		if !tr.Regressed(gameID) {
			t.Fatal("同一個開機編號 b2 之內 90 → 80 要標倒退")
		}
		stub.set("b3", 200)
		query(t, cl)
		if !tr.Regressed(gameID) {
			t.Fatal("換了開機編號不清掉「界線倒退」的標記，要人工清除")
		}
	})

	t.Run("落庫的遊戲照舊比較", func(t *testing.T) {
		tr := openTracker(t)
		stub := &stubClient{}
		cl := tr.Track(gameID, false, stub)
		stub.set("b1", 130)
		query(t, cl)
		stub.set("b2", 90)
		query(t, cl)
		if !tr.Regressed(gameID) {
			t.Fatal("沒標記憶體儲存：換了開機編號回比 M 早的界線也要標倒退")
		}
	})

	t.Run("沒有開機編號就照舊比較", func(t *testing.T) {
		tr := openTracker(t)
		stub := &stubClient{}
		cl := tr.Track(gameID, true, stub)
		stub.set("", 130)
		query(t, cl)
		stub.set("", 90)
		query(t, cl)
		if !tr.Regressed(gameID) {
			t.Fatal("回應沒帶開機編號時分不出是不是重啟，照舊比較")
		}
	})
}

// bootClient 包住替身，Describe 與查詢分別回報各自的開機編號。
type bootClient struct {
	statsapi.Client
	mu                     sync.Mutex
	describeBoot, statBoot string
}

func (c *bootClient) set(describeBoot, statBoot string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.describeBoot, c.statBoot = describeBoot, statBoot
}

func (c *bootClient) Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	c.mu.Lock()
	b := c.describeBoot
	c.mu.Unlock()
	statsapi.ReportOrigin(ctx, statsapi.Origin{Slot: "a", Boot: b})
	return c.Client.Describe(ctx, req)
}

func (c *bootClient) QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	c.mu.Lock()
	b := c.statBoot
	c.mu.Unlock()
	statsapi.ReportOrigin(ctx, statsapi.Origin{Slot: "a", Boot: b})
	return c.Client.QueryStats(ctx, req)
}

// 驗收 BR10：一次刷新的回應來自不同的開機編號（Describe 是 b1、查詢是 b2），那款這次不顯示；
// 下一次全部來自 b2 照常顯示，頁面寫明數字從這次啟動起。落庫的遊戲不看開機編號。
func TestMemoryStoreMixedBootsHidden(t *testing.T) {
	h := newHarness(t, true)
	h.cfg.MemoryStore = true
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	bc := &bootClient{Client: liveClient{h.fake}}

	bc.set("b1", "b2")
	if g := gameOf(t, h.buildWith(bc)); g.Status != backoffice.StatusUnavailable {
		t.Fatalf("Describe 與查詢來自不同的啟動，應該暫時無法判斷，得到 %v", g.Status)
	}
	bc.set("b2", "b2")
	v := h.buildWith(bc)
	if g := gameOf(t, v); g.Status != backoffice.StatusOK || !g.MemoryStore {
		t.Fatalf("全部來自 b2 應該照常顯示、標記憶體儲存，得到 %v %v", g.Status, g.MemoryStore)
	}
	_, _, body := render(t, v, "/ops/?range=all")
	mustContain(t, body, "這款的統計只存在伺服器記憶體裡：伺服器重啟後從零重算，數字從這次啟動起。")

	stored := newHarness(t, true)
	stored.fake.Add(drillRec(at(10), "d1", 100, 90))
	sc := &bootClient{Client: liveClient{stored.fake}}
	sc.set("b1", "b2")
	v = stored.buildWith(sc)
	if g := gameOf(t, v); g.Status != backoffice.StatusOK || g.MemoryStore {
		t.Fatalf("落庫的遊戲不看開機編號，應該照常顯示、不標記憶體儲存，得到 %v %v", g.Status, g.MemoryStore)
	}
	_, _, body = render(t, v, "/ops/?range=all")
	mustNotContain(t, body, "伺服器記憶體")
}

// nilDescribe 的 Describe 回 (nil, nil)：用戶端的錯，不該讓刷新當掉。
type nilDescribe struct{ statsapi.Client }

func (nilDescribe) Describe(context.Context, *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	return nil, nil //nolint:nilnil // 測的就是這種用戶端
}

// 遊戲的用戶端 Describe 回 (nil, nil) 時，那款這次暫時無法判斷，不當掉、不誤報成版本不符。
func TestNilDescribeUnavailable(t *testing.T) {
	h := newHarness(t, true)
	if g := gameOf(t, h.buildWith(nilDescribe{liveClient{h.fake}})); g.Status != backoffice.StatusUnavailable {
		t.Fatalf("Describe 回 (nil, nil) 應該暫時無法判斷，得到 %v", g.Status)
	}
}
