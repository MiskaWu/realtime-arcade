package backoffice_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 部署的接法（協調線 2026-12-10）：edge 把 /backoffice 前綴剝掉再轉給服務，健康檢查打根路徑的 /readyz。
// EdgeHandler 把前綴補回去交給公開頁，頁面裡的連結才會帶著 /backoffice/。

const edgeBase = "/backoffice/"

func edgeHandler(t *testing.T) http.Handler {
	t.Helper()
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000))
	s, err := backoffice.NewServer(edgeBase, backoffice.RateConfig{PerMinute: 600, Burst: 600}, nil, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	s.SetView(h.buildDemo())
	return backoffice.EdgeHandler(edgeBase, s)
}

func edgeGet(t *testing.T, h http.Handler, target string) (int, http.Header, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, rec.Result().Header, string(body)
}

func TestEdgeHealthAtRoot(t *testing.T) {
	h := edgeHandler(t)
	for _, p := range []string{"/readyz", "/healthz"} {
		if code, _, _ := edgeGet(t, h, p); code != http.StatusOK {
			t.Errorf("%s 應該回 200，得到 %d", p, code)
		}
	}
}

// 剝過前綴（edge 轉來的）與沒剝的（直接連服務）都拿得到頁面與樣式表，頁面裡的連結帶 /backoffice/。
func TestEdgeServesPageWithAndWithoutPrefix(t *testing.T) {
	h := edgeHandler(t)
	for _, p := range []string{"/", "/backoffice/", "/?range=7d", "/backoffice/?range=7d"} {
		code, hdr, body := edgeGet(t, h, p)
		if code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
			t.Errorf("%s 應該回頁面，得到 %d %s", p, code, hdr.Get("Content-Type"))
			continue
		}
		mustContain(t, body, `href="/backoffice/static/style.css"`, `href="/backoffice/?range=all"`)
	}
	if _, _, body := edgeGet(t, h, "/?range=7d"); !strings.Contains(body, `href="/backoffice/?range=7d" aria-current="page"`) {
		t.Error("剝過前綴的查詢字串要照樣交給頁面")
	}
	for _, p := range []string{"/static/style.css", "/backoffice/static/style.css"} {
		if code, hdr, _ := edgeGet(t, h, p); code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/css") {
			t.Errorf("%s 應該回樣式表，得到 %d %s", p, code, hdr.Get("Content-Type"))
		}
	}
	if code, _, _ := edgeGet(t, h, "/nope"); code != http.StatusNotFound {
		t.Errorf("不存在的路徑應該回 404，得到 %d", code)
	}
}
