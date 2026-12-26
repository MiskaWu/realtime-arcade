package backoffice_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
)

// 驗收 d-cert-expiry CE2：載入了內部連線憑據時，三條健康路徑都帶到期日（UTC 的日期），內文照舊是 ok；
// 只有日期，沒有時刻或其他憑證內容。沒設（沒載入憑據）時不帶這個標頭。
func TestHealthCarriesLinkNotAfter(t *testing.T) {
	s, err := backoffice.NewServer(edgeBase, backoffice.RateConfig{PerMinute: 600, Burst: 600}, nil, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	h := backoffice.EdgeHandler(edgeBase, s)
	paths := []string{"/readyz", "/healthz", "/backoffice/healthz"}
	for _, p := range paths {
		if _, hdr, _ := edgeGet(t, h, p); hdr.Values(backoffice.HeaderLinkNotAfter) != nil {
			t.Errorf("%s：沒載入憑據時不該有 %s，得 %q", p, backoffice.HeaderLinkNotAfter, hdr.Values(backoffice.HeaderLinkNotAfter))
		}
	}

	// 台北時間 2027-01-10 07:30 是 UTC 的 2027-01-09 23:30：日期照 UTC 算，不照時區。
	taipei := time.FixedZone("Asia/Taipei", 8*60*60)
	s.SetLinkNotAfter(time.Date(2027, 1, 10, 7, 30, 0, 0, taipei))
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, p := range paths {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, p, nil))
			if rec.Code != http.StatusOK {
				t.Errorf("%s %s 應該回 200，得 %d", method, p, rec.Code)
			}
			if got := rec.Result().Header.Values(backoffice.HeaderLinkNotAfter); len(got) != 1 || got[0] != "2027-01-09" {
				t.Errorf("%s %s 的 %s 要恰好一個 2027-01-09，得 %q", method, p, backoffice.HeaderLinkNotAfter, got)
			}
			want := "ok\n"
			if method == http.MethodHead {
				want = ""
			}
			if body := rec.Body.String(); body != want {
				t.Errorf("%s %s 的內文要是 %q，得 %q", method, p, want, body)
			}
		}
	}
	if _, hdr, _ := edgeGet(t, h, "/"); hdr.Values(backoffice.HeaderLinkNotAfter) != nil {
		t.Errorf("公開頁本身不帶到期日（只在健康回應），得 %q", hdr.Values(backoffice.HeaderLinkNotAfter))
	}
}

// 驗收 d-cert-expiry CE3：排程腳本讀的標頭就是營運後台送的這個（腳本比對時轉小寫）。改名時兩邊一起改，否則這條紅。
func TestExpiryScriptReadsTheHeaderWeSend(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "svc-cert-expiry.sh"))
	if err != nil {
		t.Fatal(err)
	}
	want := "header=" + strings.ToLower(backoffice.HeaderLinkNotAfter)
	if !strings.Contains(string(b), want) {
		t.Errorf("scripts/svc-cert-expiry.sh 要有一行 %q：它讀的標頭要和營運後台送的一致", want)
	}
}
