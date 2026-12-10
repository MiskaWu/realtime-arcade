package svclink

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// 驗收 SL13：Go 的載入程式收得下 scripts/svc-certs.sh 產出的每一份，產出的伺服器與用戶端實際握得了手；
// 別的身分、另一次產出（另一把 CA）的憑據連不上。要 bash 與 openssl（docs/references.md）；找不到就失敗，不跳過。
func TestLoadScriptBundles(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"bash", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("這個測試要用 %s：%v", tool, err)
		}
	}
	script, err := filepath.Abs("../../scripts/svc-certs.sh")
	if err != nil {
		t.Fatal(err)
	}
	gen := func(names ...string) string {
		dir := t.TempDir()
		args := append([]string{script, "--out", dir, "--with-internal", "arcade-next"}, names...)
		cmd := exec.CommandContext(t.Context(), "bash", args...) //nolint:gosec // 跑 repo 自己的腳本，參數是常數與測試的暫存目錄
		cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("產生腳本：%v\n%s", err, out)
		}
		return dir
	}
	set1, set2 := gen("baccarat", "backoffice", "gm"), gen("baccarat", "backoffice")
	// 腳本用真的時間簽（生效時刻是產生的那一秒），所以時鐘取在產完之後，否則剛產的憑證會被當成還沒生效。
	now := time.Now()
	clock := func() time.Time { return now }
	load := func(dir string, id Identity, role Role) *Bundle {
		pemBytes, err := os.ReadFile(filepath.Join(dir, "svc_"+string(id)[:len(id)-len(".arcade-next.internal")]+".pem")) //nolint:gosec // 讀測試暫存目錄裡腳本剛產的檔
		if err != nil {
			t.Fatal(err)
		}
		b, err := LoadBundle(pemBytes, id, role, now)
		if err != nil {
			t.Fatalf("載入 %s：%v", id, err)
		}
		return b
	}
	for id, role := range map[Identity]Role{gameID: RoleServer, backoffice: RoleClient, gm: RoleClient, internalID: RoleClient} {
		load(set1, id, role)
	}
	// 用戶端憑據不能當伺服器憑據載入（EKU 不對）。
	if raw, err := os.ReadFile(filepath.Join(set1, "svc_gm.pem")); err != nil { //nolint:gosec // 讀測試暫存目錄裡腳本剛產的檔
		t.Fatal(err)
	} else if _, err = LoadBundle(raw, gm, RoleServer, now); !errors.Is(err, ErrConfig) {
		t.Fatalf("用戶端憑證當伺服器載入：%v", err)
	}

	h := &counter{}
	_, addr := startServer(t, ServerConfig{Bundle: load(set1, gameID, RoleServer), Caller: backoffice, Scope: ScopeBackoffice(), Now: clock}, Read("GET /x", h))
	get := func(b *Bundle) error {
		res, err := newTestClient(t, ClientConfig{Bundle: b, Server: gameID, Now: clock}, addr).Do(context.Background(), Request{Method: http.MethodGet, Path: "/x"})
		if err == nil && res.Status != http.StatusOK {
			t.Fatalf("狀態 %d", res.Status)
		}
		return err
	}
	if err := get(load(set1, backoffice, RoleClient)); err != nil {
		t.Fatalf("同一次產出的營運後台：%v", err)
	}
	if err := get(load(set1, gm, RoleClient)); err == nil {
		t.Fatal("gm 身分連統計監聽要失敗")
	}
	if err := get(load(set2, backoffice, RoleClient)); err == nil {
		t.Fatal("另一次產出（另一把 CA）的營運後台要連不上")
	}
	if h.n.Load() != 1 {
		t.Fatalf("處理程式被呼叫 %d 次，應該只有 1 次", h.n.Load())
	}
}
