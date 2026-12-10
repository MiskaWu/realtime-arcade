package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 部署的接法照營運後台（#160）：edge 把 /gm 前綴剝掉再轉進來，健康檢查打根路徑的 /readyz、/healthz。

func testHandler(t *testing.T) (http.Handler, *demoView) {
	t.Helper()
	v, err := seedDemo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p, err := renderPage(v)
	if err != nil {
		t.Fatal(err)
	}
	return newHandler(p), v
}

func do(t *testing.T, h http.Handler, method, target string) (int, http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, rec.Result().Header, string(body)
}

func TestHealthAtRoot(t *testing.T) {
	h, _ := testHandler(t)
	for _, p := range []string{"/readyz", "/healthz", "/gm/readyz", "/gm/healthz"} {
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			if code, _, _ := do(t, h, m, p); code != http.StatusOK {
				t.Errorf("%s %s 應該回 200，得到 %d", m, p, code)
			}
		}
	}
}

// 剝過前綴（edge 轉來的）與沒剝的（直接連服務）都拿得到頁面與樣式表，頁面裡的連結帶 /gm/。
func TestPageWithAndWithoutPrefix(t *testing.T) {
	h, _ := testHandler(t)
	for _, p := range []string{"/", "/gm/", "/?x=1", "/gm/?x=1"} {
		code, hdr, body := do(t, h, http.MethodGet, p)
		if code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
			t.Errorf("%s 應該回頁面，得到 %d %s", p, code, hdr.Get("Content-Type"))
			continue
		}
		if !strings.Contains(body, `href="/gm/static/style.css"`) {
			t.Errorf("%s 的頁面沒有連到 /gm/static/style.css", p)
		}
	}
	for _, p := range []string{"/static/style.css", "/gm/static/style.css"} {
		if code, hdr, _ := do(t, h, http.MethodGet, p); code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/css") {
			t.Errorf("%s 應該回樣式表，得到 %d %s", p, code, hdr.Get("Content-Type"))
		}
	}
	if code, hdr, _ := do(t, h, http.MethodGet, "/gm"); code != http.StatusPermanentRedirect || hdr.Get("Location") != "/gm/" {
		t.Errorf("/gm 應該轉到 /gm/，得到 %d %q", code, hdr.Get("Location"))
	}
}

// 頁首標示範資料；權限表的 36 格每一格都和 platform/gm 的權限表（gm.Allowed）一致。
func TestPageShowsPermissionTableAndDemoLabel(t *testing.T) {
	h, _ := testHandler(t)
	_, _, body := do(t, h, http.MethodGet, "/gm/")
	for _, s := range []string{`<span class="badge">示範資料</span>`, "權限表", "稽核紀錄"} {
		if !strings.Contains(body, s) {
			t.Errorf("頁面少了 %q", s)
		}
	}
	for _, a := range gm.Actions() {
		for _, r := range gm.Roles() {
			want := fmt.Sprintf(`data-cell="%s/%s">拒絕<`, r, a)
			if gm.Allowed([]gm.Role{r}, a) {
				want = fmt.Sprintf(`data-cell="%s/%s">允許<`, r, a)
			}
			if !strings.Contains(body, want) {
				t.Errorf("權限表 %s 對 %s 應該是 %q", r, a, want)
			}
		}
	}
}

// 每個動作與角色都有中文名稱：權限表加了新的動作或角色，這裡會先紅。
func TestEveryActionAndRoleHasLabel(t *testing.T) {
	for _, a := range gm.Actions() {
		if actionLabels[a].name == "" || actionLabels[a].desc == "" {
			t.Errorf("動作 %s 沒有名稱或說明", a)
		}
	}
	for _, r := range gm.Roles() {
		if roleLabels[r] == "" {
			t.Errorf("角色 %s 沒有名稱", r)
		}
	}
}

// 示範稽核紀錄是服務真的寫出來的：鏈驗得過、每一筆都在頁面上；鏈被改過時頁面寫驗證失敗，不是寫死的「通過」。
func TestPageShowsDemoAuditChain(t *testing.T) {
	h, v := testHandler(t)
	if err := gm.VerifyChain(v.records); err != nil {
		t.Fatalf("示範紀錄的鏈驗不過：%v", err)
	}
	if len(v.records) < 8 {
		t.Fatalf("示範紀錄只有 %d 筆", len(v.records))
	}
	outcomes := map[gm.Outcome]bool{}
	for _, r := range v.records {
		outcomes[r.Outcome] = true
	}
	for _, o := range []gm.Outcome{gm.OutcomeDone, gm.OutcomePending, gm.OutcomeRefused, gm.OutcomeApplying} {
		if !outcomes[o] {
			t.Errorf("示範紀錄裡沒有結果 %s 的例子", o)
		}
	}
	_, _, body := do(t, h, http.MethodGet, "/gm/")
	if !strings.Contains(body, "雜湊鏈驗證通過") {
		t.Error("頁面沒有寫鏈驗證通過")
	}
	// 決定申請的紀錄照事件寫結果：駁回寫「已駁回」，不能寫成像調整生效的「生效」。
	// 同一道指令的意圖與結果互相標出來，不然讀起來像記了兩次帳。
	for _, s := range []string{">已駁回<", ">核准，已記帳（接續第 6 筆）<", ">被拒：沒有權限<", ">記帳中，結果在第 2 筆<", ">生效（接續第 1 筆）<", ">被拒：玩家積分不夠扣（接續第 10 筆）<"} {
		if !strings.Contains(body, s) {
			t.Errorf("頁面少了結果 %q", s)
		}
	}
	for _, r := range v.records {
		if !strings.Contains(body, r.Hash[:12]) {
			t.Errorf("第 %d 筆的雜湊不在頁面上", r.Seq)
		}
	}

	bad := *v
	bad.records = append([]gm.Record(nil), v.records...)
	bad.records[2].Input.Amount++
	p, err := renderPage(&bad)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(p.html); strings.Contains(s, "雜湊鏈驗證通過") || !strings.Contains(s, "雜湊鏈驗證失敗") {
		t.Error("改過的鏈應該顯示驗證失敗")
	}
}

func TestUnknownPathIs404(t *testing.T) {
	h, _ := testHandler(t)
	for _, p := range []string{"/nope", "/gm/nope", "/gm/static/nope.css", "/gm/static/", "/gmx"} {
		if code, _, _ := do(t, h, http.MethodGet, p); code != http.StatusNotFound {
			t.Errorf("%s 應該回 404，得到 %d", p, code)
		}
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h, _ := testHandler(t)
	for _, p := range []string{"/", "/gm/", "/readyz", "/gm/static/style.css", "/nope"} {
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
			code, hdr, _ := do(t, h, m, p)
			if code != http.StatusMethodNotAllowed || hdr.Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s 應該回 405 並帶 Allow，得到 %d %q", m, p, code, hdr.Get("Allow"))
			}
		}
	}
}

// 回應帶安全標頭：不准腳本、外部資源、被別的網站嵌進框架。
func TestSecurityHeaders(t *testing.T) {
	h, _ := testHandler(t)
	for _, p := range []string{"/gm/", "/gm/static/style.css", "/readyz", "/nope"} {
		_, hdr, _ := do(t, h, http.MethodGet, p)
		if got := hdr.Get("Content-Security-Policy"); got != csp {
			t.Errorf("%s 的 CSP 是 %q", p, got)
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s 少了安全標頭：%v", p, hdr)
		}
	}
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Errorf("CSP 不該放行任何腳本：%q", csp)
	}
	_, _, body := do(t, h, http.MethodGet, "/gm/")
	if strings.Contains(body, "<script") || strings.Contains(body, "<form") || strings.Contains(body, " style=") {
		t.Error("頁面不該有腳本、表單或內嵌樣式")
	}
}

func TestListenAddr(t *testing.T) {
	if got := listenAddr(func(string) string { return "" }); got != "127.0.0.1:8080" {
		t.Errorf("沒設 MR_ADDR 應該只聽本機，得到 %q", got)
	}
	env := map[string]string{"MR_ADDR": "0.0.0.0:8080"}
	if got := listenAddr(func(k string) string { return env[k] }); got != "0.0.0.0:8080" {
		t.Errorf("MR_ADDR 沒有照用，得到 %q", got)
	}
}
