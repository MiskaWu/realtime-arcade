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

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// OpenIsolated 在 MR_DATABASE_URL 指向的資料庫開一個新 schema，套用 games/memory-rush/db/migrations 的 Up 段，
// 測試結束後整個刪掉；可平行跑、不互相污染。沒設 MR_DATABASE_URL 時測試失敗（L3 一定要有資料庫）。
func OpenIsolated(t *testing.T) *store.Postgres {
	t.Helper()
	p, _ := OpenIsolatedURL(t)
	return p
}

// OpenIsolatedURL 同 OpenIsolated，另外回傳指向這個 schema 的連線字串：給要繞過寫入路徑直接寫資料的測試用。
func OpenIsolatedURL(t *testing.T) (*store.Postgres, string) {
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
	dir := migrationsDir(t)
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%s 裡找不到遷移檔（錯誤：%v）", dir, err)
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
	scoped := url + sep + "search_path=" + schema
	p, err := store.OpenPostgres(ctx, scoped)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, scoped
}

// migrationsDir 從目前目錄往上找第一個含 db/migrations 的目錄（遊戲目錄，例如 games/memory-rush）。
// 不從 go.mod 所在的 repo 根往下拼：monorepo 裡每款遊戲有自己的遷移檔（ADR-0001）。
func migrationsDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		m := filepath.Join(dir, "db", "migrations")
		if st, err := os.Stat(m); err == nil && st.IsDir() {
			return m
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("從目前目錄往上都找不到 db/migrations")
		}
		dir = parent
	}
}
