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

// 登入後的工作台（驗收 g-gm-console-ops O1–O3）：左側導覽三項、待決筆數掛在導覽上；查玩家的表單；
// 調整積分是右側的強制回應對話框，動作列在本體之後（固定在底部），次要在左、主要在右；重複的列用 template 複製。
func TestConsoleWorkbench(t *testing.T) {
	_, _, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	for _, want := range []string{
		`<div class="bench" id="bench" hidden>`,
		`<nav class="side" aria-label="功能">`,
		`data-view="player"`, `data-view="requests"`, `data-view="audit"`,
		`<span class="count" id="open-count">`,
		`<form id="search" class="search" role="search" method="post" novalidate>`,
		`<input id="player-id" name="player" type="text"`,
		`<select id="game" name="game">`,
		`<button type="button" class="btn primary" id="open-adjust" aria-haspopup="dialog">調整積分</button>`,
		`<dialog class="drawer" id="drawer" aria-labelledby="drawer-title">`,
		`<form id="adjust" method="post" novalidate>`,
		`<input type="radio" name="dir" value="credit" checked>`,
		`<input type="radio" name="dir" value="debit">`,
		`<input id="amount" name="amount" type="text" inputmode="numeric"`,
		`<input id="reason" name="reason" type="text" maxlength="166"`,
		`<template id="tpl-adj">`, `<template id="tpl-req">`, `<template id="tpl-done">`, `<template id="tpl-audit">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("工作台少了 %s", want)
		}
	}
	order := func(where string, parts ...string) {
		t.Helper()
		at := -1
		for _, p := range parts {
			i := strings.Index(where, p)
			if i < 0 || i < at {
				t.Errorf("%q 要依序出現：%v", p, parts)
				return
			}
			at = i
		}
	}
	order(between(t, body, `<dialog`, `</dialog>`), `class="drawer-body"`, `class="drawer-foot actions"`,
		`class="btn secondary" id="adjust-cancel"`, `class="btn primary" id="adjust-submit"`)
	order(between(t, body, `<template id="tpl-req">`, `</template>`),
		`data-act="ask-reject"`, `data-act="ask-approve"`, `data-act="cancel"`, `data-act="confirm"`)
}

// 介面審查（#263）不擋交付的四條：扣回選中時有勾號與警示色、「確定駁回」和核准不同樣式、
// 一次只確認一筆（其他卡片的按鈕收起來並寫明）。對比由截圖腳本量。
func TestConsoleDecisionCues(t *testing.T) {
	_, _, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	req := between(t, body, `<template id="tpl-req">`, `</template>`)
	if !strings.Contains(req, `<p class="req-note" data-f="wait" hidden>`) {
		t.Error("申請卡片少了「先完成另一筆」的說明")
	}
	css := string(styleCSS)
	for _, want := range []string{
		`.seg input:checked + span::before`,
		`.seg input[value="debit"]:checked + span`,
		`.btn.danger`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("樣式表少了 %s", want)
		}
	}
	js := string(consoleJS)
	for _, want := range []string{`go.classList.toggle("danger", `, `const syncLocks = `} {
		if !strings.Contains(js, want) {
			t.Errorf("腳本少了 %s", want)
		}
	}
}

// between 是 s 裡從 start 到其後第一個 end 的一段；找不到時記一個錯誤、回空字串。
func between(t *testing.T, s, start, end string) string {
	t.Helper()
	_, rest, ok := strings.Cut(s, start)
	if !ok {
		t.Errorf("找不到 %s", start)
		return ""
	}
	part, _, ok := strings.Cut(rest, end)
	if !ok {
		t.Errorf("%s 之後找不到 %s", start, end)
	}
	return part
}

// 主控台的頁面接的是這個環境的服務：示範的權限表與示範稽核紀錄只留在正式環境的唯讀示範頁。
func TestConsoleHasNoDemoData(t *testing.T) {
	_, _, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	for _, bad := range []string{`class="perm"`, "示範資料", "雜湊鏈"} {
		if strings.Contains(body, bad) {
			t.Errorf("主控台的頁面不該有示範資料：找到 %s", bad)
		}
	}
}

// 角色、動作、結果、申請事件、拒絕原因、申請狀態的名稱由伺服器的對照表給腳本（data-* 屬性），腳本裡不另抄一份：
// 腳本可以拿代碼做判斷，但不能有以代碼為鍵的名稱表。
func TestConsoleLabelsComeFromServer(t *testing.T) {
	_, _, body := do(t, consoleHandler(t), http.MethodGet, "/gm/")
	codes := make([]string, 0, len(gm.Codes()))
	for _, c := range gm.Codes() {
		codes = append(codes, string(c))
	}
	lists := map[string][]string{
		"data-roles":    rolesOf(),
		"data-actions":  actionsOf(),
		"data-outcomes": {"done", "pending", "refused", "applying"},
		"data-events":   {"approving", "approved", "rejected", "failed", "expired"},
		"data-codes":    codes,
		"data-states":   {"pending", "approving", "approved", "rejected", "failed", "expired"},
	}
	for attr, keys := range lists {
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
	for _, keys := range lists {
		for _, code := range keys {
			if regexp.MustCompile(`[{,]\s*["']?` + regexp.QuoteMeta(code) + `["']?\s*:`).MatchString(string(consoleJS)) {
				t.Errorf("腳本裡有以 %s 為鍵的名稱表", code)
			}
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
	s, err := newService(t.Context(), slog.Default(), lookupOf(map[string]string{"MR_STAGE": "next"}))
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

// 樣式名只從腳本裡寫死的字串來，伺服器給的值（結果、狀態、代碼）與任何變數都不當樣式名：
// 樣式名只有一個名稱空間，「done」曾同時是稽核紀錄的結果與「已處理」清單的版面樣式，
// 生效的那幾格內距被清掉、和別格錯開。結果的顏色掛在 data-outcome 屬性上，版面樣式怎麼取名都撞不到。
// 只列「哪些變數不能用」擋不住下一個變數名，所以改成只准字串常數（審查 #263 的建議）。
func TestClassNamesAreConstants(t *testing.T) {
	js := string(consoleJS)
	literal := regexp.MustCompile(`^"[a-z][a-z -]*"$`)
	calls := regexp.MustCompile(`classList\.(?:add|remove|toggle)\(\s*([^,)]+)`).FindAllStringSubmatch(js, -1)
	if len(calls) == 0 {
		t.Fatal("腳本裡找不到 classList 的呼叫，檢查本身可能壞了")
	}
	for _, m := range calls {
		if !literal.MatchString(strings.TrimSpace(m[1])) {
			t.Errorf("classList 的樣式名不是字串常數：%s", m[0])
		}
	}
	pick := regexp.MustCompile(`^[^"?:]+\?\s*("[a-z][a-z -]*")\s*:\s*("[a-z][a-z -]*")$`)
	for _, m := range regexp.MustCompile(`\.className\s*=\s*([^;\n]+);`).FindAllStringSubmatch(js, -1) {
		rhs := strings.TrimSpace(m[1])
		if !literal.MatchString(rhs) && !pick.MatchString(rhs) {
			t.Errorf("className 不是字串常數或兩個常數二選一：%s", m[0])
		}
	}
	for _, bad := range []string{`setAttribute("class"`, `classList.value`, `classList.replace(`} {
		if strings.Contains(js, bad) {
			t.Errorf("腳本用 %s 設樣式名，檢查看不到", bad)
		}
	}
	css := string(styleCSS)
	for _, o := range []string{"done", "pending", "refused", "applying"} {
		if !strings.Contains(css, `.out[data-outcome="`+o+`"]`) {
			t.Errorf("樣式表沒有用屬性替結果 %s 著色", o)
		}
		if regexp.MustCompile(`\.out\.` + o + `\b`).MatchString(css) {
			t.Errorf("樣式表還在用樣式名 .out.%s 著色", o)
		}
	}
}
