package backoffice_test

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 頁首與空狀態的兩張插圖（驗收 BO15）。
var illustrations = map[string]string{".hero": "office-header.webp", ".empty-art": "office-empty.webp"}

func artServer(t *testing.T) *backoffice.Server {
	t.Helper()
	s, err := backoffice.NewServer("/ops/", backoffice.RateConfig{PerMinute: 600, Burst: 600}, nil, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func get(t *testing.T, s *backoffice.Server, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	return rec
}

// 插圖由公開頁自己送：同源才過得了 CSP 的 img-src 'self'，edge 也不用另外放檔。
// 檔案是平台 ui-kit 那兩張的複本（Go 的嵌入讀不到套件目錄外），一個位元組都不能差：
// 素材只由 art/tools/platformart.py build 產生到 platform/web/ui-kit/assets/，改了要重新複製到 static/。
func TestIllustrationsServedFromUIKit(t *testing.T) {
	s := artServer(t)
	uikit := os.DirFS("../web/ui-kit/assets")
	for _, name := range illustrations {
		want, err := fs.ReadFile(uikit, name)
		if err != nil {
			t.Fatalf("讀 ui-kit 的 %s: %v", name, err)
		}
		rec := get(t, s, "/ops/static/"+name)
		if rec.Code != http.StatusOK {
			t.Errorf("%s 應該是 200，得到 %d", name, rec.Code)
			continue
		}
		for k, v := range map[string]string{"Content-Type": "image/webp", "X-Content-Type-Options": "nosniff"} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s 的 %s 應該是 %q，得到 %q", name, k, v, got)
			}
		}
		if got := rec.Header().Get("Cache-Control"); !strings.HasPrefix(got, "public, max-age=") {
			t.Errorf("%s 應該可以快取，Cache-Control 得到 %q", name, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), want) {
			t.Errorf("%s 跟 ui-kit 那份不同（%d 對 %d 位元組）：從 platform/web/ui-kit/assets/ 重新複製到 static/", name, rec.Body.Len(), len(want))
		}
	}
	if rec := get(t, s, "/ops/static/office-missing.webp"); rec.Code != http.StatusNotFound {
		t.Errorf("沒有的圖應該是 404，得到 %d", rec.Code)
	}
}

// 樣式表引用的每一張圖都要送得出來；頁首與空狀態的位置用的就是那兩張插圖。
func TestStyleIllustrations(t *testing.T) {
	raw, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	s := artServer(t)
	urls := regexp.MustCompile(`url\(\s*['"]?([^'")\s]+)['"]?\s*\)`).FindAllStringSubmatch(css, -1)
	for _, m := range urls {
		if rec := get(t, s, "/ops/static/"+m[1]); rec.Code != http.StatusOK {
			t.Errorf("樣式表引用的 %s 送不出來（%d）", m[1], rec.Code)
		}
	}
	for sel, img := range illustrations {
		rule := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(sel) + ` \{([^}]*)\}`).FindStringSubmatch(css)
		if rule == nil {
			t.Errorf("樣式表找不到 %s 的規則", sel)
			continue
		}
		if !strings.Contains(rule[1], "url("+img+")") {
			t.Errorf("%s 應該用 %s 當背景，規則是：%s", sel, img, rule[1])
		}
	}
}
