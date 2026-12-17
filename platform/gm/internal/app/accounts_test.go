package app_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// 測試用的金鑰：32 位元組、base64url 不補等號（43 字），和擁有者產生的格式相同。
var (
	opsKey = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	apKey  = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
)

func sha(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:])
}

// accountsYAML 是帳號設定檔：營運阿明、核准小芳、停用的客服。
func accountsYAML() string {
	return `# GM 的正式帳號：金鑰本身不放這裡，只放 SHA-256
accounts:
  - id: ops-ming
    name: 阿明
    roles: [operator]
    key_sha256: ` + sha(opsKey) + `
  - id: ap-fang
    name: 小芳
    roles: [approver]
    key_sha256: ` + sha(apKey) + `
  - id: cs-gone
    name: 離職
    roles: [support]
    key_sha256: ` + sha("gone") + `
    disabled: true
`
}

func writeAccounts(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gm_accounts")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// 帳號設定檔（YAML）：照寫的讀；不認得的欄位、雜湊不是 64 個小寫十六進位、沒有帳號、多份文件都拒絕。
func TestParseAccounts(t *testing.T) {
	t.Parallel()
	got, err := app.ParseAccounts([]byte(accountsYAML()))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != "ops-ming" || got[0].Name != "阿明" || len(got[0].Roles) != 1 || got[0].Roles[0] != gm.RoleOperator ||
		got[0].KeySHA256 != sha256.Sum256([]byte(opsKey)) || got[0].Disabled || !got[2].Disabled {
		t.Fatalf("讀到 %+v", got)
	}
	for name, body := range map[string]string{
		"不認得的欄位": strings.Replace(accountsYAML(), "    disabled: true", "    disabled: true\n    admin: true", 1),
		"雜湊太短":   strings.Replace(accountsYAML(), sha(opsKey), sha(opsKey)[:63], 1),
		"雜湊大寫":   strings.Replace(accountsYAML(), sha(opsKey), strings.ToUpper(sha(opsKey)), 1),
		"放了金鑰本身": strings.Replace(accountsYAML(), "key_sha256: "+sha(opsKey), "key: "+opsKey, 1),
		"沒有帳號":   "accounts: []\n",
		"空檔":     "",
		"兩份文件":   accountsYAML() + "---\n" + accountsYAML(),
	} {
		if _, err := app.ParseAccounts([]byte(body)); !errors.Is(err, app.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
}

// 讀設定：帳號設定檔要是絕對路徑；正式環境（含沒設環境）給了就起不來；檔案讀不到或內容不合規定，服務起不來。
func TestAccountsConfig(t *testing.T) {
	t.Parallel()
	for name, kv := range map[string]map[string]string{
		"不是絕對路徑": {"MR_STAGE": "next", "MR_GM_ACCOUNTS": "secrets/gm_accounts"},
		"正式環境":   {"MR_STAGE": "prod", "MR_GM_ACCOUNTS": "/run/secrets/gm_accounts"},
		"沒設環境":   {"MR_GM_ACCOUNTS": "/run/secrets/gm_accounts"},
	} {
		if _, err := app.Load(env(kv)); !errors.Is(err, app.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
	for name, path := range map[string]string{
		"檔案不存在": filepath.Join(t.TempDir(), "nope"),
		"內容不對":  writeAccounts(t, "accounts: []\n"),
		"帳號重複":  writeAccounts(t, accountsYAML()+strings.SplitN(accountsYAML(), "accounts:\n", 2)[1]),
	} {
		cfg, err := app.Load(env(map[string]string{"MR_STAGE": "next", "MR_GM_ACCOUNTS": path}))
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if _, err := app.New(t.Context(), cfg, nil, clock{}, nil); err == nil {
			t.Errorf("%s：服務要起不來", name)
		}
	}
}

// 預備環境接上百家樂、用正式帳號登入：調整照遊戲的格式送到百家樂的 GM 監聽（冪等鍵是帳號加上呼叫端的編號），查玩家讀百家樂的帳。
// 這是 ADR-0006 決策 6 要的那一條路：示範身分碰不到，正式帳號才動得了。
func TestStagingAccountAdjustsBaccarat(t *testing.T) {
	t.Parallel()
	cfg, f := linked(t)
	cfg.Accounts = writeAccounts(t, accountsYAML())
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	if _, info := send(t, h, http.MethodGet, "/v1/info", "", nil); info["sign_in"] != true {
		t.Errorf("info %v：要標出能用正式帳號登入", info)
	}
	code, sess := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": "ops-ming", "key": opsKey})
	tok, _ := sess["token"].(string)
	if code != http.StatusCreated || tok == "" {
		t.Fatalf("登入 %d %v", code, sess)
	}
	code, res := send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
		"id": "c0ffee00c0ffee00", "game": "baccarat", "player": player, "amount": 500, "reason": "斷線補償",
	})
	if code != http.StatusOK || res["outcome"] != "done" {
		t.Fatalf("調整 %d %v", code, res)
	}
	got := f.received()
	if len(got) != 1 || got[0]["player"] != player || got[0]["amount"] != float64(500) || got[0]["note"] != "斷線補償" {
		t.Fatalf("百家樂收到 %v", got)
	}
	f.mu.Lock()
	keys := append([]string(nil), f.keys...)
	f.mu.Unlock()
	if len(keys) != 1 || keys[0] != "ops-ming:c0ffee00c0ffee00" {
		t.Errorf("冪等鍵 %v，要帳號加上呼叫端的編號（API 這樣組指令編號，兩個人的編號撞不到一起）", keys)
	}
	code, pl := send(t, h, http.MethodGet, "/v1/players/baccarat/"+player, tok, nil)
	if code != http.StatusOK || pl["balance"] != float64(12500) {
		t.Errorf("查玩家 %d %v", code, pl)
	}
	if code, _ := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": "cs-gone", "key": "gone"}); code != http.StatusUnauthorized {
		t.Errorf("停用的帳號登入 %d，要 401", code)
	}
}
