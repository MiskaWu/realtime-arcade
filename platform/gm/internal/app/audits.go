package app

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/filestore"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// auditFile 是正式帳號的稽核紀錄在 MR_STATE_DIR 裡的檔名。
const auditFile = "audit.jsonl"

// audits 是兩份稽核紀錄（ADR-0005 決策 9）：正式帳號的要留下來，示範身分的每次部署重置。
type audits struct {
	real gm.Audit
	demo gm.Audit
	file *filestore.Audit // real 存在檔案裡時才有
}

// openAudits 開兩份稽核紀錄。檔案寫不進去或驗不過就回錯：服務不啟動，換版時舊的那一份繼續服務。
func openAudits(ctx context.Context, dir string, log *slog.Logger) (audits, error) {
	if dir == "" {
		return audits{real: memstore.NewAudit(), demo: memstore.NewAudit()}, nil
	}
	f, err := filestore.Open(ctx, filepath.Join(dir, auditFile), log)
	if err != nil {
		return audits{}, fmt.Errorf("MR_STATE_DIR 的稽核紀錄：%w", err)
	}
	return audits{real: f, demo: memstore.NewAudit(), file: f}, nil
}

// watch 在背景定期驗兩份的稽核鏈，直到 ctx 結束。
func (a audits) watch(ctx context.Context, every time.Duration, log *slog.Logger) {
	go (&chainWatch{audit: a.real, log: log.With("audit", "real")}).run(ctx, every)
	go (&chainWatch{audit: a.demo, log: log.With("audit", "demo")}).run(ctx, every)
}

// Close 關掉檔案；記憶體的不用關。
func (a audits) Close() error {
	if a.file == nil {
		return nil
	}
	if err := a.file.Close(); err != nil {
		return fmt.Errorf("停止服務：%w", err)
	}
	return nil
}
