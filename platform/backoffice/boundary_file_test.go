package backoffice_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// BR12：狀態檔放在部署給的卷，兩個位子換版時同時開著同一個檔，人工清除指令也是另一個行程開同一個檔。
// 所以檔案是唯一的真相：每個 Tracker 都照檔案的現況判斷，一個寫進去的標記，另一個看得到、也不會被它蓋掉。
func TestTrackerSharesStateFile(t *testing.T) {
	const game = "baccarat"
	open := func(t *testing.T, path string) *backoffice.Tracker {
		t.Helper()
		tr, err := backoffice.OpenTracker(path)
		if err != nil {
			t.Fatalf("OpenTracker: %v", err)
		}
		return tr
	}
	regress := func(t *testing.T, tr *backoffice.Tracker) {
		t.Helper()
		if err := tr.Observe(game, 0, 2000); err != nil {
			t.Fatal(err)
		}
		snap := tr.Begin(game)
		if err := tr.Observe(game, snap, 1000); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("一個標記倒退，另一個看得到", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		a, b := open(t, path), open(t, path)
		regress(t, a)
		if !b.Regressed(game) {
			t.Fatal("另一個位子看不到倒退標記：它只看自己開檔時讀進來的狀態")
		}
	})

	t.Run("清除指令清掉，執行中的看得到", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		running := open(t, path)
		regress(t, running)
		if err := open(t, path).Clear(game); err != nil {
			t.Fatal(err)
		}
		if running.Regressed(game) {
			t.Fatal("清除指令清掉之後，執行中的後台仍標著倒退")
		}
		// 執行中的後台下一次寫檔，不能把清掉的標記寫回去
		if err := running.Observe(game, 0, 3000); err != nil {
			t.Fatal(err)
		}
		if open(t, path).Regressed(game) {
			t.Fatal("執行中的後台寫檔時把清掉的標記寫回去了")
		}
	})

	t.Run("另一個之後寫檔，不會蓋掉標記", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		a, b := open(t, path), open(t, path)
		regress(t, a)
		if err := b.Observe(game, 0, 5000); err != nil {
			t.Fatal(err)
		}
		if !open(t, path).Regressed(game) {
			t.Fatal("另一個位子寫檔時蓋掉了倒退標記")
		}
	})

	t.Run("M 取兩邊的最大值", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		a, b := open(t, path), open(t, path)
		if err := a.Observe(game, 0, 5000); err != nil {
			t.Fatal(err)
		}
		if got := b.Begin(game); got != 5000 {
			t.Fatalf("另一個位子送出時的 M = %d，要 5000", got)
		}
	})

	t.Run("同時寫不掉更新", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		const n = 8
		var wg sync.WaitGroup
		for i := range n {
			tr := open(t, path)
			wg.Go(func() {
				for j := range 20 {
					if err := tr.Observe(fmt.Sprintf("g%d", i), 0, int64(j+1)); err != nil {
						t.Error(err)
					}
				}
			})
		}
		wg.Wait()
		check := open(t, path)
		for i := range n {
			if got := check.Begin(fmt.Sprintf("g%d", i)); got != 20 {
				t.Errorf("g%d 的 M = %d，要 20：別的行程寫檔時蓋掉了它的更新", i, got)
			}
		}
	})
}

// #240 資安快審的建議二：寫到一半當掉留下的暫存檔（.state-*.json），下次開檔時在檔案鎖裡清掉；
// 鎖裡沒有別人在寫，所以留著的都是殘檔。狀態檔本身與別的檔不動。
func TestOpenTrackerRemovesStaleTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	a, err := backoffice.OpenTracker(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Observe("baccarat", 0, 100); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".state-123.json", ".state-abc.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := backoffice.OpenTracker(path); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{".state-123.json", ".state-abc.json"} {
		if _, err := os.Stat(filepath.Join(dir, n)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("殘留的暫存檔 %s 應該被清掉，得到 %v", n, err)
		}
	}
	for _, n := range []string{"notes.txt", "state.json"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s 不是殘檔，應該還在：%v", n, err)
		}
	}
}

// 卷寫不進去（擁有者不對、唯讀）時開檔就失敗、後台不啟動：預備站部署後檢查只看 /readyz，就是靠這一條
// 確認卷的擁有者對（image.yml deploy-next 的「營運後台經 edge 就緒」，#240 資安快審建議一）。
func TestOpenTrackerFailsOnReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受資料夾權限限制")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // 測試要的就是可進入、不可寫的資料夾
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // 還原成 TempDir 原本的權限，好讓它刪得掉
	if _, err := backoffice.OpenTracker(filepath.Join(dir, "state.json")); !errors.Is(err, backoffice.ErrStateFile) {
		t.Errorf("資料夾寫不進去時開檔要失敗（ErrStateFile），得到 %v", err)
	}
}
