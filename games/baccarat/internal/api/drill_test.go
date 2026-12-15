package api

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

var (
	drillKey    = strings.Repeat("d", 32)
	oldDrillKey = strings.Repeat("o", 40)
)

// drillTable 是測試用的演練桌：回 299，分得出請求有沒有走到它。
var drillTable = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(299) })

// withDrill 開演練登入：演練憑證（目前與上一把）與演練桌。
func withDrill(c *Config) {
	withDrillKeys(c)
	c.DrillWS = drillTable
}

// withDrillKeys 只給演練憑證、沒有演練桌。
func withDrillKeys(c *Config) {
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
		if resp.GetWsUrl() != "v1/ws/drill" {
			t.Fatalf("演練登入的 ws_url 要是演練桌 v1/ws/drill，得 %q", resp.GetWsUrl())
		}
		var c session.Claims
		err := s.cfg.Signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c)
		if err != nil || c.Sub != resp.GetPlayerId() || c.Name != "bot-7" || resp.GetDisplayName() != "bot-7" || resp.GetExpiresAt() != c.Exp {
			t.Fatalf("演練登入的憑證 %+v、回應 %v：%v", c, &resp, err)
		}
	}
	var guest pb.GuestLoginResponse
	if err := protojson.Unmarshal(login(t, s, "{}", "203.0.113.9", "").Body.Bytes(), &guest); err != nil || drill.Of(guest.GetPlayerId()).Bot || guest.GetWsUrl() != "v1/ws" {
		t.Fatalf("訪客登入拿到 bot 身分或不是真人桌：%q %q %v", guest.GetPlayerId(), guest.GetWsUrl(), err)
	}

	missing := do(t, s, http.MethodPost, "/v1/nope", "{}", "203.0.113.51", "").Body.String()
	off, _ := newServer()
	noTable, _ := newServer(withDrillKeys)
	for name, c := range map[string]struct {
		s    *Server
		auth string
	}{
		"沒有憑證":      {s, ""},
		"憑證錯":       {s, "Bearer " + strings.Repeat("x", 32)},
		"不是 Bearer": {s, "Basic " + drillKey},
		"只有 Bearer": {s, "Bearer "},
		"沒開演練登入":    {off, "Bearer " + drillKey},
		"有憑證、沒有演練桌": {noTable, "Bearer " + drillKey},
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

// 演練登入的失敗上限是 platform/sourcelimit 的 Rate（NewDrillFails）：每個來源每分鐘 10 次，表有筆數上限，換很多來源灌不爆記憶體。
// 表滿時擠掉哪一筆照模組的規則（先擠已經回滿的）；被擋的來源在灌表時可能被擠掉而解封，但要擠掉它得先帶進一萬個以上的新來源，
// 每個新來源本來就各有 10 次，解封多拿到的 10 次比那些新來源少得多（驗收 D5）。
func TestNewDrillFails(t *testing.T) {
	t.Parallel()
	f, err := NewDrillFails()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_000_000, 0)
	blocked := netip.MustParseAddr("198.51.100.1")
	for i := range drillFailsPerMin {
		if !f.Allow(blocked, now) {
			t.Fatalf("第 %d 次在上限內要放行", i+1)
		}
	}
	if f.Allow(blocked, now) {
		t.Fatal("失敗 10 次要擋")
	}
	if !f.Allow(blocked, now.Add(time.Minute)) {
		t.Fatal("一分鐘後應該回滿")
	}
	for i := range drillFailSources + 100 {
		f.Allow(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), now.Add(time.Minute))
	}
	if n := f.Stats().Keys; n > drillFailSources {
		t.Fatalf("表有 %d 筆，上限 %d", n, drillFailSources)
	}
}

// 失敗上限由設定注入（app 用 NewDrillFails 建立，放進 Config.DrillFails）：伺服器用的是設定裡那一份，不是自己另建一份。
func TestDrillLoginUsesConfiguredFails(t *testing.T) {
	t.Parallel()
	one, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: 1, Per: time.Hour, MaxKeys: 10})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := newServer(withDrill, func(c *Config) { c.DrillFails = one })
	if w := drillLogin(t, s, "203.0.113.30", "Bearer wrong", "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
		t.Fatalf("錯的憑證：%d，要 404", w.Code)
	}
	if w := drillLogin(t, s, "203.0.113.30", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusNotFound {
		t.Fatalf("設定的上限是 1 次：失敗一次之後連正確的憑證也要擋，得 %d", w.Code)
	}
	if st := one.Stats(); st.Keys != 1 || st.Limited != 1 {
		t.Fatalf("設定裡那一份的計數：%+v，要 1 個來源、擋下 1 次", st)
	}
	if w := drillLogin(t, s, "203.0.113.31", "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
		t.Fatalf("別的來源不受影響，得 %d", w.Code)
	}
}

// 驗收 R3（platform/opsmetrics/SPEC.md §9「演練與真人不同房」）：演練桌是另一個路徑 GET /v1/ws/drill，
// 和真人桌一樣先經過每來源的連線上限才交給牌桌；沒有演練桌時這個路徑和不存在的路徑一樣（404）。
func TestDrillWSRoute(t *testing.T) {
	t.Parallel()
	var source string
	table := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tk := sourcelimit.FromContext(r.Context()); tk != nil {
			source = tk.Source().String()
		}
		w.WriteHeader(299)
	})
	s, _ := newServer(withDrillKeys, func(c *Config) { c.DrillWS = table })
	if w := do(t, s, http.MethodGet, "/v1/ws/drill", "", proxy, "1.2.3.4"); w.Code != 299 || source != "1.2.3.4/32" {
		t.Fatalf("/v1/ws/drill 要經過連線上限交給演練桌：%d，來源 %q", w.Code, source)
	}
	missing := do(t, s, http.MethodGet, "/v1/nope", "", "203.0.113.51", "").Body.String()
	for name, opt := range map[string]func(*Config){"沒開演練登入": func(*Config) {}, "有憑證、沒有演練桌": withDrillKeys} {
		off, _ := newServer(opt)
		if w := do(t, off, http.MethodGet, "/v1/ws/drill", "", "203.0.113.51", ""); w.Code != http.StatusNotFound || w.Body.String() != missing {
			t.Errorf("%s：/v1/ws/drill 得 %d %q，要和不存在的路徑一樣", name, w.Code, w.Body.String())
		}
	}
}

// countingKeys 數憑證比對被呼叫幾次；每次先停 1 毫秒（synctest 的假時鐘），讓同時送出的請求都有機會走到比對。
type countingKeys struct {
	n  atomic.Int32
	ok string
}

func (c *countingKeys) Match(presented string) bool {
	c.n.Add(1)
	time.Sleep(time.Millisecond)
	return presented == c.ok
}

// 驗收 D5（L-809）：失敗上限在同時送來的請求下也成立。同一個來源同時送 50 個錯的憑證，一分鐘內真正拿去比對的
// 不超過上限；憑證對了不扣次（連續兩倍上限次正確的登入都成功）。
func TestDrillLoginLimitHoldsUnderConcurrency(t *testing.T) {
	const from = "203.0.113.20"
	synctest.Test(t, func(t *testing.T) {
		keys := &countingKeys{ok: drillKey}
		s, _ := newServer(withDrill, func(c *Config) { c.Drill = keys })
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { drillLogin(t, s, from, "Bearer wrong", "drill_id=d1&bot_cohort=a") })
		}
		wg.Wait()
		if n := keys.n.Load(); n > drillFailsPerMin {
			t.Errorf("同時送 50 個錯的憑證：拿去比對的應不超過 %d 次，得 %d 次", drillFailsPerMin, n)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer(withDrill, func(c *Config) { c.Drill = &countingKeys{ok: drillKey} })
		for k := range 2 * drillFailsPerMin {
			if w := drillLogin(t, s, from, "Bearer "+drillKey, "drill_id=d1&bot_cohort=a"); w.Code != http.StatusOK {
				t.Fatalf("第 %d 次正確的演練登入應成功（對了不扣次），得 %d", k+1, w.Code)
			}
		}
	})
}
