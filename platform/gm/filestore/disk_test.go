package filestore

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

var errDisk = errors.New("磁碟滿了")

// badDisk 是會壞的磁碟：照設定讓寫入只寫一部分就失敗、落盤失敗、退回長度失敗。
type badDisk struct {
	*os.File
	partial    int // 寫到第幾個位元組失敗；負數是寫入不失敗
	noSync     bool
	noTruncate bool
}

func (d *badDisk) WriteAt(b []byte, off int64) (int, error) {
	if d.partial < 0 {
		return d.File.WriteAt(b, off)
	}
	n, err := d.File.WriteAt(b[:min(d.partial, len(b))], off)
	return n, errors.Join(errDisk, err)
}

func (d *badDisk) Sync() error {
	if d.noSync {
		return errDisk
	}
	return d.File.Sync()
}

func (d *badDisk) Truncate(n int64) error {
	if d.noTruncate {
		return errDisk
	}
	return d.File.Truncate(n)
}

// 磁碟寫不進去：那一筆回錯、不算數、記一行 Error，前面的都在；磁碟好了，用同一個編號再寫就成功。
// 退不回原本的長度時，留下的半行由下一次寫入丟掉；留下完整的一行就算數，同一個編號再寫會說已經有了。
func TestDiskWriteFailure(t *testing.T) {
	cases := map[string]struct {
		disk badDisk
		kept bool // 失敗的那一筆留在檔案裡、算數
	}{
		"一個位元組都寫不進去":     {disk: badDisk{partial: 0}},
		"寫了一部分就滿了":       {disk: badDisk{partial: 30}},
		"落盤失敗":           {disk: badDisk{partial: -1, noSync: true}},
		"寫了一部分、又退不回長度":   {disk: badDisk{partial: 30, noTruncate: true}},
		"落盤失敗、又退不回原本的長度": {disk: badDisk{partial: -1, noSync: true, noTruncate: true}, kept: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.jsonl")
			f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // 測試自己的暫存檔
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
			disk := &badDisk{File: f, partial: -1}
			var log bytes.Buffer
			a, err := open(t.Context(), disk, slog.New(slog.NewTextHandler(&log, nil)))
			if err != nil {
				t.Fatal(err)
			}
			rec := func(cmd gm.CommandID) gm.Record {
				return gm.Record{Actor: "op-1", Command: cmd, Action: gm.ActionAdjust, Outcome: gm.OutcomeApplying}
			}
			if _, err = a.Append(t.Context(), rec("ok")); err != nil {
				t.Fatal(err)
			}
			disk.partial, disk.noSync, disk.noTruncate = c.disk.partial, c.disk.noSync, c.disk.noTruncate
			if _, err = a.Append(t.Context(), rec("c")); !errors.Is(err, errDisk) {
				t.Fatalf("磁碟寫不進去時：%v，要把磁碟的錯回出來", err)
			}
			if !strings.Contains(log.String(), "level=ERROR") {
				t.Errorf("沒有記 Error：%q", log.String())
			}
			want := 1
			if c.kept {
				want = 2
			}
			if rs, lerr := a.List(t.Context(), gm.Filter{}); lerr != nil || len(rs) != want {
				t.Errorf("失敗之後讀到 %d 筆、%v，要 %d 筆", len(rs), lerr, want)
			}
			*disk = badDisk{File: f, partial: -1} // 磁碟好了
			_, err = a.Append(t.Context(), rec("c"))
			if c.kept != errors.Is(err, gm.ErrDuplicateCommand) || (!c.kept && err != nil) {
				t.Errorf("磁碟好了之後用同一個編號再寫：%v", err)
			}
			b, err := Open(t.Context(), path, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatalf("重開：%v", err)
			}
			defer func() { _ = b.Close() }()
			if rs, err := b.List(t.Context(), gm.Filter{}); err != nil || len(rs) != 2 || gm.VerifyChain(rs) != nil {
				t.Errorf("重開之後 %d 筆、%v、%v，要 2 筆、串得起來", len(rs), err, gm.VerifyChain(rs))
			}
		})
	}
}
