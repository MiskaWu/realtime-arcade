package server

import (
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

// 每個環境的頁面都一樣：示範身分入口、收在後面的「帳號＋金鑰」登入、登入後的工作台與主控台腳本。

// 帳號＋金鑰的登入表單：兩欄、送出交給腳本。沒有腳本時表單送不出去（method=post 加 CSP 的 form-action 'none'），
// 金鑰不會因為退回瀏覽器預設的 GET 送出而進到網址與日誌。
func TestConsolePageHasSignInForm(t *testing.T) {
	code, hdr, body := do(t, testHandler(t), http.MethodGet, "/gm/")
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
	if got := hdr.Get("Content-Security-Policy"); got != csp {
		t.Errorf("CSP 是 %q", got)
	}
}

// 頁面的 CSP：腳本與連線只准同源，其餘全關；不准內嵌腳本與 eval。
func TestConsoleCSP(t *testing.T) {
	dirs := map[string]string{}
	for d := range strings.SplitSeq(csp, ";") {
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

// 主控台腳本照樣帶安全標頭。
func TestConsoleScriptServed(t *testing.T) {
	code, hdr, body := do(t, testHandler(t), http.MethodGet, "/gm/static/console.js")
	if code != http.StatusOK || hdr.Get("Content-Type") != "text/javascript; charset=utf-8" || body != string(consoleJS) || len(consoleJS) == 0 {
		t.Errorf("主控台腳本 %d %q（%d 位元組）", code, hdr.Get("Content-Type"), len(body))
	}
	if hdr.Get("Content-Security-Policy") != csp || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("腳本少了安全標頭：%v", hdr)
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
	_, _, body := do(t, testHandler(t), http.MethodGet, "/gm/")
	for _, want := range []string{
		`<div class="bench" id="bench" hidden>`,
		`<nav class="side" aria-label="功能">`,
		`data-view="player"`, `data-view="matches"`, `data-view="requests"`, `data-view="audit"`,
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
		`<form id="match-search" class="lookup" role="search" method="post" novalidate>`,
		`<input id="m-reason" name="reason" type="text" maxlength="166" autocomplete="off" required`,
		`<template id="tpl-match">`, `<template id="tpl-shot">`,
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
	_, _, body := do(t, testHandler(t), http.MethodGet, "/gm/")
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

// 角色、動作、結果、申請事件、拒絕原因、申請狀態的名稱由伺服器的對照表給腳本（data-* 屬性），腳本裡不另抄一份：
// 腳本可以拿代碼做判斷，但不能有以代碼為鍵的名稱表。
func TestConsoleLabelsComeFromServer(t *testing.T) {
	_, _, body := do(t, testHandler(t), http.MethodGet, "/gm/")
	codes := make([]string, 0, len(gm.Codes()))
	for _, c := range gm.Codes() {
		codes = append(codes, string(c))
	}
	lists := map[string][]string{
		"data-roles":      rolesOf(),
		"data-role-notes": rolesOf(),
		"data-actions":    actionsOf(),
		"data-outcomes":   {"done", "pending", "refused", "applying"},
		"data-events":     {"approving", "approved", "rejected", "failed", "expired"},
		"data-codes":      codes,
		"data-states":     {"pending", "approving", "approved", "rejected", "failed", "expired"},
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

// actionsOf 是稽核紀錄會出現的動作：權限表上的，加上登入。
func actionsOf() []string {
	s := make([]string, 0, len(gm.Actions())+1)
	for _, a := range append(gm.Actions(), gm.ActionSignIn) {
		s = append(s, string(a))
	}
	return s
}

// 示範身分入口在登入頁最上面（驗收 D1）：先是示範身分的區塊與一句說明，帳號＋金鑰收在後面的次要位置（沒有正式帳號的環境由腳本藏起來）；
// 每個角色能做什麼一句由伺服器給（data-role-notes，TestConsoleLabelsComeFromServer 逐一核對），按鈕由腳本照示範身分清單複製樣板。
// 登入後頂列有換身分的位置（驗收 D2）。
func TestConsoleDemoEntry(t *testing.T) {
	_, _, body := do(t, testHandler(t), http.MethodGet, "/gm/")
	at := -1
	for _, p := range []string{`<section id="demo-entry" aria-labelledby="demo-title">`, `<details class="more" id="signin-more" hidden>`, `<form id="signin"`} {
		i := strings.Index(body, p)
		if i < at {
			t.Errorf("%s 要在前一段之後（示範身分在前、帳號＋金鑰在後）", p)
		}
		at = i
	}
	for _, want := range []string{
		`<h2 id="demo-title">用示範身分進入</h2>`,
		"示範身分做的事都標成示範，不能動已接上遊戲的真帳",
		`<div class="personas" id="personas"></div>`,
		`<template id="tpl-persona">`,
		`<summary>用帳號與金鑰登入</summary>`,
		`<div class="switch" id="switch" hidden>`,
		`<template id="tpl-switch">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("頁面少了 %s", want)
		}
	}
	js := string(consoleJS)
	for _, want := range []string{`call("GET", "demo/personas", "")`, `call("POST", "demo/sessions", "", { persona: `, `call("DELETE", "session", `} {
		if !strings.Contains(js, want) {
			t.Errorf("腳本少了 %s", want)
		}
	}
}

// 每個環境起的都是 GM 服務：頁面、主控台腳本與 API 在同一個埠；直接連服務（本機）時頁面在 /gm/，腳本打的 /gm/v1/ 也要到得了 API。
func TestPageReachesAPI(t *testing.T) {
	for _, kv := range []map[string]string{{"MR_STAGE": "next", "MR_GM_MODE": "both"}, {"MR_GM_MODE": "both"}} {
		s, err := newService(t.Context(), slog.Default(), GM(), lookupOf(kv))
		if err != nil {
			t.Fatal(err)
		}
		if _, hdr, body := do(t, s.handler, http.MethodGet, "/gm/"); !strings.Contains(body, `id="demo-entry"`) || hdr.Get("Content-Security-Policy") != csp {
			t.Errorf("%v：頁面要有示範身分入口與主控台的 CSP", kv)
		}
		if code, _, _ := do(t, s.handler, http.MethodGet, "/gm/static/console.js"); code != http.StatusOK {
			t.Errorf("%v：主控台腳本 %d", kv, code)
		}
		for _, p := range []string{"/v1/info", "/gm/v1/info", "/gm/v1/demo/personas"} {
			if code, _, body := do(t, s.handler, http.MethodGet, p); code != http.StatusOK {
				t.Errorf("%v %s：%d %s", kv, p, code, body)
			}
		}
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

// 頁首的環境標示（介面審查擋交付後補，驗收 D9）：正式站寫明是示範站、不會動到玩家帳，預備站寫「預備環境」；
// 由伺服器照環境寫進頁首，腳本沒跑也看得到。登入頁提醒不要填真實個資（驗收 D10）。
func TestConsoleEnvBanner(t *testing.T) {
	const prod, next = "示範站：資料是示範用，不會動到玩家帳", "預備環境"
	for _, c := range []struct {
		kv        map[string]string
		want, not string
	}{
		{map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both"}, next, prod},
		{map[string]string{"MR_GM_MODE": "both"}, prod, next},
		{map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "both"}, prod, next},
	} {
		s, err := newService(t.Context(), slog.Default(), GM(), lookupOf(c.kv))
		if err != nil {
			t.Fatal(err)
		}
		_, _, body := do(t, s.handler, http.MethodGet, "/gm/")
		top := body[:max(strings.Index(body, `<div class="stage" id="intro">`), 0)]
		if !strings.Contains(top, `<p class="env" id="env">`+c.want+`</p>`) {
			t.Errorf("%v：頁首要寫「%s」", c.kv, c.want)
		}
		if strings.Contains(body, c.not) {
			t.Errorf("%v：頁面不該出現另一個環境的「%s」", c.kv, c.not)
		}
		if !strings.Contains(body, "這是共用示範資料，請不要填真實個資") {
			t.Errorf("%v：登入頁要提醒不要填真實個資", c.kv)
		}
	}
	if _, err := renderPage("staging", api.ModeBoth); !errors.Is(err, errNoEnvLabel) {
		t.Errorf("沒有標示的環境：要 errNoEnvLabel，得到 %v", err)
	}
}
