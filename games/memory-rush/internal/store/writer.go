package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
)

// AttemptTimeout 是每次寫入嘗試的等待上限：資料庫卡住時放棄這次、照退避重試，不讓落庫器永遠卡在同一局。
const AttemptTimeout = 5 * time.Second

// WriterQueueCap 是落庫佇列容量（backend.md §4.1）。
const WriterQueueCap = 1024

// Saver 是落庫的目的地（Memory 或 Postgres）。
type Saver interface {
	SaveMatch(ctx context.Context, rec *Match) error
}

// Writer 是單一 goroutine 的非同步落庫器：房間只 Enqueue，不等 DB（backend.md §4）。
type Writer struct {
	saver    Saver
	clock    clock.Clock
	logger   *slog.Logger
	queue    chan *Match
	done     chan struct{}
	duration prometheus.Histogram
	dropped  prometheus.Counter
	failed   prometheus.Counter
	backoff  []time.Duration

	mu      sync.RWMutex // 保護 closed 與關閉 queue
	closed  bool
	pending atomic.Int64 // 已排入、還沒寫完（成功或放棄）的局數

	fmu      sync.Mutex
	floors   map[*Match]int64 // 還沒寫完的場最早的歸屬時刻（水位停在它們之前，fence.go）
	released func(*Match)     // 測試用：下限放開之後呼叫（export_test.go）
}

// NewWriter 建立落庫器；reg 為 nil 時不註冊指標。
func NewWriter(saver Saver, clk clock.Clock, logger *slog.Logger, reg prometheus.Registerer) *Writer {
	w := &Writer{
		saver: saver, clock: clk, logger: logger,
		queue:    make(chan *Match, WriterQueueCap),
		floors:   make(map[*Match]int64),
		done:     make(chan struct{}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "mr_persist_duration_seconds", Help: "一局落庫的耗時", Buckets: prometheus.ExponentialBuckets(0.001, 2, 14)}),
		dropped:  prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_persist_dropped_total", Help: "落庫佇列滿而丟棄重播的局數"}),
		failed:   prometheus.NewCounter(prometheus.CounterOpts{Name: "mr_persist_failed_total", Help: "重試後仍落庫失敗的局數"}),
		backoff:  []time.Duration{100 * time.Millisecond, 400 * time.Millisecond, 1600 * time.Millisecond},
	}
	if reg != nil {
		reg.MustRegister(w.duration, w.dropped, w.failed)
	}
	return w
}

// Enqueue 排入一局；佇列滿或已 Close 時回 false 並計數（呼叫端改走 SaveNow）。不阻塞。
func (w *Writer) Enqueue(rec *Match) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if !w.closed {
		w.pending.Add(1)
		w.hold(rec)
		select {
		case w.queue <- rec:
			return true
		default:
			w.release(rec)
			w.pending.Add(-1)
		}
	}
	w.dropped.Inc()
	return false
}

// Pending 是已排入、還沒寫完的局數（關機逾時時記錄未落庫的局數）。
func (w *Writer) Pending() int64 { return w.pending.Load() }

// SaveNow 同步寫入一局（佇列滿時的局終結果路徑），規則與非同步路徑相同（見 persist）。
// ctx 結束時不再重試；呼叫端要寫完才算數就傳 context.WithoutCancel。
func (w *Writer) SaveNow(ctx context.Context, rec *Match) error {
	w.hold(rec)
	defer w.release(rec)
	return w.persist(ctx, rec)
}

// Floor 是還沒寫完（排隊中或正在寫）的場最早的歸屬時刻；沒有就回 false。
// 房間在結束之前就把結果交進來（Enqueue 或 SaveNow），所以房間離開登錄表之前，它的結果已經算在這裡。
func (w *Writer) Floor() (int64, bool) {
	w.fmu.Lock()
	defer w.fmu.Unlock()
	f, ok := int64(0), false
	for _, v := range w.floors {
		if !ok || v < f {
			f, ok = v, true
		}
	}
	return f, ok
}

func (w *Writer) hold(rec *Match) {
	w.fmu.Lock()
	w.floors[rec] = rec.OpsFloorMS()
	w.fmu.Unlock()
}

// release 在這一場寫完（成功或放棄）之後才呼叫：水位只在資料提交之後越過它。
func (w *Writer) release(rec *Match) {
	w.fmu.Lock()
	delete(w.floors, rec)
	w.fmu.Unlock()
	if w.released != nil {
		w.released(rec)
	}
}

// Run 逐局寫入；Close 後排空佇列才回傳。關機不打斷正在寫的局（排空的期限由 Wait 決定）。
func (w *Writer) Run(ctx context.Context) {
	defer close(w.done)
	for rec := range w.queue {
		_ = w.persist(context.WithoutCancel(ctx), rec) // 失敗已在 persist 計數與記錄
		w.release(rec)
		w.pending.Add(-1)
	}
}

// persist 是唯一的落庫規則（backend.md §4），同步與非同步共用：
// 每次嘗試最多等 AttemptTimeout；主鍵衝突代表上一次其實已經寫入（例如提交成功但回應逾時），視為完成；
// 其他失敗照退避重試，全部失敗才計數並記錄。
func (w *Writer) persist(ctx context.Context, rec *Match) error {
	var err error
	for attempt := 0; ; attempt++ {
		if err = w.attempt(ctx, rec); err == nil || errors.Is(err, ErrDuplicate) {
			return nil
		}
		if attempt >= len(w.backoff) || !w.sleep(ctx, w.backoff[attempt]) {
			break
		}
	}
	w.failed.Inc()
	w.logger.ErrorContext(ctx, "落庫失敗，放棄這一局", "match_id", rec.ID, "err", err)
	return fmt.Errorf("save match %s: %w", rec.ID, err)
}

func (w *Writer) attempt(ctx context.Context, rec *Match) error {
	actx, cancel := context.WithTimeout(ctx, AttemptTimeout)
	defer cancel()
	start := w.clock.Now()
	err := w.saver.SaveMatch(actx, rec)
	w.duration.Observe(w.clock.Now().Sub(start).Seconds())
	if err != nil {
		return fmt.Errorf("寫入: %w", err)
	}
	return nil
}

// sleep 等 d；ctx 先結束就回 false。
func (w *Writer) sleep(ctx context.Context, d time.Duration) bool {
	t := w.clock.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Close 不再接受新的局，Run 排空佇列後結束。之後的 Enqueue 回 false（關機逾時時可能還有房間沒停）。可重複呼叫。
func (w *Writer) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.closed = true
		close(w.queue)
	}
}

// Wait 等佇列排空，或 ctx 到期（backend.md §8 第 3 步）。
func (w *Writer) Wait(ctx context.Context) error {
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("drain persist queue: %w", ctx.Err())
	}
}
