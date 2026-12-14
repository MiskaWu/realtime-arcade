package api

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

var (
	drillKey    = strings.Repeat("d", 32)
	oldDrillKey = strings.Repeat("o", 40)
)

func withDrill(c *Config) {
	keys, err := opsmetrics.NewKeys([]byte(drillKey), []byte(oldDrillKey))
	if err != nil {
		panic(err)
	}
	c.Drill = keys
}

// drillLogin 送 POST /v1/auth/drill?<query>，auth 是 Authorization 標頭（空的就不帶）。
func drillLogin(t *testing.T, s *Server, from, auth, query string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/drill?"+query, strings.NewReader(`{"displayName":"bot-7"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	r.RemoteAddr = from + ":1234"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

// 驗收 D5（platform/opsmetrics/SPEC.md §3）：bot 身分只能由演練憑證取得；訪客登入永遠是真人。
// 憑證缺少、錯誤、或伺服器沒開演練登入，回應都和不存在的路徑一樣（404）；失敗計入每個來源每分鐘 10 次的上限。
func TestDrillLogin(t *testing.T) {
	t.Parallel()
	s, _ := newServer(withDrill)
	for _, key := range []string{drillKey, oldDrillKey} {
		w := drillLogin(t, s, "203.0.113.9", "Bearer "+key, "drill_id=d1&bot_cohort=a")
		var resp pb.GuestLoginResponse
		if err := protojson.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != http.StatusOK {
			t.Fatalf("演練登入：%d %v", w.Code, err)
		}
		if got := drill.Of(resp.GetPlayerId()); got != (drill.Tags{Bot: true, Drill: "d1", Cohort: "a"}) {
			t.Fatalf("演練登入的玩家 %q 應該帶 bot、d1、a，得 %+v", resp.GetPlayerId(), got)
		}
		var c session.Claims
		err := s.cfg.Signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c)
		if err != nil || c.Sub != resp.GetPlayerId() || c.Name != "bot-7" || resp.GetDisplayName() != "bot-7" || resp.GetExpiresAt() != c.Exp {
			t.Fatalf("演練登入的憑證 %+v、回應 %v：%v", c, &resp, err)
		}
	}
	var guest pb.GuestLoginResponse
	if err := protojson.Unmarshal(login(t, s, "{}", "203.0.113.9", "").Body.Bytes(), &guest); err != nil || drill.Of(guest.GetPlayerId()).Bot {
		t.Fatalf("訪客登入拿到 bot 身分：%q %v", guest.GetPlayerId(), err)
	}

	missing := do(t, s, http.MethodPost, "/v1/nope", "{}", "203.0.113.51", "").Body.String()
	off, _ := newServer()
	for name, c := range map[string]struct {
		s    *Server
		auth string
	}{
		"沒有憑證":      {s, ""},
		"憑證錯":       {s, "Bearer " + strings.Repeat("x", 32)},
		"不是 Bearer": {s, "Basic " + drillKey},
		"只有 Bearer": {s, "Bearer "},
		"沒開演練登入":    {off, "Bearer " + drillKey},
	} {
		w := drillLogin(t, c.s, "203.0.113.50", c.auth, "drill_id=d1&bot_cohort=a")
		if w.Code != http.StatusNotFound || w.Body.String() != missing {
			t.Errorf("%s：%d %q，要和不存在的路徑一樣（404 %q）", name, w.Code, w.Body.String(), missing)
		}
	}
	for _, q := range []string{"", "drill_id=d1", "bot_cohort=a", "drill_id=D1&bot_cohort=a", "drill_id=d1&bot_cohort=a.b", "drill_id=" + strings.Repeat("a", 41) + "&bot_cohort=a"} {
		if w := drillLogin(t, s, "203.0.113.9", "Bearer "+drillKey, q); w.Code != http.StatusBadRequest {
			t.Errorf("演練編號或族群不合格式（%q）：%d，要 400", q, w.Code)
		}
	}

	// 失敗上限：同一個來源 10 次失敗之後，連正確的憑證也擋；別的來源不受影響。
	s, _ = newServer(withDrill)
	for i := range drillFailsPerMin {
		if w := drillLogin(t, s, "203.0.113.77", "Bearer wrong", "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
			t.Fatalf("第 %d 次失敗：%d", i+1, w.Code)
		}
	}
	// 到了上限的回應也和不存在的路徑相同（404、同一個本文、沒有 Retry-After）：回 429 就等於告訴對方這個路徑存在。
	for _, auth := range []string{"Bearer " + drillKey, "Bearer wrong", ""} {
		w := drillLogin(t, s, "203.0.113.77", auth, "drill_id=d1&bot_cohort=a")
		if w.Code != http.StatusNotFound || w.Body.String() != missing || w.Header().Get("Retry-After") != "" {
			t.Fatalf("失敗 10 次之後（%q）應該和不存在的路徑一樣回 404，得 %d、Retry-After %q", auth, w.Code, w.Header().Get("Retry-After"))
		}
	}
	// 來源照 platform/sourcelimit 歸類：同一個 /64 換位址不會多拿額度。
	for _, from := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2"} {
		for range drillFailsPerMin / 2 {
			drillLogin(t, s, from, "Bearer wrong", "drill_id=d1&bot_cohort=a")
		}
	}
	if w := drillLogin(t, s, "2001:db8:1:2::3", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
		t.Fatalf("同一個 /64 合計失敗 10 次之後要擋，得 %d", w.Code)
	}
	if w := drillLogin(t, s, "203.0.113.78", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
		t.Fatalf("別的來源不受影響，得 %d", w.Code)
	}
	// 成功不計入失敗：同一個來源（一台機器開很多 bot）成功很多次都不會被擋；訪客登入的上限也不算演練登入。
	for i := range 30 {
		if w := drillLogin(t, s, "203.0.113.79", "Bearer "+drillKey, "drill_id=d2&bot_cohort=b"); w.Code != http.StatusOK {
			t.Fatalf("第 %d 次成功的登入不該被擋，得 %d", i+1, w.Code)
		}
	}
}

// 失敗計數的表有筆數上限：換很多來源灌不爆記憶體。表滿時擠掉最接近回滿的來源，被擋的來源不會因為別人灌表而解封。
func TestDrillFailsBounded(t *testing.T) {
	t.Parallel()
	f := newFailures(drillFailsPerMin, time.Minute, 4)
	now := time.Unix(1_000_000, 0)
	blocked := netip.MustParseAddr("198.51.100.1")
	for range drillFailsPerMin {
		f.fail(blocked, now)
	}
	if !f.exhausted(blocked, now) {
		t.Fatal("失敗 10 次要擋")
	}
	for i := range 100 {
		f.fail(netip.AddrFrom4([4]byte{10, 0, byte(i / 256), byte(i)}), now.Add(time.Second))
		if n := f.len(); n > 4 {
			t.Fatalf("表有 %d 筆，上限 4", n)
		}
	}
	if !f.exhausted(blocked, now.Add(time.Second)) {
		t.Fatal("別的來源灌滿表之後，被擋的來源解封了")
	}
	if f.exhausted(blocked, now.Add(time.Minute)) {
		t.Fatal("一分鐘後應該回滿")
	}
	if f.exhausted(netip.MustParseAddr("198.51.100.2"), now) {
		t.Fatal("沒失敗過的來源不擋")
	}
}
