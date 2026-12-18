package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

type clock struct{}

// Now 用測試憑證的固定時刻：接遊戲的測試要在憑證有效期內。
func (clock) Now() time.Time { return svclinktest.Now() }

func env(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := kv[k]
		return v, ok
	}
}

func build(t *testing.T, kv map[string]string) *app.App {
	t.Helper()
	cfg, err := app.Load(env(kv))
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func send(t *testing.T, h http.Handler, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// 正式設定（沒設環境，或明寫 prod；部署包忘了給環境時也落在這裡）只有示範身分（ADR-0005 決策 5、9，2026-12-15 改）：
// 示範登入照常、寫入打開，每一款都記在後台自己的帳本、示範身分都能動；沒有正式帳號登入。
// 正式帳號與接遊戲的設定在正式環境起不來，由 TestLoadRejects 與 accounts_test 釘住。
func TestProductionIsDemoOnly(t *testing.T) {
	t.Parallel()
	for _, kv := range []map[string]string{{"MR_GM_MODE": "both"}, {"MR_STAGE": "prod", "MR_GM_MODE": "both"}} {
		cfg, err := app.Load(env(kv))
		if err != nil {
			t.Fatal(err)
		}
		p := app.Policy(cfg)
		if cfg.Env != api.EnvProd || !p.Writes || len(p.NoDemo) != 0 {
			t.Errorf("%v：環境 %q、寫入 %v、示範不能動 %v，要正式、打開、沒有", kv, cfg.Env, p.Writes, p.NoDemo)
		}
		a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		h := a.Handler()
		if code, _ := send(t, h, http.MethodGet, "/v1/demo/personas", "", nil); code != http.StatusOK {
			t.Errorf("%v：示範身分 %d，要 200", kv, code)
		}
		if code, _ := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": "ops-ming", "key": strings.Repeat("A", 43)}); code != http.StatusNotFound {
			t.Errorf("%v：正式帳號登入 %d，要 404", kv, code)
		}
		_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
		if info["env"] != "prod" || info["sign_in"] != false {
			t.Errorf("%v：info %v", kv, info)
		}
		games, _ := info["games"].([]any)
		if len(games) == 0 {
			t.Fatalf("%v：沒有遊戲 %v", kv, info)
		}
		code, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "support"})
		tok, _ := sess["token"].(string)
		if code != http.StatusCreated || tok == "" {
			t.Fatalf("%v：示範登入 %d %v", kv, code, sess)
		}
		for i, g := range games {
			m, _ := g.(map[string]any)
			if m["connected"] != false || m["demo"] != true {
				t.Errorf("%v：%v 要只在後台、示範身分能動", kv, m)
			}
			code, res := send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
				"id": fmt.Sprintf("c0ffee00c0ffee%02d", i), "game": m["id"], "player": "p-1024", "amount": 300, "reason": "斷線補償",
			})
			want, wantCode := "done", ""
			if !slices.Contains(anyStrings(m["features"]), "points") { // 沒有積分的遊戲（搶記憶體）：調整一律被拒
				want, wantCode = "refused", "not_adjustable"
			}
			if gotCode, _ := res["code"].(string); code != http.StatusOK || res["outcome"] != want || gotCode != wantCode {
				t.Errorf("%v：示範身分調整 %v：%d %v，要 %s %s", kv, m["id"], code, res, want, wantCode)
			}
		}
	}
}

// 讀設定：不認得的值一律報錯，不猜。
func TestLoadRejects(t *testing.T) {
	t.Parallel()
	link := map[string]string{"MR_STAGE": "next", "MR_PROJECT": "arcade-next", "MR_GM_BACCARAT_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24"}
	with := func(k, v string) map[string]string {
		m := maps.Clone(link)
		if v == "" {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	slots := map[string]string{"MR_STAGE": "next", "MR_PROJECT": "arcade-next", "MR_GM_SLOTS_PORT": "9200", "MR_EDGE_NET": "172.30.0.0/24"}
	withSlots := func(k, v string) map[string]string {
		m := maps.Clone(slots)
		if v == "" {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	for _, ok := range []map[string]string{link, slots, with("MR_GM_SLOTS_PORT", "9201")} {
		if _, err := app.Load(env(ok)); err != nil {
			t.Fatalf("合格的接遊戲設定被拒：%v：%v", ok, err)
		}
	}
	for name, kv := range map[string]map[string]string{
		"不認得的環境":          {"MR_STAGE": "dev"},
		"舊的預備環境值":         {"MR_STAGE": "staging"},
		"舊的本機環境值":         {"MR_STAGE": "local"},
		"留著改名前的環境變數":      {"MR_GM_ENV": "staging"},
		"新舊環境變數都給":        {"MR_STAGE": "next", "MR_GM_ENV": "next"},
		"正式環境接遊戲":         with("MR_STAGE", "prod"),
		"沒設環境就接遊戲":        with("MR_STAGE", ""),
		"接遊戲沒給專案":         with("MR_PROJECT", ""),
		"專案名稱不合格式":        with("MR_PROJECT", "Arcade_Next"),
		"埠不是數字":           with("MR_GM_BACCARAT_PORT", "http"),
		"埠是零":             with("MR_GM_BACCARAT_PORT", "0"),
		"埠超過範圍":           with("MR_GM_BACCARAT_PORT", "65536"),
		"老虎機的埠不是數字":       withSlots("MR_GM_SLOTS_PORT", "http"),
		"老虎機的埠是零":         withSlots("MR_GM_SLOTS_PORT", "0"),
		"老虎機的埠超過範圍":       withSlots("MR_GM_SLOTS_PORT", "65536"),
		"正式環境接老虎機":        withSlots("MR_STAGE", "prod"),
		"只接老虎機沒給專案":       withSlots("MR_PROJECT", ""),
		"只接老虎機沒給 edge 網段": withSlots("MR_EDGE_NET", ""),
		"接遊戲沒給 edge 網段":   with("MR_EDGE_NET", ""),
		"edge 網段是公網":      with("MR_EDGE_NET", "8.8.8.0/24"),
		"edge 網段太寬":       with("MR_EDGE_NET", "172.16.0.0/12"),
		"edge 網段沒對齊":      with("MR_EDGE_NET", "172.30.0.5/24"),
		"憑據不是絕對路徑":        with("MR_SVC_BUNDLE", "secrets/svc"),
		"稽核鏈檢查間隔不是數字":     {"MR_GM_CHAIN_CHECK_MS": "1m"},
		"稽核鏈檢查間隔太短":       {"MR_GM_CHAIN_CHECK_MS": "999"},
		"狀態資料夾不是絕對路徑":     {"MR_STATE_DIR": "state"},
		"管理埠綁全部介面":        {"MR_ADMIN_ADDR": "0.0.0.0:9090"},
		"受信任的代理是公網位址":     {"MR_TRUSTED_PROXIES": "8.8.8.8"},
		"受信任的代理是網段":       {"MR_TRUSTED_PROXIES": "172.30.0.0/16"},
		"停止寬限不是數字":        {"MR_SHUTDOWN_TIMEOUT_MS": "30s"},
		"等待遊戲帳本的上限是負的":    {"MR_GM_LEDGER_TIMEOUT_MS": "-1"},
		"等待遊戲帳本的上限超過停止":   {"MR_GM_LEDGER_TIMEOUT_MS": "40000"},
	} {
		if _, err := app.Load(env(kv)); !errors.Is(err, app.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
}

// 本機沒接遊戲：三款都是替身，照樣能登入、能寫。
func TestLocalUsesStandIns(t *testing.T) {
	t.Parallel()
	a := build(t, map[string]string{"MR_STAGE": "next"})
	_, info := send(t, a.Handler(), http.MethodGet, "/v1/info", "", nil)
	if strings.Contains(mustJSON(t, info["games"]), `"connected":true`) || strings.Contains(mustJSON(t, info["games"]), `"demo":false`) {
		t.Fatalf("本機 info %v", info)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 收到停止訊號：就緒檢查轉成 503，進行中的請求做完才關，然後 Serve 返回。
func TestServeDrains(t *testing.T) {
	t.Parallel()
	a := build(t, map[string]string{"MR_STAGE": "next", "MR_SHUTDOWN_TIMEOUT_MS": "2000", "MR_GM_LEDGER_TIMEOUT_MS": "500", "MR_STATE_DIR": t.TempDir()})
	var lc net.ListenConfig
	pub, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adm, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Serve(ctx, pub, adm) }()
	get := func(addr, path string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, http.NoBody)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := get(pub.Addr().String(), "/readyz"); code != http.StatusOK {
		t.Fatalf("就緒 %d", code)
	}
	if code := get(adm.Addr().String(), "/metrics"); code != http.StatusOK {
		t.Errorf("管理埠的指標 %d", code)
	}
	if code := get(pub.Addr().String(), "/metrics"); code != http.StatusNotFound {
		t.Errorf("公開埠不該有指標：%d", code)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve：%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("停止之後 Serve 沒有返回")
	}
	if !a.Draining() {
		t.Error("停止之後就緒檢查沒有轉成 503")
	}
}
