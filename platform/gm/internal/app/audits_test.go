package app_test

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// signIn 用正式帳號登入，回權杖。
func signIn(t *testing.T, h http.Handler, account, key string) string {
	t.Helper()
	code, sess := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": account, "key": key})
	tok, _ := sess["token"].(string)
	if code != http.StatusCreated || tok == "" {
		t.Fatalf("%s 登入 %d %v", account, code, sess)
	}
	return tok
}

// demoSignIn 用示範身分登入，回權杖。
func demoSignIn(t *testing.T, h http.Handler, persona string) string {
	t.Helper()
	code, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": persona})
	tok, _ := sess["token"].(string)
	if code != http.StatusCreated || tok == "" {
		t.Fatalf("示範登入 %d %v", code, sess)
	}
	return tok
}

// rows 讀一份清單（稽核紀錄或申請）的筆數。
func rows(t *testing.T, h http.Handler, path, key, tok string) int {
	t.Helper()
	code, body := send(t, h, http.MethodGet, path, tok, nil)
	if code != http.StatusOK {
		t.Fatalf("%s：%d %v", path, code, body)
	}
	list, _ := body[key].([]any)
	return len(list)
}

// 設了 MR_STATE_DIR（預備站掛的卷）：重新部署之後，正式帳號的稽核紀錄與還沒核准的申請都在，核准得了；
// 示範身分做的事不進檔案、重新部署就清空（ADR-0005 決策 9）；登入照舊要重來。
func TestRealAuditSurvivesRedeploy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kv := map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both", "MR_STATE_DIR": dir, "MR_GM_ACCOUNTS": writeAccounts(t, accountsYAML())}
	before := build(t, kv).Handler()
	ops, demo := signIn(t, before, "ops-ming", opsKey), demoSignIn(t, before, "operator")
	for tok, id := range map[string]string{ops: "c0ffee00c0ffee00", demo: "c0ffee00c0ffee01"} {
		code, res := send(t, before, http.MethodPost, "/v1/adjust", tok, map[string]any{
			"id": id, "game": "demo-ledger", "player": "p-1024", "amount": 5000, "reason": "斷線補償",
		})
		if code != http.StatusOK || res["outcome"] != "pending" {
			t.Fatalf("超過門檻的調整 %d %v，要成為申請", code, res)
		}
	}
	if n := rows(t, before, "/v1/requests", "requests", demo); n != 1 {
		t.Fatalf("示範身分看到 %d 筆申請，要自己的 1 筆", n)
	}

	after := build(t, kv).Handler()
	if code, _ := send(t, after, http.MethodGet, "/v1/audit", ops, nil); code != http.StatusUnauthorized {
		t.Errorf("重新部署之前的權杖 %d，要 401", code)
	}
	ops = signIn(t, after, "ops-ming", opsKey)
	if a, r := rows(t, after, "/v1/audit", "records", ops), rows(t, after, "/v1/requests", "requests", ops); a != 3 || r != 1 {
		t.Errorf("重新部署之後正式帳號看到 %d 筆紀錄、%d 筆申請，要 3 筆（登入、申請、再登入）、1 筆", a, r)
	}
	demo = demoSignIn(t, after, "operator")
	if a, r := rows(t, after, "/v1/audit", "records", demo), rows(t, after, "/v1/requests", "requests", demo); a != 0 || r != 0 {
		t.Errorf("重新部署之後示範身分看到 %d 筆紀錄、%d 筆申請，要清空", a, r)
	}
	code, res := send(t, after, http.MethodPost, "/v1/approve", signIn(t, after, "ap-fang", apKey), map[string]any{
		"id": "c0ffee00c0ffee02", "request": "ops-ming:c0ffee00c0ffee00", "note": "看過工單",
	})
	if code != http.StatusOK || res["outcome"] != "done" {
		t.Errorf("重新部署之後核准之前的申請 %d %v", code, res)
	}
	b, err := os.ReadFile(filepath.Join(dir, "audit.jsonl")) //nolint:gosec // 測試自己的暫存檔
	if err != nil || bytes.Contains(b, []byte(`"demo":true`)) || bytes.Count(b, []byte("\n")) != 6 {
		t.Errorf("檔案 %v：\n%s要 6 行（登入三次、申請、核准的意圖與結果）、沒有示範身分", err, b)
	}
}

// 檔案驗不過就不啟動：換版時新的那一份起不來，舊的繼續服務。
func TestCorruptAuditStopsStartup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "audit.jsonl"), []byte(strings.Repeat("x", 9)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := app.Load(env(map[string]string{"MR_STAGE": "next", "MR_STATE_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.New(t.Context(), cfg, nil, clock{}, nil); !errors.Is(err, gm.ErrCorrupt) {
		t.Errorf("稽核紀錄壞了：%v，要 ErrCorrupt、不啟動", err)
	}
}
