//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 前端目錄以 os.Root 開（2026-12-05 審查：os.DirFS 會跟著符號連結走出 dist）。
// 開不了時啟動就失敗；原本要等到第一個請求才默默對每個頁面回 404。
func TestNewFailsWhenWebDirMissing(t *testing.T) {
	cfg := testConfig()
	cfg.WebDir = filepath.Join(t.TempDir(), "missing")
	if _, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3"); err == nil {
		t.Fatal("前端目錄不存在時 New 應回錯誤")
	}

	cfg.WebDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg.WebDir, "index.html"), []byte("INDEX"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
	if err != nil {
		t.Fatalf("前端目錄存在時應能啟動：%v", err)
	}
	a.Close()
}

// 經正式的組裝流程（New）送靜態檔時，dist 裡指向外部的符號連結一樣送不出去。
// 2026-12-05 第二輪審查：只有 api 套件的測試釘住這點，它自己開目錄；把 New 改回 os.DirFS，所有測試照過。
func TestServedWebDirBlocksSymlinkEscape(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	for _, err := range []error{
		os.WriteFile(filepath.Join(dir, "index.html"), []byte("INDEX"), 0o600),
		os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET"), 0o600),
		os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "leak.txt")),
		os.Symlink(outside, filepath.Join(dir, "linkdir")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg := testConfig()
	cfg.WebDir = dir
	a, err := New(t.Context(), cfg, discardLogger(), clockReal(), "l3")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, p := range []string{"/leak.txt", "/linkdir/secret.txt"} {
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("GET %s：%d %q，應為 404 且不含外部內容", p, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "INDEX" {
		t.Errorf("首頁應照常送出：%d %q", rec.Code, rec.Body.String())
	}
}
