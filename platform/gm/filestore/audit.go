// Package filestore 把稽核紀錄存成一個只能往後加的檔案（ADR-0005 決策 9；裁決 D-2026-12-18-G-01）：一行一筆 JSON，
// 每筆的雜湊接著上一筆（gm.Chain）。規矩與筆數上限在 internal/auditlog，和記憶體版同一份；兩種跑同一套契約測試（gmtest.RunAudit）。
//
// 檔案是唯一的真相：換版時新舊兩份服務同時開著同一個檔，所以每次讀寫都先拿檔案鎖、把對方剛寫的讀進來；
// 記憶體裡的是讀過的部分，拿來查。寫進磁碟（fsync 成功）才算數，失敗就退回原本的長度、那道指令不做。
package filestore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/auditlog"
)

// nearlyFull 是筆數用到上限的幾成時，開檔就寫警告：到滿之前要有人換新檔（README「稽核紀錄存在哪裡」）。
const nearlyFull = 0.8

// lockWait 是一次讀寫最多等多久（同一個程序裡排隊，加上等別份放開檔案鎖）。別份拿著鎖的時間平常是毫秒級，
// 最長的是換版時新的那份開檔、驗完全部紀錄：1 萬筆指令、10 MB 的檔開發機實測 0.06 秒，所以 5 秒是很寬的上限。
const lockWait = 5 * time.Second

// ErrBusy 是等了 lockWait 還拿不到檔案鎖：別份拿著太久（卡住、磁碟很慢）。這一次什麼都沒做，稍後用同一個編號重送。
var ErrBusy = errors.New("等不到稽核紀錄的檔案鎖")

// Audit 是檔案版的稽核紀錄。同一個檔可以開好幾次（兩份服務，或同一個程序裡）。
type Audit struct {
	turn chan struct{} // 同一次開檔一次只給一個呼叫者（容量 1）；用 channel 而不是 Mutex，排隊才看得到期限
	wait time.Duration // 等的上限，平常是 lockWait（測試改短）
	f    file
	log  *slog.Logger
	mem  auditlog.Log
	end  int64 // 讀進 mem 的長度：最後一筆完整紀錄的結尾
}

// file 是 Audit 用到的檔案動作；正式的是 *os.File，測試換成會壞的磁碟。
type file interface {
	io.ReaderAt
	io.WriterAt
	io.Closer
	Stat() (os.FileInfo, error)
	Truncate(size int64) error
	Sync() error
	Fd() uintptr
}

var _ gm.Audit = (*Audit)(nil)

// Open 開檔（沒有就建），從第一筆驗到最後一筆。中間有一筆對不上就回 gm.ErrCorrupt、檔案一個位元組都不動：服務不啟動，
// 換版時舊的那一份繼續服務。最後一行沒寫完的（當掉時還沒回覆成功的那一筆）丟掉並記日誌。資料夾要已經在（部署掛的卷）。
// 已經在的檔權限比 0600 寬（例如從備份抄回來）就收緊並記 Warn；收不緊（擁有者不是執行的帳號）就不啟動。
func Open(ctx context.Context, path string, log *slog.Logger) (*Audit, error) {
	path = filepath.Clean(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("開稽核紀錄：%w", err)
	}
	if err = private(ctx, f, log); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	if err = syncDir(filepath.Dir(path)); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	a, err := open(ctx, f, log)
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return a, nil
}

// private 讓檔案只有擁有者讀寫得到：O_CREATE 的 0600 只管新建的檔。
func private(ctx context.Context, f *os.File, log *slog.Logger) error {
	st, err := f.Stat()
	if err != nil {
		return fmt.Errorf("看稽核紀錄的權限：%w", err)
	}
	if was := st.Mode().Perm(); was&^0o600 != 0 {
		if err = f.Chmod(0o600); err != nil {
			return fmt.Errorf("稽核紀錄的權限是 %o，收不緊成 600：%w", was, err)
		}
		log.WarnContext(ctx, "稽核紀錄的權限比 600 寬，收緊了", "was", fmt.Sprintf("%o", was))
	}
	return nil
}

func open(ctx context.Context, f file, log *slog.Logger) (*Audit, error) {
	a := &Audit{turn: make(chan struct{}, 1), wait: lockWait, f: f, log: log}
	if err := a.locked(ctx, syscall.LOCK_EX, func() error { return a.dropHalfLine(ctx) }); err != nil {
		return nil, err
	}
	if u := a.mem.Usage(); u >= nearlyFull {
		log.WarnContext(ctx, "稽核紀錄快到筆數上限，要換新檔", "used", u)
	}
	return a, nil
}

// syncDir 把資料夾也落盤：新建的檔名寫進磁碟，主機斷電之後檔案才找得到。
func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // 路徑來自部署的設定（MR_STATE_DIR）
	if err != nil {
		return fmt.Errorf("開稽核紀錄的資料夾：%w", err)
	}
	if err := errors.Join(d.Sync(), d.Close()); err != nil {
		return fmt.Errorf("稽核紀錄的資料夾落盤：%w", err)
	}
	return nil
}

// Close 關檔；等手上的讀寫做完。
func (a *Audit) Close() error {
	a.turn <- struct{}{}
	defer func() { <-a.turn }()
	if err := a.f.Close(); err != nil {
		return fmt.Errorf("關稽核紀錄：%w", err)
	}
	return nil
}

// Append 見 gm.Audit：拿檔案鎖、讀進別份剛寫的、接在後面，落盤之後才回成功。
func (a *Audit) Append(ctx context.Context, r gm.Record) (gm.Record, error) {
	var next gm.Record
	err := a.locked(ctx, syscall.LOCK_EX, func() error {
		err := a.dropHalfLine(ctx)
		if err != nil {
			return err
		}
		if next, err = a.mem.Next(r); err != nil {
			return err //nolint:wrapcheck // 規矩的錯誤已經帶說明，兩種儲存回同一句
		}
		return a.write(ctx, next)
	})
	if err != nil {
		return gm.Record{}, err
	}
	return next, nil
}

// List 見 gm.Audit。
func (a *Audit) List(ctx context.Context, f gm.Filter) ([]gm.Record, error) {
	var out []gm.Record
	err := a.locked(ctx, syscall.LOCK_SH, func() error {
		if _, err := a.catchUp(); err != nil {
			return err
		}
		var err error
		out, err = a.mem.List(f)
		return err //nolint:wrapcheck // 同 Append
	})
	return out, err
}

// Check 從頭重讀檔案，每一筆都要和記憶體裡的同一筆相同：有人在服務執行中改了檔案的舊內容或截短它，這裡會報 gm.ErrCorrupt。
// 平常的讀寫只讀新增的部分，看不到舊內容被改。
func (a *Audit) Check(ctx context.Context) error {
	return a.locked(ctx, syscall.LOCK_SH, func() error {
		if _, err := a.catchUp(); err != nil {
			return err
		}
		n := uint64(0)
		read, err := a.scan(0, a.end, func(r gm.Record) error {
			n++
			if want, ok := a.mem.At(n); !ok || r.Seq != n || r.Hash != want.Hash || gm.Chain(want.Prev, r).Hash != want.Hash {
				return fmt.Errorf("檔案裡的第 %d 筆和寫下時不一樣：%w", n, gm.ErrCorrupt)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if last := a.mem.Last().Seq; read != a.end || n != last {
			return fmt.Errorf("檔案只讀得到 %d 筆，應該有 %d 筆：%w", n, last, gm.ErrCorrupt)
		}
		return nil
	})
}

// locked 輪到這個呼叫者、拿到檔案鎖之後做 fn。鎖跟著這次開檔走，同一個檔開兩次就是兩個人；程序死掉時系統會放開。
// 排隊與等鎖合計最多等到 ctx 的期限或 a.wait（先到的那個）：等不到回錯，什麼都沒做，不讓整個服務卡在別份手上。
func (a *Audit) locked(ctx context.Context, how int, fn func() error) (err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, a.wait, ErrBusy)
	defer cancel()
	select {
	case a.turn <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("排隊讀寫稽核紀錄：%w", context.Cause(ctx))
	}
	defer func() { <-a.turn }()
	if err = flock(ctx, a.f, how); err != nil {
		return fmt.Errorf("稽核紀錄的檔案鎖：%w", err)
	}
	defer func() {
		if uerr := unlock(a.f); uerr != nil {
			err = errors.Join(err, fmt.Errorf("放開稽核紀錄的檔案鎖：%w", uerr))
		}
	}()
	return fn()
}

// flock 不擋著等：拿不到就隔一下再試（最多隔 20 毫秒），直到 ctx 結束。只有換版時兩份會搶，平常一次就拿到。
func flock(ctx context.Context, f file, how int) error {
	for gap := time.Millisecond; ; gap = min(2*gap, 20*time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err //nolint:wrapcheck // locked 包說明
		}
		wait := time.NewTimer(gap)
		select {
		case <-ctx.Done():
			wait.Stop()
			return context.Cause(ctx) //nolint:wrapcheck // locked 包說明；呼叫端用 errors.Is 認 ErrBusy 或 ctx 的錯
		case <-wait.C:
		}
	}
}

func unlock(f file) error {
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); !errors.Is(err, syscall.EINTR) {
			return err //nolint:wrapcheck // locked 包說明
		}
	}
}

// catchUp 把上次讀完之後新增的紀錄讀進記憶體；回傳最後面還沒寫完的長度（別份寫到一半當掉留下的，下一次寫入時丟掉）。
func (a *Audit) catchUp() (half int64, err error) {
	st, err := a.f.Stat()
	if err != nil {
		return 0, fmt.Errorf("看稽核紀錄的長度：%w", err)
	}
	size := st.Size()
	if size < a.end {
		return 0, fmt.Errorf("檔案從 %d 變短成 %d 位元組：%w", a.end, size, gm.ErrCorrupt)
	}
	if size == a.end {
		return 0, nil
	}
	if a.end, err = a.scan(a.end, size, a.mem.Add); err != nil {
		return 0, err
	}
	return size - a.end, nil
}

// scan 逐行讀 [from, to)，每一行交給 each；回傳讀完的位置，停在最後一個換行後面。
func (a *Audit) scan(from, to int64, each func(gm.Record) error) (int64, error) {
	rd := bufio.NewReaderSize(io.NewSectionReader(a.f, from, to-from), 64<<10)
	for {
		line, err := rd.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return from, nil // line 是沒有換行的半行
		}
		if err != nil {
			return from, fmt.Errorf("讀稽核紀錄：%w", err)
		}
		r, err := decode(line)
		if err != nil {
			return from, fmt.Errorf("第 %d 個位元組起的那一行：%w", from, err)
		}
		if err := each(r); err != nil {
			return from, err
		}
		from += int64(len(line))
	}
}

// decode 讀一行；不認得的欄位也算壞了：照舊程式讀會漏掉它，雜湊一定對不上。
func decode(line []byte) (gm.Record, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var r gm.Record
	if err := dec.Decode(&r); err != nil {
		return gm.Record{}, fmt.Errorf("不是一筆稽核紀錄：%w：%w", gm.ErrCorrupt, err)
	}
	if rest := bytes.TrimSpace(line[dec.InputOffset():]); len(rest) > 0 {
		return gm.Record{}, fmt.Errorf("一筆稽核紀錄後面還有 %d 個位元組：%w", len(rest), gm.ErrCorrupt)
	}
	return r, nil
}

// dropHalfLine 先讀進新增的，再丟掉最後面沒寫完的半行。要拿著獨占的鎖：沒有別人正在寫，留著的半行一定是殘留。
func (a *Audit) dropHalfLine(ctx context.Context) error {
	half, err := a.catchUp()
	if err != nil || half == 0 {
		return err
	}
	if err := a.f.Truncate(a.end); err != nil {
		return fmt.Errorf("丟掉沒寫完的最後一行：%w", err)
	}
	a.log.WarnContext(ctx, "稽核紀錄的最後一行沒寫完，丟掉了", "after_seq", a.mem.Last().Seq, "bytes", half)
	return nil
}

// write 把接好的一筆寫在最後面並落盤，成功才收進記憶體。失敗就退回原本的長度；退不回去時，留下的半行由下一次寫入丟掉，
// 留下完整的一行則算數（檔案是真相）：呼叫端用同一個編號重送，會接著那一筆完成。
func (a *Audit) write(ctx context.Context, r gm.Record) error {
	line, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("第 %d 筆寫不成 JSON：%w：%w", r.Seq, gm.ErrInvalid, err)
	}
	// 寫得進、讀不回來的內容（例如不是 UTF-8 的字串，JSON 會換掉它）會讓下一次開檔說檔案壞了，所以先讀一次再寫。
	if back, derr := decode(line); derr != nil || gm.Chain(r.Prev, back).Hash != r.Hash {
		return fmt.Errorf("第 %d 筆寫成 JSON 再讀回來不一樣：%w", r.Seq, gm.ErrInvalid)
	}
	line = append(line, '\n')
	_, err = a.f.WriteAt(line, a.end)
	if err == nil {
		err = a.f.Sync()
	}
	if err != nil {
		err = errors.Join(err, a.f.Truncate(a.end))
		a.log.ErrorContext(ctx, "稽核紀錄寫不進磁碟，這一筆不算數", "seq", r.Seq, "err", err)
		return fmt.Errorf("寫稽核紀錄：%w", err)
	}
	if err = a.mem.Add(r); err != nil {
		return err //nolint:wrapcheck // 同 Append
	}
	a.end += int64(len(line))
	return nil
}
