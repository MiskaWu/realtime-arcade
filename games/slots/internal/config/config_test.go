package config

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	t.Parallel()
	secret := strings.Repeat("s", 32)
	for name, c := range map[string]struct {
		env  map[string]string
		want error
	}{
		"只給密鑰":       {map[string]string{"MR_JWT_SECRET": secret}, nil},
		"沒有密鑰":       {map[string]string{}, ErrMissing},
		"密鑰太短":       {map[string]string{"MR_JWT_SECRET": "short"}, ErrInvalid},
		"開發模式綁本機":    {map[string]string{"MR_TEST_MODE": "1"}, nil},
		"開發模式不得對外":   {map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": "0.0.0.0:8080"}, ErrInvalid},
		"開發模式不得省略主機": {map[string]string{"MR_TEST_MODE": "1", "MR_ADDR": ":8080"}, ErrInvalid},
		"代理是位址":      {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "172.30.0.2"}, nil},
		"代理是網段":      {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "172.30.0.0/24"}, ErrInvalid},
		"代理是名稱":      {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "edge"}, ErrInvalid},
		"代理在公網":      {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "8.8.8.8"}, ErrInvalid},
		"登入上限不是數字":   {map[string]string{"MR_JWT_SECRET": secret, "MR_GUEST_PER_MIN": "x"}, ErrInvalid},
		"關機期限是負的":    {map[string]string{"MR_JWT_SECRET": secret, "MR_SHUTDOWN_TIMEOUT_MS": "-1"}, ErrInvalid},
	} {
		got, err := Load(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok })
		if !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
		}
		if err == nil && (got.GuestPerMin != 10 || got.ShutdownTimeout != 30*time.Second) {
			t.Errorf("%s：預設值 %+v", name, got)
		}
		if s := fmt.Sprint(got.Masked()...); strings.Contains(s, secret) || strings.Contains(s, devSecret) {
			t.Errorf("%s：日誌洩漏密鑰", name)
		}
	}
}

// 部署時每款用同一份容器範本，給的是這組變數（deploy/README.md「新遊戲的伺服器要配合什麼」）；
// 名稱寫錯的話這裡會讀到預設值，伺服器綁在本機、容器外連不進來。
func TestLoadDeployEnv(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"MR_ADDR": "0.0.0.0:8080", "MR_ADMIN_ADDR": "127.0.0.1:9090", "MR_WEB_DIR": "/app/slots/web",
		"MR_SHUTDOWN_TIMEOUT_MS": "30000", "MR_TRUSTED_PROXIES": "172.30.0.2", "MR_JWT_SECRET": strings.Repeat("s", 64),
	}
	got, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	if got.Addr != "0.0.0.0:8080" || got.WebDir != "/app/slots/web" || got.ShutdownTimeout != 30*time.Second ||
		len(got.TrustedProxies) != 1 || got.TrustedProxies[0].String() != "172.30.0.2" || string(got.JWTSecret) != env["MR_JWT_SECRET"] {
		t.Fatalf("%+v", got)
	}
}

// 統計監聽埠、營運金鑰、演練憑證與部署版本（platform/opsmetrics/SPEC.md §2、§3）。
// 金鑰與憑證至少 32 位元組；上一把只在輪替時給，不能單獨給；統計埠只綁本機或私有網段、不與公開埠共用，一定要有營運金鑰。
func TestLoadStatsAndDrill(t *testing.T) {
	t.Parallel()
	secret, ops, old, drill := strings.Repeat("s", 32), strings.Repeat("o", 32), strings.Repeat("q", 32), strings.Repeat("d", 32)
	base := func(kv ...string) map[string]string {
		env := map[string]string{"MR_JWT_SECRET": secret}
		for i := 0; i+1 < len(kv); i += 2 {
			env[kv[i]] = kv[i+1]
		}
		return env
	}
	for name, c := range map[string]struct {
		env  map[string]string
		want error
	}{
		"都沒給：統計埠與演練登入關閉": {base(), nil},
		"統計埠與金鑰":         {base("MR_STATS_ADDR", "127.0.0.1:9100", "MR_OPS_KEY", ops), nil},
		"統計埠綁私有網段":       {base("MR_STATS_ADDR", "10.0.0.5:9100", "MR_OPS_KEY", ops), nil},
		"統計埠與兩把金鑰":       {base("MR_STATS_ADDR", "127.0.0.1:9100", "MR_OPS_KEY", ops, "MR_OPS_KEY_PREVIOUS", old), nil},
		"統計埠沒有金鑰":        {base("MR_STATS_ADDR", "127.0.0.1:9100"), ErrMissing},
		"金鑰沒有統計埠":        {base("MR_OPS_KEY", ops), ErrMissing},
		"營運金鑰太短":         {base("MR_STATS_ADDR", "127.0.0.1:9100", "MR_OPS_KEY", "short"), ErrInvalid},
		"上一把營運金鑰太短":      {base("MR_STATS_ADDR", "127.0.0.1:9100", "MR_OPS_KEY", ops, "MR_OPS_KEY_PREVIOUS", "short"), ErrInvalid},
		"只給上一把營運金鑰":      {base("MR_STATS_ADDR", "127.0.0.1:9100", "MR_OPS_KEY_PREVIOUS", old), ErrMissing},
		"統計埠綁所有介面":       {base("MR_STATS_ADDR", "0.0.0.0:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠綁公網位址":       {base("MR_STATS_ADDR", "8.8.8.8:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠省略主機":        {base("MR_STATS_ADDR", ":9100", "MR_OPS_KEY", ops), ErrInvalid},
		// 主機不是 IP 字面值就不知道會綁到哪裡：「0」由作業系統當成所有介面，名稱由解析決定。
		"統計埠的主機是數字縮寫":    {base("MR_STATS_ADDR", "0:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠的主機是網域名稱":    {base("MR_STATS_ADDR", "example.com:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠的主機是單段名稱":    {base("MR_STATS_ADDR", "myhost:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠綁 IPv6 所有介面": {base("MR_STATS_ADDR", "[::]:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠是對映的公網位址":    {base("MR_STATS_ADDR", "[::ffff:8.8.8.8]:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠是鏈路本地位址":     {base("MR_STATS_ADDR", "[fe80::1%en0]:9100", "MR_OPS_KEY", ops), ErrInvalid},
		"統計埠綁 localhost": {base("MR_STATS_ADDR", "localhost:9100", "MR_OPS_KEY", ops), nil},
		"統計埠綁 IPv6 本機":   {base("MR_STATS_ADDR", "[::1]:9100", "MR_OPS_KEY", ops), nil},
		"統計埠綁 IPv6 私有網段": {base("MR_STATS_ADDR", "[fd00::5]:9100", "MR_OPS_KEY", ops), nil},
		"統計埠與公開埠相同":      {base("MR_ADDR", "127.0.0.1:8080", "MR_STATS_ADDR", "127.0.0.1:8080", "MR_OPS_KEY", ops), ErrInvalid},
		"演練憑證":           {base("MR_DRILL_KEY", drill), nil},
		"演練憑證兩把":         {base("MR_DRILL_KEY", drill, "MR_DRILL_KEY_PREVIOUS", old), nil},
		"演練憑證太短":         {base("MR_DRILL_KEY", "short"), ErrInvalid},
		"只給上一把演練憑證":      {base("MR_DRILL_KEY_PREVIOUS", old), ErrMissing},
		"部署版本":           {base("MR_BUILD_VERSION", "v0.4.1-3-gabc123"), nil},
		"部署版本有空白":        {base("MR_BUILD_VERSION", "v 1"), ErrInvalid},
		"部署版本超過 64 字":    {base("MR_BUILD_VERSION", strings.Repeat("v", 65)), ErrInvalid},
	} {
		got, err := Load(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok })
		if !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
			continue
		}
		if s := fmt.Sprint(got.Masked()...); strings.Contains(s, ops) || strings.Contains(s, old) || strings.Contains(s, drill) {
			t.Errorf("%s：日誌洩漏金鑰或演練憑證", name)
		}
		if err != nil {
			continue
		}
		if got.StatsAddr != c.env["MR_STATS_ADDR"] {
			t.Errorf("%s：統計埠 %q", name, got.StatsAddr)
		}
		if want := keys(c.env["MR_OPS_KEY"], c.env["MR_OPS_KEY_PREVIOUS"]); fmt.Sprint(got.OpsKeys) != fmt.Sprint(want) {
			t.Errorf("%s：營運金鑰 %q，應該是 %q", name, got.OpsKeys, want)
		}
		if want := keys(c.env["MR_DRILL_KEY"], c.env["MR_DRILL_KEY_PREVIOUS"]); fmt.Sprint(got.DrillKeys) != fmt.Sprint(want) {
			t.Errorf("%s：演練憑證 %q，應該是 %q", name, got.DrillKeys, want)
		}
		if want := cmp.Or(c.env["MR_BUILD_VERSION"], "dev"); got.Build != want {
			t.Errorf("%s：部署版本 %q，應該是 %q", name, got.Build, want)
		}
	}
}

func keys(s ...string) [][]byte {
	var out [][]byte
	for _, k := range s {
		if k != "" {
			out = append(out, []byte(k))
		}
	}
	return out
}
