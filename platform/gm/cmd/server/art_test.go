package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

// 頁首插圖由頁面自己送（同源）：CSP 只多放行 img-src 'self'，edge 不用另外放檔。
// 檔案是平台 ui-kit 那張的複本（Go 的嵌入讀不到套件目錄外），一個位元組都不能差：
// 素材只由 art/tools/platformart.py build 產生到 platform/web/ui-kit/assets/，改了要重新複製到 static/。
func TestHeaderIllustrationServedFromUIKit(t *testing.T) {
	h, _ := testHandler(t)
	want, err := fs.ReadFile(os.DirFS("../../../web/ui-kit/assets"), "office-header.webp")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/static/office-header.webp", "/gm/static/office-header.webp"} {
		code, hdr, body := do(t, h, http.MethodGet, p)
		if code != http.StatusOK || hdr.Get("Content-Type") != "image/webp" {
			t.Errorf("%s 應該回 200 image/webp，得到 %d %q", p, code, hdr.Get("Content-Type"))
			continue
		}
		if !bytes.Equal([]byte(body), want) {
			t.Errorf("%s 跟 ui-kit 那份不同（%d 對 %d 位元組）：從 platform/web/ui-kit/assets/ 重新複製到 static/", p, len(body), len(want))
		}
	}
	if code, _, _ := do(t, h, http.MethodGet, "/gm/static/office-empty.webp"); code != http.StatusNotFound {
		t.Errorf("沒登記的圖應該是 404，得到 %d", code)
	}
	if !strings.Contains(csp, "img-src 'self';") || strings.Count(csp, "img-src") != 1 {
		t.Errorf("CSP 只該多放行同源的圖：%q", csp)
	}
}

// 樣式表引用的每一張圖都送得出來；頁首插圖的位置用的就是平台的頁首圖。
func TestStyleIllustration(t *testing.T) {
	h, _ := testHandler(t)
	css := string(styleCSS)
	for _, m := range regexp.MustCompile(`url\(\s*['"]?([^'")\s]+)['"]?\s*\)`).FindAllStringSubmatch(css, -1) {
		if code, _, _ := do(t, h, http.MethodGet, "/gm/static/"+m[1]); code != http.StatusOK {
			t.Errorf("樣式表引用的 %s 送不出來（%d）", m[1], code)
		}
	}
	rule := regexp.MustCompile(`(?m)^\.hero \{([^}]*)\}`).FindStringSubmatch(css)
	if rule == nil || !strings.Contains(rule[1], "url(office-header.webp)") {
		t.Errorf(".hero 應該用 office-header.webp 當背景，規則是：%v", rule)
	}
	_, _, body := do(t, h, http.MethodGet, "/gm/")
	if !strings.Contains(body, `<div class="hero" aria-hidden="true"></div>`) {
		t.Error("頁首插圖的位置要讀屏略過")
	}
}

// 和營運後台同一套外框：:root 裡的符記值與平台符記檔一致，:root 以外不寫死顏色。
func TestStyleUsesPlatformTokens(t *testing.T) {
	raw, err := os.ReadFile("../../../../art/styles/platform/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	var tokens map[string]any
	if err := json.Unmarshal(raw, &tokens); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				walk(prefix+"-"+k, vv)
			}
		case string:
			want[prefix] = x
		case float64:
			want[prefix] = fmt.Sprint(x)
		}
	}
	for _, group := range []string{"color", "space", "radius", "font"} {
		walk("--"+group, tokens[group])
	}
	css := string(styleCSS)
	root := css
	if i := strings.Index(css, "}"); i >= 0 {
		root = css[:i]
	}
	used := 0
	for name, val := range want {
		if strings.HasPrefix(name, "--font-family") {
			continue
		}
		m := regexp.MustCompile(regexp.QuoteMeta(name) + `:\s*([^;]+);`).FindStringSubmatch(root)
		if m == nil {
			continue
		}
		used++
		got := strings.TrimSpace(m[1])
		if strings.HasPrefix(val, "#") && !strings.EqualFold(got, val) || !strings.HasPrefix(val, "#") && got != val+"px" && got != val {
			t.Errorf("%s 應該是 %s，得到 %s", name, val, got)
		}
	}
	if used < 15 {
		t.Errorf(":root 只用了 %d 個符記", used)
	}
	if m := regexp.MustCompile(`#[0-9A-Fa-f]{3,8}\b|rgba?\(`).FindString(css[len(root):]); m != "" {
		t.Errorf(":root 以外不應該寫死顏色，找到 %q", m)
	}
}
