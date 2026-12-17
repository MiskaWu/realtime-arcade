package filestore

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 檔案鎖被別人一直拿著（另一份卡住、磁碟很慢）：等到呼叫者的期限或等待上限就回錯，不會讓服務一直卡住；
// 排在後面的呼叫也看自己的期限，不跟著前面那一個一起等。
func TestLockWaitIsBounded(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	a, err := Open(t.Context(), path, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	holder, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // 測試自己建的暫存檔
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Flock(int(holder.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() }) // 關掉就放開鎖，卡住的呼叫才收得了尾
	within := func(name string, want error, fn func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- fn() }()
		select {
		case err := <-done:
			if !errors.Is(err, want) {
				t.Errorf("%s 回 %v，要 %v", name, err, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s 等了 3 秒還沒回", name)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	within("帶期限的讀", context.DeadlineExceeded, func() error { _, err := a.List(ctx, gm.Filter{}); return err })

	a.wait = 300 * time.Millisecond
	rec := gm.Record{
		At: time.Unix(1_700_000_000, 0).UTC(), Actor: "op-1", Roles: []gm.Role{gm.RoleSupport}, Command: "c",
		Action: gm.ActionAdjust, Input: gm.Input{Game: "baccarat", Player: "p", Amount: 5, Reason: "補償"}, Outcome: gm.OutcomeDone,
	}
	within("沒帶期限的寫", ErrBusy, func() error { _, err := a.Append(context.Background(), rec); return err })

	a.wait = 2 * time.Second
	first := make(chan error, 1)
	go func() { _, err := a.List(context.Background(), gm.Filter{}); first <- err }()
	time.Sleep(50 * time.Millisecond) // 讓第一個先排到、開始等鎖
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	start := time.Now()
	within("排在後面的讀", context.DeadlineExceeded, func() error { _, err := a.List(short, gm.Filter{}); return err })
	if d := time.Since(start); d > time.Second {
		t.Errorf("排在後面的讀等了 %v，要在自己的期限（0.1 秒）附近回", d)
	}
	if err := <-first; !errors.Is(err, ErrBusy) {
		t.Errorf("排在前面的讀回 %v，要 %v", err, ErrBusy)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Append(t.Context(), rec); err != nil {
		t.Errorf("別份放開之後寫不進去：%v", err)
	}
}
