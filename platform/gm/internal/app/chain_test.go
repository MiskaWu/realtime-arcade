package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// fixedAudit 回傳測試給的紀錄（模擬儲存被截掉、改寫）。
type fixedAudit struct {
	mu sync.Mutex
	rs []gm.Record
}

func (a *fixedAudit) set(rs []gm.Record) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rs = slices.Clone(rs)
}

func (a *fixedAudit) Append(context.Context, gm.Record) (gm.Record, error) {
	return gm.Record{}, errors.New("測試用的稽核紀錄不收新紀錄")
}

func (a *fixedAudit) List(context.Context, gm.Filter) ([]gm.Record, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.rs), nil
}

// chain 造 n 筆串好的紀錄；note 不同就是不同的內容。
func chain(n int, note string) []gm.Record {
	out := make([]gm.Record, 0, n)
	prev := ""
	for i := range n {
		r := gm.Chain(prev, gm.Record{Seq: uint64(i) + 1, Actor: "support-1", Command: gm.CommandID("c" + note), Action: gm.ActionAdjust, Outcome: gm.OutcomeDone})
		out = append(out, r)
		prev = r.Hash
	}
	return out
}

// logLines 把 JSON 日誌拆成一行一筆。
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(buf.String()) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("日誌不是 JSON：%q", line)
		}
		out = append(out, m)
	}
	buf.Reset()
	return out
}

// 定期驗稽核鏈（P-23）：鏈尾有新紀錄時把序號與雜湊寫進日誌（日誌在容器外，GM 改不到，當外部錨點）；
// 內容被改、尾端被截、整條重算，下一次檢查都寫 Error 並回 ErrCorrupt。
func TestChainWatch(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	audit := &fixedAudit{}
	w := &chainWatch{audit: audit, log: slog.New(slog.NewJSONHandler(&buf, nil))}

	if err := w.check(t.Context()); err != nil || len(logLines(t, &buf)) != 0 {
		t.Fatalf("空的稽核紀錄：%v", err)
	}
	rs := chain(3, "")
	audit.set(rs[:2])
	if err := w.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	lines := logLines(t, &buf)
	if len(lines) != 1 || lines[0]["level"] != "INFO" || lines[0]["seq"] != float64(2) || lines[0]["hash"] != rs[1].Hash {
		t.Fatalf("錨點日誌 %v，要第 2 筆的雜湊", lines)
	}
	if err := w.check(t.Context()); err != nil || len(logLines(t, &buf)) != 0 {
		t.Fatalf("沒有新紀錄時不重複寫錨點：%v", err)
	}
	audit.set(rs)
	if err := w.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lines := logLines(t, &buf); len(lines) != 1 || lines[0]["seq"] != float64(3) {
		t.Fatalf("新的鏈尾 %v", lines)
	}

	broken := slices.Clone(rs)
	broken[1].Input.Amount = 999
	for name, tampered := range map[string][]gm.Record{
		"內容被改":  broken,
		"尾端被截掉": rs[:2],
		"整條重算":  chain(3, "x"),
		"全部清空":  nil,
	} {
		audit.set(tampered)
		if err := w.check(t.Context()); !errors.Is(err, gm.ErrCorrupt) {
			t.Errorf("%s：%v，要 ErrCorrupt", name, err)
		}
		if lines := logLines(t, &buf); len(lines) != 1 || lines[0]["level"] != "ERROR" {
			t.Errorf("%s：日誌 %v，要一筆 Error", name, lines)
		}
	}
}

// rereadAudit 是存在別處的稽核紀錄：讀過的部分好好的，從頭重讀才看得到被改。
type rereadAudit struct {
	fixedAudit
	err error
}

func (a *rereadAudit) Check(context.Context) error { return a.err }

// 存在檔案裡的稽核紀錄，定期檢查要從頭重讀：List 只讀新增的部分，舊內容被改時它回的還是好的。
func TestChainWatchRereadsStoredAudit(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	audit := &rereadAudit{}
	audit.set(chain(2, ""))
	w := &chainWatch{audit: audit, log: slog.New(slog.NewJSONHandler(&buf, nil))}
	if err := w.check(t.Context()); err != nil {
		t.Fatal(err)
	}
	logLines(t, &buf)
	audit.err = gm.ErrCorrupt
	if err := w.check(t.Context()); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("重讀說壞了：%v，要 ErrCorrupt", err)
	}
	if lines := logLines(t, &buf); len(lines) != 1 || lines[0]["level"] != "ERROR" {
		t.Errorf("日誌 %v，要一筆 Error", lines)
	}
}
