package config

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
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
		// 公開埠只收數字：服務名稱（「:http」）在綁定時才換成 80，統計埠的撞埠檢查會被跳過（L-500）。
		"公開位址省略主機":    {map[string]string{"MR_JWT_SECRET": secret, "MR_ADDR": ":8080"}, nil},
		"公開埠是服務名稱":    {map[string]string{"MR_JWT_SECRET": secret, "MR_ADDR": ":http"}, ErrInvalid},
		"公開位址沒有埠":     {map[string]string{"MR_JWT_SECRET": secret, "MR_ADDR": "127.0.0.1"}, ErrInvalid},
		"公開埠超過 65535": {map[string]string{"MR_JWT_SECRET": secret, "MR_ADDR": "127.0.0.1:65536"}, ErrInvalid},
		"代理是位址":       {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "172.30.0.2"}, nil},
		"代理是網段":       {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "172.30.0.0/24"}, ErrInvalid},
		"代理是名稱":       {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "edge"}, ErrInvalid},
		"代理在公網":       {map[string]string{"MR_JWT_SECRET": secret, "MR_TRUSTED_PROXIES": "8.8.8.8"}, ErrInvalid},
		"登入上限不是數字":    {map[string]string{"MR_JWT_SECRET": secret, "MR_GUEST_PER_MIN": "x"}, ErrInvalid},
		"關機期限是負的":     {map[string]string{"MR_JWT_SECRET": secret, "MR_SHUTDOWN_TIMEOUT_MS": "-1"}, ErrInvalid},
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

// 允許來源清單（MR_ALLOWED_ORIGINS）是 WebSocket 的 Origin 比對樣式（coder/websocket 用 path.Match，比主機或「協定://主機」）。
// 會比對到任意網站的樣式（`*`、`*.*`、`https://*`）等於全開，寫錯的樣式要等第一條連線才報錯：兩種都在啟動時拒絕（#114 P-08）。
// 合格的清單照原樣留下，啟動日誌印出來，設定寫錯時看得到。
func TestLoadAllowedOrigins(t *testing.T) {
	t.Parallel()
	secret := strings.Repeat("s", 32)
	for name, c := range map[string]struct {
		origins string
		want    error
		list    []string
	}{
		"沒設（只允許同源）":  {"", nil, nil},
		"網域":         {"arcade.example.com", nil, []string{"arcade.example.com"}},
		"網域與埠":       {"arcade.example.com:8443, localhost:5173", nil, []string{"arcade.example.com:8443", "localhost:5173"}},
		"子網域的萬用字元":   {"*.arcade.example.com", nil, []string{"*.arcade.example.com"}},
		"帶協定":        {"https://arcade.example.com", nil, []string{"https://arcade.example.com"}},
		"只有萬用字元":     {"*", ErrInvalid, nil},
		"混在清單裡的萬用字元": {"arcade.example.com,*", ErrInvalid, nil},
		"兩段萬用字元":     {"*.*", ErrInvalid, nil},
		"帶埠的萬用字元":    {"*:*", ErrInvalid, nil},
		"帶協定的萬用字元":   {"https://*", ErrInvalid, nil},
		"樣式寫錯":       {"arcade[.example.com", ErrInvalid, nil},
	} {
		env := map[string]string{"MR_JWT_SECRET": secret, "MR_ALLOWED_ORIGINS": c.origins}
		got, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
			continue
		}
		if err != nil {
			continue
		}
		if !slices.Equal(got.AllowedOrigins, c.list) {
			t.Errorf("%s：清單 %q，要 %q", name, got.AllowedOrigins, c.list)
		}
		m := got.Masked()
		if i := slices.Index(m, any("allowed_origins")); i < 0 || i+1 >= len(m) || fmt.Sprint(m[i+1]) != fmt.Sprint(c.list) {
			t.Errorf("%s：啟動日誌沒有印出允許來源清單 %q：%v", name, c.list, m)
		}
	}
}

// 統計監聽、營運金鑰、演練憑證與部署版本（platform/opsmetrics/SPEC.md §2、§3；ADR-0006）。
// 金鑰與憑證至少 32 位元組；上一把只在輪替時給，不能單獨給。統計監聽有 MR_STATS_PORT 才開，一定要有營運金鑰、edge 網段、專案與位子；
// 埠不與公開埠相同；edge 網段是 /24 或更窄的 IPv4 網段起點。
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
	// stats 是預備站接上這款時部署給的統計設定（D 線 2026-12-11 的說明第 1 項）；kv 覆寫，值是空字串就拿掉那個變數。
	stats := func(kv ...string) map[string]string {
		env := base("MR_STATS_PORT", "9100", "MR_OPS_KEY", ops, "MR_EDGE_NET", "172.30.0.0/24", "MR_PROJECT", "arcade-next", "MR_SLOT", "a")
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(env, kv[i])
			} else {
				env[kv[i]] = kv[i+1]
			}
		}
		return env
	}
	for name, c := range map[string]struct {
		env  map[string]string
		want error
	}{
		"都沒給：統計監聽與演練登入關閉": {base(), nil},
		"統計監聽設定齊全":        {stats(), nil},
		"位子 b":            {stats("MR_SLOT", "b"), nil},
		"兩把營運金鑰":          {stats("MR_OPS_KEY_PREVIOUS", old), nil},
		"統計埠沒有金鑰":         {stats("MR_OPS_KEY", ""), ErrMissing},
		"金鑰沒有統計埠":         {base("MR_OPS_KEY", ops), ErrMissing},
		"營運金鑰太短":          {stats("MR_OPS_KEY", "short"), ErrInvalid},
		"上一把營運金鑰太短":       {stats("MR_OPS_KEY_PREVIOUS", "short"), ErrInvalid},
		"只給上一把營運金鑰":       {stats("MR_OPS_KEY", "", "MR_OPS_KEY_PREVIOUS", old), ErrMissing},
		"埠不是數字":           {stats("MR_STATS_PORT", "stats"), ErrInvalid},
		"埠是 0":            {stats("MR_STATS_PORT", "0"), ErrInvalid},
		"埠超過 65535":       {stats("MR_STATS_PORT", "65536"), ErrInvalid},
		"埠和公開埠相同":         {stats("MR_ADDR", "127.0.0.1:9100"), ErrInvalid},
		"埠號前面帶 0 也和公開埠相同": {stats("MR_STATS_PORT", "09100", "MR_ADDR", "127.0.0.1:9100"), ErrInvalid},
		"公開埠用服務名稱寫成統計埠":   {stats("MR_STATS_PORT", "80", "MR_ADDR", "127.0.0.1:http"), ErrInvalid},
		"沒有 edge 網段":      {stats("MR_EDGE_NET", ""), ErrInvalid},
		"edge 網段是 IPv6":   {stats("MR_EDGE_NET", "fd00::/64"), ErrInvalid},
		"edge 網段比 /24 寬":  {stats("MR_EDGE_NET", "172.30.0.0/16"), ErrInvalid},
		"edge 網段不是網段起點":   {stats("MR_EDGE_NET", "172.30.0.5/24"), ErrInvalid},
		"沒有專案":            {stats("MR_PROJECT", ""), ErrMissing},
		"位子不是 a 或 b":      {stats("MR_SLOT", "c"), ErrInvalid},
		"沒有位子":            {stats("MR_SLOT", ""), ErrInvalid},
		"演練憑證":            {base("MR_DRILL_KEY", drill), nil},
		"演練憑證兩把":          {base("MR_DRILL_KEY", drill, "MR_DRILL_KEY_PREVIOUS", old), nil},
		"演練憑證太短":          {base("MR_DRILL_KEY", "short"), ErrInvalid},
		"只給上一把演練憑證":       {base("MR_DRILL_KEY_PREVIOUS", old), ErrMissing},
		"部署版本":            {base("MR_BUILD_VERSION", "v0.4.1-3-gabc123"), nil},
		"部署版本有空白":         {base("MR_BUILD_VERSION", "v 1"), ErrInvalid},
		"部署版本超過 64 字":     {base("MR_BUILD_VERSION", strings.Repeat("v", 65)), ErrInvalid},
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
		if port := c.env["MR_STATS_PORT"]; strconv.FormatUint(uint64(got.StatsPort), 10) != cmp.Or(port, "0") {
			t.Errorf("%s：統計埠 %d", name, got.StatsPort)
		}
		if c.env["MR_STATS_PORT"] != "" {
			if got.EdgeNet.String() != c.env["MR_EDGE_NET"] || got.Project != c.env["MR_PROJECT"] || got.Slot != c.env["MR_SLOT"] || got.SvcBundle != SvcBundleFile {
				t.Errorf("%s：edge %s、專案 %q、位子 %q、憑據 %q", name, got.EdgeNet, got.Project, got.Slot, got.SvcBundle)
			}
		} else if got.SvcBundle != "" {
			t.Errorf("%s：沒開統計監聽卻有憑據路徑 %q", name, got.SvcBundle)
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

// 部署環境（MR_STAGE）：伺服器只載入在這個環境開放的款式（engine.md §3.2 的 stages）。
// 沒設就當正式環境：部署包漏給時寧可少開只開預備環境的款式，不在正式站多開。
func TestLoadStage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set   bool
		value string
		want  string
		err   error
	}{
		"沒設：當正式環境":  {false, "", "prod", nil},
		"空字串：當正式環境": {true, "", "prod", nil},
		"預備環境":      {true, "next", "next", nil},
		"正式環境":      {true, "prod", "prod", nil},
		"不認得的環境":    {true, "dev", "", ErrInvalid},
		"大寫":        {true, "NEXT", "", ErrInvalid},
	} {
		env := map[string]string{"MR_JWT_SECRET": strings.Repeat("s", 64)}
		if c.set {
			env["MR_STAGE"] = c.value
		}
		got, err := Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if !errors.Is(err, c.err) {
			t.Errorf("%s：錯誤 %v，應為 %v", name, err, c.err)
			continue
		}
		if err == nil && got.Stage != c.want {
			t.Errorf("%s：環境 %q，應為 %q", name, got.Stage, c.want)
		}
	}
}

// L4 用的固定伺服器種子（MR_TEST_SERVER_SEED）：知道它就知道每一局的結果，所以和預設密鑰同一道防線——
// 只在 MR_TEST_MODE=1 而且公開埠綁本機時收，其他情況拒絕啟動；日誌只寫有沒有設，不寫值。
func TestLoadTestSeed(t *testing.T) {
	t.Parallel()
	secret := strings.Repeat("s", 32)
	seed := strings.Repeat("ab", 32)
	for name, c := range map[string]struct {
		env  map[string]string
		want error
	}{
		"沒給就是每次隨機":     {map[string]string{"MR_TEST_MODE": "1"}, nil},
		"測試模式綁本機":      {map[string]string{"MR_TEST_MODE": "1", "MR_TEST_SERVER_SEED": seed}, nil},
		"測試模式綁本機也給了密鑰": {map[string]string{"MR_TEST_MODE": "1", "MR_JWT_SECRET": secret, "MR_TEST_SERVER_SEED": seed}, nil},
		"不是測試模式":       {map[string]string{"MR_JWT_SECRET": secret, "MR_TEST_SERVER_SEED": seed}, ErrInvalid},
		"測試模式寫成別的值":    {map[string]string{"MR_TEST_MODE": "true", "MR_JWT_SECRET": secret, "MR_TEST_SERVER_SEED": seed}, ErrInvalid},
		"測試模式對外":       {map[string]string{"MR_TEST_MODE": "1", "MR_JWT_SECRET": secret, "MR_ADDR": "0.0.0.0:8080", "MR_TEST_SERVER_SEED": seed}, ErrInvalid},
		"測試模式省略主機":     {map[string]string{"MR_TEST_MODE": "1", "MR_JWT_SECRET": secret, "MR_ADDR": ":8080", "MR_TEST_SERVER_SEED": seed}, ErrInvalid},
		"太短":           {map[string]string{"MR_TEST_MODE": "1", "MR_TEST_SERVER_SEED": "abcd"}, ErrInvalid},
		"不是十六進位":       {map[string]string{"MR_TEST_MODE": "1", "MR_TEST_SERVER_SEED": strings.Repeat("zz", 32)}, ErrInvalid},
	} {
		got, err := Load(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok })
		if !errors.Is(err, c.want) {
			t.Errorf("%s：%v，要 %v", name, err, c.want)
			continue
		}
		if err != nil {
			continue
		}
		_, given := c.env["MR_TEST_SERVER_SEED"]
		if (got.TestSeed != nil) != given {
			t.Errorf("%s：TestSeed %v，給了 %v", name, got.TestSeed, given)
		}
		if given && fmt.Sprintf("%x", *got.TestSeed) != seed {
			t.Errorf("%s：TestSeed %x，要 %s", name, *got.TestSeed, seed)
		}
		m := got.Masked()
		if s := fmt.Sprint(m...); strings.Contains(s, seed) {
			t.Errorf("%s：日誌洩漏固定種子：%s", name, s)
		}
		if i := slices.Index(m, any("test_seed")); i < 0 || i+1 >= len(m) || m[i+1] != any(given) {
			t.Errorf("%s：日誌要寫有沒有設固定種子（test_seed %v）：%v", name, given, m)
		}
	}
}
