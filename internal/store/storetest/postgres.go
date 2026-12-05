package storetest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"memoryrush/internal/ids"
	"memoryrush/internal/store"
)

// OpenIsolated 在 MR_DATABASE_URL 指向的資料庫開一個新 schema，套用 db/migrations 的 Up 段，
// 測試結束後整個刪掉；可平行跑、不互相污染。沒設 MR_DATABASE_URL 時測試失敗（L3 一定要有資料庫）。
func OpenIsolated(t *testing.T) *store.Postgres {
	t.Helper()
	url := os.Getenv("MR_DATABASE_URL")
	if url == "" {
		t.Fatal("L3 需要 MR_DATABASE_URL（make verify-l3 會先 make db-up）")
	}
	ctx := t.Context()
	schema := "t_" + strings.ReplaceAll(ids.UUID(), "-", "")
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(context.WithoutCancel(ctx)) }()
	if _, cerr := admin.Exec(ctx, "CREATE SCHEMA "+schema); cerr != nil {
		t.Fatal(cerr)
	}
	t.Cleanup(func() {
		c, cerr := pgx.Connect(context.Background(), url)
		if cerr != nil {
			t.Error(cerr)
			return
		}
		defer func() { _ = c.Close(context.Background()) }()
		if _, derr := c.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); derr != nil {
			t.Error(derr)
		}
	})
	files, err := filepath.Glob(filepath.Join(repoRoot(t), "db", "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("找不到遷移檔：%v", err)
	}
	sort.Strings(files)
	for _, f := range files {
		b, rerr := os.ReadFile(filepath.Clean(f))
		if rerr != nil {
			t.Fatal(rerr)
		}
		up, _, _ := strings.Cut(string(b), "-- +goose Down")
		if _, xerr := admin.Exec(ctx, fmt.Sprintf("SET search_path TO %s; %s", schema, up)); xerr != nil {
			t.Fatalf("套用 %s：%v", f, xerr)
		}
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	p, err := store.OpenPostgres(ctx, url+sep+"search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// repoRoot 從目前目錄往上找 go.mod。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("找不到 go.mod")
		}
		dir = parent
	}
}
