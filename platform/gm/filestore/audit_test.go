package filestore_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/filestore"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gmtest"
)

func TestMain(m *testing.M) {
	if path := os.Getenv("GM_AUDIT_CHILD"); path != "" {
		childWriter(path)
		return
	}
	os.Exit(m.Run())
}

// open 開檔，測試結束時關掉。
func open(t *testing.T, path string) *filestore.Audit {
	t.Helper()
	a, err := filestore.Open(t.Context(), path, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("開檔：%v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func newPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "audit.jsonl")
}

func record(cmd string) gm.Record {
	return gm.Record{
		At: time.Unix(1_700_000_000, 0).UTC(), Actor: "op-1", Roles: []gm.Role{gm.RoleSupport}, Command: gm.CommandID(cmd),
		Action: gm.ActionAdjust, Input: gm.Input{Game: "baccarat", Player: "p", Amount: 5, Reason: "補償"}, Outcome: gm.OutcomeDone,
	}
}

func appendN(t *testing.T, a gm.Audit, from, n int) {
	t.Helper()
	for i := range n {
		if _, err := a.Append(t.Context(), record(fmt.Sprintf("c%d", from+i))); err != nil {
			t.Fatalf("附加 c%d：%v", from+i, err)
		}
	}
}

func list(t *testing.T, a gm.Audit) []gm.Record {
	t.Helper()
	rs, err := a.List(t.Context(), gm.Filter{})
	if err != nil {
		t.Fatalf("列出：%v", err)
	}
	return rs
}

// lines 是檔案的每一行（含換行）。
func lines(t *testing.T, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // 測試自己的暫存檔
	if err != nil {
		t.Fatal(err)
	}
	return bytes.SplitAfter(b, []byte("\n"))
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// 和記憶體版同一套契約。種子直接寫成檔案再打開：順便驗這裡寫的格式就是讀得進來的格式。
func TestAuditContract(t *testing.T) {
	gmtest.RunAudit(t, func(t *testing.T, seed ...gm.Record) gm.Audit {
		t.Helper()
		path := newPath(t)
		var b bytes.Buffer
		prev := ""
		for i, r := range seed {
			r.Seq = uint64(i) + 1
			r = gm.Chain(prev, r)
			prev = r.Hash
			if err := json.NewEncoder(&b).Encode(r); err != nil {
				t.Fatal(err)
			}
		}
		write(t, path, b.Bytes())
		return open(t, path)
	})
}

// 重新部署之後紀錄都在，編號用過的照舊不能再用，新的接在後面。
func TestReopenKeepsEverything(t *testing.T) {
	path := newPath(t)
	a := open(t, path)
	appendN(t, a, 0, 5)
	before := list(t, a)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	b := open(t, path)
	if after := list(t, b); !reflect.DeepEqual(after, before) {
		t.Fatalf("重開之後 %+v\n要 %+v", after, before)
	}
	if _, err := b.Append(t.Context(), record("c3")); !errors.Is(err, gm.ErrDuplicateCommand) {
		t.Errorf("重開之後再用 c3：%v，要 ErrDuplicateCommand", err)
	}
	appendN(t, b, 5, 1)
	if all := list(t, b); len(all) != 6 || gm.VerifyChain(all) != nil {
		t.Errorf("重開之後接著寫：%d 筆、%v", len(all), gm.VerifyChain(all))
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("檔案權限 %v、%v，要只有自己讀得到", st.Mode(), err)
	}
}

// 兩份同時在跑（換版時新舊兩份開著同一個檔）：一份寫的另一份馬上看得到、接在它後面，一筆不掉、一條鏈。
func TestTwoServicesShareTheFile(t *testing.T) {
	path := newPath(t)
	a, b := open(t, path), open(t, path)
	for i := range 4 { // 輪流寫
		appendN(t, []gm.Audit{a, b}[i%2], i, 1)
	}
	if x, y := list(t, a), list(t, b); len(x) != 4 || !reflect.DeepEqual(x, y) {
		t.Fatalf("兩份看到的不一樣：\n%+v\n%+v", x, y)
	}
	if _, err := b.Append(t.Context(), record("c0")); !errors.Is(err, gm.ErrDuplicateCommand) {
		t.Errorf("另一份用過的編號再用：%v，要 ErrDuplicateCommand", err)
	}
	stale := record("late")
	stale.Seq = 4
	if _, err := a.Append(t.Context(), stale); !errors.Is(err, gm.ErrStale) {
		t.Errorf("照第 3 筆判斷的，另一份已經寫了第 4 筆：%v，要 ErrStale", err)
	}

	const each = 50
	var wg sync.WaitGroup
	for i, s := range []gm.Audit{a, b, a, b} { // 每一份同時有兩條請求
		wg.Go(func() {
			for j := range each {
				if _, err := s.Append(t.Context(), record(fmt.Sprintf("w%d-%d", i, j))); err != nil {
					t.Error(err)
				}
				if _, err := s.List(t.Context(), gm.Filter{Last: 1}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	want := 4 + 4*each
	for name, s := range map[string]*filestore.Audit{"甲": a, "乙": b, "之後重開的": open(t, path)} {
		rs := list(t, s)
		if err := gm.VerifyChain(rs); err != nil || len(rs) != want {
			t.Errorf("%s看到 %d 筆、%v，要 %d 筆、串得起來", name, len(rs), err, want)
		}
		if err := s.Check(t.Context()); err != nil {
			t.Errorf("%s重讀檔案：%v", name, err)
		}
	}
}

// 寫到一半當掉：最後一行停在任何一個位元組，重開都只少那一筆（它還沒回覆成功），前面的都在，之後接得上；寫得出警告。
func TestHalfWrittenLastLine(t *testing.T) {
	src := newPath(t)
	appendN(t, open(t, src), 0, 3)
	ls := lines(t, src)
	keep := bytes.Join(ls[:2], nil)
	last := ls[2]
	for cut := 1; cut < len(last); cut++ {
		path := newPath(t)
		write(t, path, slices.Concat(keep, last[:cut]))
		var log bytes.Buffer
		a, err := filestore.Open(t.Context(), path, slog.New(slog.NewTextHandler(&log, nil)))
		if err != nil {
			t.Fatalf("停在第 %d 個位元組：%v", cut, err)
		}
		if n := len(list(t, a)); n != 2 || !strings.Contains(log.String(), "level=WARN") {
			t.Fatalf("停在第 %d 個位元組：%d 筆、日誌 %q，要 2 筆、一行警告", cut, n, log.String())
		}
		if cut%50 == 1 { // 落盤慢，抽幾個位置驗接得上
			appendN(t, a, 2, 1)
			if err := gm.VerifyChain(list(t, open(t, path))); err != nil {
				t.Fatalf("停在第 %d 個位元組，接著寫之後：%v", cut, err)
			}
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// 另一份寫到一半當掉，這一份還在服務：讀的時候略過那半行，下一次寫的時候丟掉它、接在最後一筆完整的後面。
func TestOtherServiceDiesMidWrite(t *testing.T) {
	path := newPath(t)
	a := open(t, path)
	appendN(t, a, 0, 2)
	half := lines(t, path)[1][:40]
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // 測試自己的暫存檔
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(half); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if n := len(list(t, a)); n != 2 {
		t.Fatalf("有半行時讀到 %d 筆，要 2 筆", n)
	}
	appendN(t, a, 2, 1)
	if rs := list(t, open(t, path)); len(rs) != 3 || gm.VerifyChain(rs) != nil {
		t.Fatalf("重開之後 %d 筆、%v", len(rs), gm.VerifyChain(rs))
	}
}

// childWriter 是被殺掉的那一份：一直附加，每一筆回覆成功之後才印出它的序號。
func childWriter(path string) {
	ctx := context.Background()
	a, err := filestore.Open(ctx, path, slog.New(slog.DiscardHandler))
	if err != nil {
		fmt.Println("open:", err)
		return
	}
	for i := 0; ; i++ {
		r, err := a.Append(ctx, record(fmt.Sprintf("%d-%d", os.Getpid(), i)))
		if err != nil {
			fmt.Println("append:", err)
			return
		}
		fmt.Println(r.Seq)
	}
}

// 真的把程序殺掉（不給它收尾的機會），連殺幾次：回覆成功過的每一筆都還在，檔案打得開、接得上。
func TestKilledProcessLosesNothingAcknowledged(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := newPath(t)
	acked := uint64(0)
	for round := range 5 {
		cmd := exec.CommandContext(t.Context(), exe) //nolint:gosec // 測試自己的執行檔
		cmd.Env = append(os.Environ(), "GM_AUDIT_CHILD="+path)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(out)
		for i := 0; i < 5+3*round && sc.Scan(); i++ {
			seq, err := strconv.ParseUint(sc.Text(), 10, 64)
			if err != nil {
				t.Fatalf("子程序說 %q", sc.Text())
			}
			acked = seq
		}
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		for sc.Scan() { // 殺掉之前已經印出來的也算回覆過
			if seq, err := strconv.ParseUint(sc.Text(), 10, 64); err == nil {
				acked = seq
			}
		}
		_ = cmd.Wait() // 被殺掉的，結束碼一定不是 0
		a := open(t, path)
		if rs := list(t, a); uint64(len(rs)) < acked || gm.VerifyChain(rs) != nil {
			t.Fatalf("第 %d 次殺掉之後有 %d 筆、%v；回覆過的最後一筆是第 %d 筆", round+1, len(rs), gm.VerifyChain(rs), acked)
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// 檔案壞掉：中間的內容被改、少一行、多一行、換了順序、整行不是 JSON、多出不認得的欄位、最後一行有換行但內容不對，
// 都不啟動（ErrCorrupt），而且檔案一個位元組都不動：留給人看。
func TestCorruptFileIsRefusedUntouched(t *testing.T) {
	src := newPath(t)
	appendN(t, open(t, src), 0, 4)
	ls := lines(t, src)[:4]
	swap := func(i int, l []byte) [][]byte { out := slices.Clone(ls); out[i] = l; return out }
	cases := map[string][][]byte{
		"改了金額":        swap(1, bytes.Replace(ls[1], []byte(`"amount":5`), []byte(`"amount":6`), 1)),
		"改了最後一筆":      swap(3, bytes.Replace(ls[3], []byte(`"amount":5`), []byte(`"amount":6`), 1)),
		"少了中間一行":      {ls[0], ls[2], ls[3]},
		"少了第一行":       {ls[1], ls[2], ls[3]},
		"同一行出現兩次":     {ls[0], ls[1], ls[1], ls[2], ls[3]},
		"換了順序":        {ls[0], ls[2], ls[1], ls[3]},
		"中間一行不是 JSON": swap(2, []byte("壞掉\n")),
		"中間有空行":       {ls[0], []byte("\n"), ls[1], ls[2], ls[3]},
		"最後一行是亂碼":     append(slices.Clone(ls), []byte("\x00\x00\n")),
		"一行後面多了字":     swap(1, append(bytes.TrimSuffix(bytes.Clone(ls[1]), []byte("\n")), []byte(" {}\n")...)),
		"多了不認得的欄位":    swap(1, bytes.Replace(ls[1], []byte(`{"seq"`), []byte(`{"x":1,"seq"`), 1)),
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := newPath(t)
			bad := bytes.Join(c, nil)
			if bytes.Equal(bad, bytes.Join(ls, nil)) {
				t.Fatal("這個案例沒有改到檔案")
			}
			write(t, path, bad)
			if _, err := filestore.Open(t.Context(), path, slog.New(slog.DiscardHandler)); !errors.Is(err, gm.ErrCorrupt) {
				t.Errorf("開檔：%v，要 ErrCorrupt", err)
			}
			if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, bad) { //nolint:gosec // 測試自己的暫存檔
				t.Errorf("開檔失敗卻動了檔案（%d → %d 位元組、%v）", len(bad), len(now), err)
			}
		})
	}
}

// 服務執行中檔案被改：截短了，讀寫都拒絕；改了舊的內容，定期重讀（Check）抓得到。
func TestFileChangedWhileRunning(t *testing.T) {
	path := newPath(t)
	a := open(t, path)
	appendN(t, a, 0, 3)
	good := bytes.Join(lines(t, path), nil)
	if err := a.Check(t.Context()); err != nil {
		t.Fatalf("沒有人動過：%v", err)
	}
	write(t, path, bytes.Replace(good, []byte(`"amount":5`), []byte(`"amount":6`), 1))
	if err := a.Check(t.Context()); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("舊的內容被改：%v，要 ErrCorrupt", err)
	}
	write(t, path, good[:len(good)-10])
	if _, err := a.List(t.Context(), gm.Filter{}); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("檔案變短之後讀：%v，要 ErrCorrupt", err)
	}
	if _, err := a.Append(t.Context(), record("after")); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("檔案變短之後寫：%v，要 ErrCorrupt", err)
	}
	write(t, path, good)
	if err := a.Check(t.Context()); err != nil {
		t.Errorf("還原之後：%v", err)
	}
}

// 寫得進、讀不回來的內容不寫：寫了下一次就開不了檔。
func TestRefusesWhatItCannotReadBack(t *testing.T) {
	path := newPath(t)
	a := open(t, path)
	bad := record("c0")
	bad.Input.Reason = "\xff"
	if _, err := a.Append(t.Context(), bad); !errors.Is(err, gm.ErrInvalid) {
		t.Errorf("不是 UTF-8 的原因：%v，要 ErrInvalid", err)
	}
	if n := len(list(t, open(t, path))); n != 0 {
		t.Errorf("檔案裡有 %d 筆，要 0", n)
	}
}

// 資料夾寫不進去（卷的擁有者不對、沒掛上）：開檔就失敗，服務不啟動，部署後的就緒檢查看得到。
func TestOpenNeedsAWritableDirectory(t *testing.T) {
	if _, err := filestore.Open(t.Context(), filepath.Join(t.TempDir(), "沒有這個資料夾", "audit.jsonl"), slog.New(slog.DiscardHandler)); err == nil {
		t.Error("資料夾不存在卻開得起來")
	}
	if os.Geteuid() == 0 {
		t.Skip("root 不受資料夾權限限制")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // 測試要的就是可進入、不可寫的資料夾
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // 還原成 TempDir 原本的權限，好讓它刪得掉
	if _, err := filestore.Open(t.Context(), filepath.Join(dir, "audit.jsonl"), slog.New(slog.DiscardHandler)); err == nil {
		t.Error("資料夾寫不進去卻開得起來")
	}
}

// 已經在的檔權限比 0600 寬（例如從備份抄回來）：開檔時收緊成 0600，記一行 Warn，紀錄照讀。
func TestOpenTightensPermissions(t *testing.T) {
	t.Parallel()
	path := newPath(t)
	appendN(t, open(t, path), 0, 3)
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // 測試要的就是權限太寬的檔
		t.Fatal(err)
	}
	var out bytes.Buffer
	a, err := filestore.Open(t.Context(), path, slog.New(slog.NewTextHandler(&out, nil)))
	if err != nil {
		t.Fatalf("開檔：%v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o600 {
		t.Errorf("開檔之後的權限 %o，要 600", got)
	}
	if !strings.Contains(out.String(), "level=WARN") || !strings.Contains(out.String(), "權限") {
		t.Errorf("沒有記下收緊權限：%s", out.String())
	}
	if n := len(list(t, a)); n != 3 {
		t.Errorf("讀到 %d 筆，要 3", n)
	}
}
