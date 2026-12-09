//go:build integration

package store

import (
	"os"
	"strings"
	"testing"
)

// 真的 PostgreSQL（make db-up 與 CI 用的同一個映像）在只收 SCRAM 時照常連得上，而且這條連線確實是用 SCRAM 驗證的。
// 冒名的資料庫被擋下的情況由 postgres_auth_test.go 的假伺服器驗證。
func TestOpenPostgresUsesSCRAM(t *testing.T) {
	url := os.Getenv("MR_DATABASE_URL")
	if url == "" {
		t.Fatal("L3 需要 MR_DATABASE_URL（make verify-l3 會先 make db-up）")
	}
	p, err := OpenPostgres(t.Context(), url)
	if err != nil {
		t.Fatalf("真的 PostgreSQL 應該用 SCRAM 連得上：%v", err)
	}
	defer p.Close()
	// SYSTEM_USER（PostgreSQL 16 起）回「驗證方式:身分」；不經驗證放行時是 NULL。
	var who *string
	if err := p.pool.QueryRow(t.Context(), "SELECT system_user").Scan(&who); err != nil {
		t.Fatal(err)
	}
	if who == nil || !strings.HasPrefix(*who, requireAuth+":") {
		got := "NULL（沒有驗證）"
		if who != nil {
			got = *who
		}
		t.Fatalf("這條連線的驗證方式是 %s，應該是 %s", got, requireAuth)
	}
}
