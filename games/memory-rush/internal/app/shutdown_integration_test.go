//go:build integration

package app

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// hangStore 是卡住的資料庫：寫入一直等到 ctx 結束。
type hangStore struct{ *store.Memory }

func (hangStore) SaveMatch(ctx context.Context, _ *store.Match) error {
	<-ctx.Done()
	return ctx.Err()
}

// logRecords 收集日誌，讓測試檢查關機時記了什麼。
type logRecords struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (l *logRecords) Enabled(context.Context, slog.Level) bool { return true }
func (l *logRecords) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs = append(l.recs, r.Clone())
	return nil
}
func (l *logRecords) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logRecords) WithGroup(string) slog.Handler      { return l }

// attr 找第一則訊息為 msg 的日誌裡的欄位 key。
func (l *logRecords) attr(msg, key string) (slog.Value, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.recs {
		if r.Message != msg {
			continue
		}
		var v slog.Value
		found := false
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == key {
				v, found = a.Value, true
				return false
			}
			return true
		})
		return v, found
	}
	return slog.Value{}, false
}

func newHangHarness(t *testing.T, timeout time.Duration) (*harness, *logRecords) {
	t.Helper()
	cfg := testConfig()
	cfg.ShutdownTimeout = timeout
	logs := &logRecords{}
	a, err := New(t.Context(), cfg, slog.New(logs), clockReal(), "l3", WithStore(hangStore{store.NewMemory()}))
	if err != nil {
		t.Fatal(err)
	}
	h := startHarness(t, a)
	h.shutdownErrOK = true
	// 關機逾時回傳後，落庫器還在對卡住的資料庫重試；bubble 結束前要等它放棄（真實進程會直接結束）。
	t.Cleanup(func() { <-a.writerDone })
	return h, logs
}

// 關機的每一步共用 MR_SHUTDOWN_TIMEOUT 這一個總期限（backend.md §8 第 5 步）：
// 房間打得久、資料庫又卡住時，各步驟不能各自再等滿自己的上限。
// 2026-12-05 審查：等房間用掉整個期限後，排空落庫又另給 10 秒。
func TestShutdownStaysWithinTotalDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const total = 30 * time.Second
		h, _ := newHangHarness(t, total)
		s := h.solo("late-round")
		var (
			st     *botclient.Stats
			playEr error
			wg     sync.WaitGroup
		)
		wg.Go(func() {
			st, playEr = h.cli.Play(t.Context(), s.join, botclient.Options{Bot: botai.Default, Seed: 3})
		})
		// 這一局還剩約 25 秒：比總期限短，但加上排空落庫的 10 秒就超過。
		time.Sleep(72 * time.Second) //nolint:forbidigo // synctest 假時鐘
		start := time.Now()          //nolint:forbidigo // synctest 假時鐘
		err := h.app.Shutdown(context.Background())
		elapsed := time.Since(start) //nolint:forbidigo // synctest 假時鐘
		wg.Wait()
		t.Logf("關機耗時 %v；err=%v；這一局 result=%v playErr=%v", elapsed, err, st != nil && st.Result != nil, playEr)
		if elapsed > total {
			t.Errorf("關機耗時 %v，超過總期限 %v", elapsed, total)
		}
		if err == nil {
			t.Error("期限內沒做完應回錯誤")
		}
		if playEr == nil || (st != nil && st.Result != nil) {
			t.Error("打不完的局應被強制關閉（SHUTTING_DOWN、1001），不應拿到結算")
		}
	})
}

// 落庫佇列在期限內排不空時，要記下還有幾局沒寫進去（backend.md §8 第 5 步）。
func TestShutdownLogsUnpersistedMatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, logs := newHangHarness(t, 120*time.Second)
		h.playAll(h.joinAll("a1", "a2", "a3", "a4"), botai.Default)
		synctest.Wait()
		if err := h.app.Shutdown(context.Background()); err == nil {
			t.Fatal("資料庫卡住時排空應逾時並回錯誤")
		}
		v, ok := logs.attr("落庫佇列未在期限內排空", "unpersisted")
		if !ok || v.Int64() != 1 {
			t.Errorf("應記錄未落庫的局數 1，實際 %v（有欄位：%v）", v, ok)
		}
	})
}
