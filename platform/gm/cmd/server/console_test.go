package main

import (
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 本機與預備環境的頁面多一個「帳號＋金鑰」登入區塊與主控台腳本；正式環境的頁面照舊沒有腳本與表單（TestSecurityHeaders）。

func consoleHandler(t *testing.T) http.Handler {
	t.Helper()
	v, err := seedDemo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := renderPage(v, true)
	if err != nil {
		t.Fatal(err)
	}
	return newHandler(p, func() bool { return false })
}

// 登入表單：帳號與金鑰兩欄、送出交給腳本。沒有腳本時表單送不出去（method=post 加 CSP 的 form-action 'none'），
// 金鑰不會因為退回瀏覽器預設的 GET 送出而進到網址與日誌。
func TestConsolePageHasSignInForm(t *testing.T) {
	code, hdr, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	if code != http.StatusOK {
		t.Fatalf("頁面 %d", code)
	}
	for _, want := range []string{
		`<form id="signin" method="post" novalidate>`,
		`name="account"`, `autocomplete="username"`,
		`name="key" type="password"`, `autocomplete="current-password"`,
		`<button type="submit" class="btn primary">登入</button>`,
		`data-api="/gm/v1/"`,
		`<script src="/gm/static/console.js" defer></script>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("頁面少了 %s", want)
		}
	}
	if strings.Contains(body, " action=") {
		t.Error("表單不該有 action：送出只走腳本")
	}
	if n := strings.Count(body, "<script"); n != 1 {
		t.Errorf("頁面有 %d 個 <script>，只能有主控台腳本一個（不准內嵌腳本）", n)
	}
	if strings.Contains(body, " style=") || regexp.MustCompile(`\son[a-z]+=`).MatchString(body) {
		t.Error("頁面不該有內嵌樣式或事件屬性")
	}
	if got := hdr.Get("Content-Security-Policy"); got != consoleCSP {
		t.Errorf("CSP 是 %q", got)
	}
}

// 主控台的 CSP：腳本與連線只准同源，其餘和唯讀頁一樣全關；不准內嵌腳本與 eval。
func TestConsoleCSP(t *testing.T) {
	dirs := map[string]string{}
	for d := range strings.SplitSeq(consoleCSP, ";") {
		name, val, _ := strings.Cut(strings.TrimSpace(d), " ")
		dirs[name] = val
	}
	want := map[string]string{
		"default-src": "'none'", "script-src": "'self'", "connect-src": "'self'", "style-src": "'self'", "img-src": "'self'",
		"base-uri": "'none'", "form-action": "'none'", "frame-ancestors": "'none'",
	}
	if len(dirs) != len(want) {
		t.Errorf("CSP 的指令 %v，要 %v", dirs, want)
	}
	for k, v := range want {
		if dirs[k] != v {
			t.Errorf("%s 是 %q，要 %q", k, dirs[k], v)
		}
	}
}

// 腳本只在有主控台的頁面送；正式環境的處理者沒有這條路徑。
func TestConsoleScriptOnlyWithConsole(t *testing.T) {
	code, hdr, body := do(t, consoleHandler(t), http.MethodGet, "/gm/static/console.js")
	if code != http.StatusOK || hdr.Get("Content-Type") != "text/javascript; charset=utf-8" || body != string(consoleJS) || len(consoleJS) == 0 {
		t.Errorf("主控台腳本 %d %q（%d 位元組）", code, hdr.Get("Content-Type"), len(body))
	}
	if hdr.Get("Content-Security-Policy") != consoleCSP || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("腳本少了安全標頭：%v", hdr)
	}
	prod, _ := testHandler(t)
	for _, p := range []string{"/gm/static/console.js", "/static/console.js"} {
		if code, _, _ := do(t, prod, http.MethodGet, p); code != http.StatusNotFound {
			t.Errorf("正式環境的 %s 是 %d，要 404", p, code)
		}
	}
}

// 腳本只用 textContent 寫畫面（伺服器回的名稱與代碼不會變成 HTML），不把金鑰存起來、不放進網址。
func TestConsoleScriptStaysSafe(t *testing.T) {
	src := string(consoleJS)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "localStorage", "?key=", "&key="} {
		if strings.Contains(src, bad) {
			t.Errorf("主控台腳本不該用 %s", bad)
		}
	}
	if !strings.Contains(src, `"use strict"`) {
		t.Error("主控台腳本要用嚴格模式")
	}
}

// 角色與動作的名稱由伺服器的對照表給腳本（data-* 屬性），腳本裡不另抄一份。
func TestConsoleLabelsComeFromServer(t *testing.T) {
	_, _, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	for attr, keys := range map[string][]string{
		"data-roles":   rolesOf(),
		"data-actions": actionsOf(),
	} {
		m := regexp.MustCompile(attr + `="([^"]*)"`).FindStringSubmatch(body)
		if m == nil {
			t.Errorf("頁面少了 %s", attr)
			continue
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &got); err != nil {
			t.Errorf("%s 不是 JSON：%v", attr, err)
			continue
		}
		if len(got) != len(keys) {
			t.Errorf("%s 有 %d 項，要 %d 項", attr, len(got), len(keys))
		}
		for _, k := range keys {
			if got[k] == "" {
				t.Errorf("%s 少了 %s", attr, k)
			}
		}
	}
	for _, code := range append(rolesOf(), actionsOf()...) {
		if strings.Contains(string(consoleJS), `"`+code+`"`) {
			t.Errorf("腳本裡抄了 %s 的名稱", code)
		}
	}
}

func rolesOf() []string {
	s := make([]string, 0, len(gm.Roles()))
	for _, r := range gm.Roles() {
		s = append(s, string(r))
	}
	return s
}

func actionsOf() []string {
	s := make([]string, 0, len(gm.Actions()))
	for _, a := range gm.Actions() {
		s = append(s, string(a))
	}
	return s
}

// 預備環境的服務：頁面帶登入區塊；直接連服務（本機）時頁面在 /gm/，腳本打的 /gm/v1/ 也要到得了 API。
func TestStagingPageSignsIn(t *testing.T) {
	s, err := newService(t.Context(), slog.Default(), lookupOf(map[string]string{"MR_GM_ENV": "staging"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, hdr, body := do(t, s.handler, http.MethodGet, "/gm/"); !strings.Contains(body, `id="signin"`) || hdr.Get("Content-Security-Policy") != consoleCSP {
		t.Error("預備環境的頁面要有登入區塊與主控台的 CSP")
	}
	if code, _, _ := do(t, s.handler, http.MethodGet, "/gm/static/console.js"); code != http.StatusOK {
		t.Errorf("主控台腳本 %d", code)
	}
	for _, p := range []string{"/v1/info", "/gm/v1/info"} {
		if code, _, body := do(t, s.handler, http.MethodGet, p); code != http.StatusOK || !strings.Contains(body, `"sign_in":false`) {
			t.Errorf("%s：%d %s", p, code, body)
		}
	}
	prod, err := newService(t.Context(), slog.Default(), lookupOf(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, body := do(t, prod.handler, http.MethodGet, "/gm/"); strings.Contains(body, "signin") || strings.Contains(body, "<script") {
		t.Error("正式環境的頁面不該有登入區塊與腳本")
	}
	if code, _, _ := do(t, prod.handler, http.MethodGet, "/gm/v1/info"); code != http.StatusNotFound {
		t.Errorf("正式環境的 /gm/v1/info %d，要 404", code)
	}
}
