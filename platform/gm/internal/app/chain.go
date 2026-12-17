package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// chainWatch 定期驗整條稽核鏈（P-23）。鏈尾有新紀錄就把序號與雜湊寫進日誌：日誌在容器外，GM 服務改不到，
// 當作外部錨點，事後拿日誌裡的錨點對照，截掉或重算過的鏈對不上。執行中也拿上一次的錨點比：
// 鏈被改、尾端被截掉、整條重算，下一次檢查就寫 Error（告警看這一行）。
type chainWatch struct {
	audit gm.Audit
	log   *slog.Logger // 帶著是哪一份（正式或示範）
	last  gm.Record    // 上一次寫進日誌的鏈尾；Seq 為 0 是還沒有
}

// stored 是存在別處（檔案）的稽核紀錄：平常只讀新增的部分，舊內容有沒有被改要從頭重讀。
type stored interface {
	Check(ctx context.Context) error
}

// check 驗一次。只有 run 的那一條 goroutine 呼叫，不用鎖。
func (w *chainWatch) check(ctx context.Context) error {
	if s, ok := w.audit.(stored); ok {
		if err := s.Check(ctx); err != nil {
			w.log.ErrorContext(ctx, "稽核鏈驗證失敗：儲存的內容不對", "err", err)
			return fmt.Errorf("重讀稽核紀錄：%w", err)
		}
	}
	rs, err := w.audit.List(ctx, gm.Filter{})
	if err != nil {
		w.log.ErrorContext(ctx, "稽核鏈：讀不到稽核紀錄", "err", err)
		return fmt.Errorf("讀稽核紀錄：%w", err)
	}
	if err := gm.VerifyChain(rs); err != nil {
		w.log.ErrorContext(ctx, "稽核鏈驗證失敗", "records", len(rs), "err", err)
		return fmt.Errorf("驗稽核鏈：%w", err)
	}
	if n := w.last.Seq; n > 0 && (uint64(len(rs)) < n || rs[n-1].Hash != w.last.Hash) {
		w.log.ErrorContext(ctx, "稽核鏈驗證失敗：上一次的錨點對不上", "records", len(rs), "anchor_seq", n, "anchor_hash", w.last.Hash)
		return fmt.Errorf("第 %d 筆的錨點對不上：%w", n, gm.ErrCorrupt)
	}
	if len(rs) == 0 || rs[len(rs)-1].Seq == w.last.Seq {
		return nil
	}
	w.last = rs[len(rs)-1]
	w.log.InfoContext(ctx, "稽核鏈尾端", "seq", w.last.Seq, "hash", w.last.Hash)
	return nil
}

// run 每 every 驗一次，直到 ctx 結束。失敗只寫日誌、不停服務：停了反而看不到之後的紀錄。
func (w *chainWatch) run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = w.check(ctx) // 結果已寫進日誌
		}
	}
}
