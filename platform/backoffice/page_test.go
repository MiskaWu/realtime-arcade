package backoffice_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
func longString(n int) string           { return strings.Repeat("a", n) }
func replaceOnce(s, from, to string) string {
	return strings.Replace(s, from, to, 1)
}

// formatInt 是頁面上整數的寫法：千分位逗號。
func formatInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "−" + b.String()
	}
	return b.String()
}

// 容許帶（SPEC §6.1.1）：R ± 3σ√Q / ΣW；有效樣本數 (ΣW)²/Q 不到 10,000 標樣本不足。
func TestRTPBandVerdicts(t *testing.T) {
	theo := &opsv1.TheoreticalRtp{RtpVersion: "r1", BetType: "red", Rtp: 0.96, PayoutVariancePerUnit: proto.Float64(1.0)}
	// 40,000 筆各押 1：ΣW = Q = 40,000，帶寬 3·1·200/40,000 = 0.015。
	cases := []struct {
		name          string
		wager, payout int64
		sq            *float64
		theo          *opsv1.TheoreticalRtp
		want          backoffice.Verdict
		low, high     float64
	}{
		{"帶內", 40000, 38400, proto.Float64(40000), theo, backoffice.VerdictInside, 0.945, 0.975},
		{"剛好在上緣算帶內", 40000, 39000, proto.Float64(40000), theo, backoffice.VerdictInside, 0.945, 0.975},
		{"超出上緣", 40000, 39200, proto.Float64(40000), theo, backoffice.VerdictOutside, 0.945, 0.975},
		{"超出下緣", 40000, 37600, proto.Float64(40000), theo, backoffice.VerdictOutside, 0.945, 0.975},
		{"樣本不足不判定", 5000, 1000, proto.Float64(5000), theo, backoffice.VerdictInsufficient, 0, 0},
		{"沒有平方和不畫帶", 40000, 1000, nil, theo, backoffice.VerdictNoBand, 0, 0},
		{"沒有理論值不畫帶", 40000, 1000, proto.Float64(40000), nil, backoffice.VerdictNoBand, 0, 0},
		{"σ² 不帶不畫帶", 40000, 1000, proto.Float64(40000), &opsv1.TheoreticalRtp{Rtp: 0.96}, backoffice.VerdictNoBand, 0, 0},
		{"σ² 為 0 不畫帶", 40000, 1000, proto.Float64(40000), &opsv1.TheoreticalRtp{Rtp: 0.96, PayoutVariancePerUnit: proto.Float64(0)}, backoffice.VerdictNoBand, 0, 0},
		{"押注為 0", 0, 0, proto.Float64(0), theo, backoffice.VerdictNoBand, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actual, band, v := backoffice.RTPBand(tc.wager, tc.payout, tc.sq, tc.theo)
			if v != tc.want {
				t.Errorf("判定應該是 %v，得到 %v", tc.want, v)
			}
			if tc.wager > 0 && math.Abs(actual-float64(tc.payout)/float64(tc.wager)) > 1e-12 {
				t.Errorf("實際 RTP 應該是 %v，得到 %v", float64(tc.payout)/float64(tc.wager), actual)
			}
			if tc.want == backoffice.VerdictInside || tc.want == backoffice.VerdictOutside {
				if band == nil || math.Abs(band.Low-tc.low) > 1e-9 || math.Abs(band.High-tc.high) > 1e-9 {
					t.Errorf("容許帶應該是 [%v, %v]，得到 %+v", tc.low, tc.high, band)
				}
			} else if band != nil && tc.want == backoffice.VerdictNoBand {
				t.Errorf("不畫帶時 band 應該是 nil，得到 %+v", band)
			}
		})
	}
}

// 頁面顯示押注、派彩、莊家淨收（標明虛擬積分）、局數、同時在線峰值與平均（驗收 BO2）。
func TestPageShowsDrillNumbers(t *testing.T) {
	h := newHarness(t, true)
	// 兩筆：押注 123,456、派彩 118,000；局數 6；峰值 4；取樣和 48。
	h.fake.Add(drillRec(at(10), "d1", 100000, 96000), drillRec(at(11), "d1", 23456, 22000))
	v := h.build()
	code, _, body := render(t, v, "/ops/?range=all")
	if code != http.StatusOK {
		t.Fatalf("狀態碼 %d", code)
	}
	mustContain(t, body, "搶記憶體", "d1", formatInt(123456), formatInt(118000), formatInt(123456-118000), "虛擬積分", "模擬族群")
	var d backoffice.DrillView
	for _, x := range v.Games[0].Ranges[backoffice.RangeAll].Drills {
		d = x
	}
	if d.Rounds != 6 || d.OnlinePeak != 4 {
		t.Errorf("局數與峰值應該是 6、4，得到 %d、%d", d.Rounds, d.OnlinePeak)
	}
	// 平均在線 = 取樣和 ÷ 範圍內的取樣時刻數（SPEC §6.4）；替身每分鐘 6 個取樣時刻。
	rv := v.Games[0].Ranges[backoffice.RangeAll]
	wantAvg := 48.0 / float64((rv.ToUnixMs-rv.FromUnixMs)/minuteMs*6)
	if math.Abs(d.OnlineAvg-wantAvg) > 1e-12 {
		t.Errorf("平均在線應該是 %v，得到 %v", wantAvg, d.OnlineAvg)
	}
}

var metricRe = regexp.MustCompile(`(?s)<details class="metric[^"]*">(.*?)</details>`)

// 每個數字可點開看到來源（F1），每個 bot 的數字旁標「模擬族群」（F3）。
func TestEveryNumberHasSourceAndLabel(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000), drillRec(at(10), "d7", 30000, 29000))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	ms := metricRe.FindAllStringSubmatch(body, -1)
	if len(ms) < 2*8 {
		t.Fatalf("兩次演練應該至少有 16 個可點開的數字，只找到 %d 個", len(ms))
	}
	for _, m := range ms {
		inner := m[1]
		if !strings.Contains(inner, `class="src"`) {
			t.Errorf("數字沒有來源區塊：%s", firstLine(inner))
		}
		if !strings.Contains(inner, "模擬族群") {
			t.Errorf("bot 的數字旁沒有「模擬族群」：%s", firstLine(inner))
		}
		if !strings.Contains(inner, "group_by") && !strings.Contains(inner, "groupBy") {
			t.Errorf("來源沒有後台送出的查詢：%s", firstLine(inner))
		}
	}
	mustContain(t, body, "SELECT sum(wager) FROM settlements", "結算紀錄的押注合計")
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// 介面版本不符：Describe 回報不支援的版本，或 QueryStats 回 UNSUPPORTED_VERSION／INVALID_ARGUMENT（SPEC §4 顯示狀態第 1 列）。
func TestGameStatusVersionMismatch(t *testing.T) {
	t.Run("Describe 回報版本 2", func(t *testing.T) {
		h := newHarness(t, true)
		d := describe()
		d.InterfaceVersion = 2
		h.fake.SetDescribe(d)
		h.fake.Add(drillRec(at(10), "d1", 100, 90))
		g := gameOf(t, h.build())
		if g.Status != backoffice.StatusVersionMismatch || len(g.Ranges) != 0 {
			t.Errorf("應該是介面版本不符且沒有數字，得到 %v、%d 個範圍", g.Status, len(g.Ranges))
		}
	})
	for _, code := range []opsv1.ErrorCode{opsv1.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT} {
		t.Run(code.String(), func(t *testing.T) {
			h := newHarness(t, true)
			h.fake.Add(drillRec(at(10), "d1", 100, 90))
			h.fake.FailWhen(func(n int, _ *opsv1.QueryStatsRequest) error {
				if n == 2 {
					return &statsapi.Error{HTTPStatus: http.StatusBadRequest, Code: code}
				}
				return nil
			})
			g := gameOf(t, h.build())
			if g.Status != backoffice.StatusVersionMismatch {
				t.Errorf("應該是介面版本不符，得到 %v", g.Status)
			}
		})
	}
	t.Run("頁面寫出原因", func(t *testing.T) {
		v := &backoffice.View{GeneratedAt: nowT, Games: []backoffice.GameView{
			{ID: "slots", Name: "老虎機", Status: backoffice.StatusVersionMismatch},
			{ID: "baccarat", Name: "百家樂", Status: backoffice.StatusConfigError},
			{ID: "memory-rush", Name: "搶記憶體", Status: backoffice.StatusRegressed},
			{ID: "x", Name: "未開放", Status: backoffice.StatusClosed},
			{ID: "y", Name: "查詢失敗", Status: backoffice.StatusUnavailable},
			{ID: "z", Name: "未完成", Status: backoffice.StatusNotYet},
		}}
		_, _, body := render(t, v, "/ops/")
		mustContain(t, body, "介面版本不符", "設定錯誤", "界線倒退", "尚未開放", "暫時無法判斷", "尚無已完成的資料")
	})
}

// 界線倒退（SPEC §4「取用端遇到倒退」的例子）：重疊的請求不比較；之後送出的請求回較早的界線才算倒退。
func TestBoundaryRegressionExample(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	tr, err := backoffice.OpenTracker(state)
	if err != nil {
		t.Fatal(err)
	}
	m0 := tr.Begin(gameID)
	if err = tr.Observe(gameID, m0, 100); err != nil {
		t.Fatal(err)
	}
	a := tr.Begin(gameID) // 甲送出時 M = 100
	b := tr.Begin(gameID) // 乙在甲回應之前送出，M 也是 100
	if err = tr.Observe(gameID, b, 130); err != nil {
		t.Fatal(err)
	}
	if err = tr.Observe(gameID, a, 120); err != nil {
		t.Fatal(err)
	}
	if tr.Regressed(gameID) {
		t.Fatal("甲送出時記下的是 100，回 120 不算倒退")
	}
	if err = tr.Observe(gameID, tr.Begin(gameID), 0); err != nil {
		t.Fatal(err)
	}
	if tr.Regressed(gameID) {
		t.Fatal("回 0 是不提供界線，不算倒退")
	}
	c := tr.Begin(gameID) // 丙送出時 M = 130
	if err = tr.Observe(gameID, c, 120); err != nil {
		t.Fatal(err)
	}
	if !tr.Regressed(gameID) {
		t.Fatal("丙送出時 M = 130，回 120 應該算倒退")
	}
	again, err := backoffice.OpenTracker(state)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Regressed(gameID) {
		t.Fatal("重啟後標記應該還在")
	}
	if again.Begin(gameID) != 130 {
		t.Errorf("重啟後 M 應該是 130，得到 %d", again.Begin(gameID))
	}
	if err = again.Clear(gameID); err != nil {
		t.Fatal(err)
	}
	third, err := backoffice.OpenTracker(state)
	if err != nil {
		t.Fatal(err)
	}
	if third.Regressed(gameID) {
		t.Fatal("人工清除後重啟，標記應該不在")
	}
}

// 界線倒退時那款不顯示任何數字。
func TestBoundaryRegressionHidesGame(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	if got := drillsOf(h.build()); len(got) != 1 {
		t.Fatalf("倒退前應該有 d1，得到 %v", got)
	}
	h.fake.SetCompleteUntil(defaultC - hourMs)
	v := h.build()
	if g := gameOf(t, v); g.Status != backoffice.StatusRegressed {
		t.Errorf("應該是界線倒退，得到 %v", g.Status)
	}
	if got := drillsOf(v); len(got) != 0 {
		t.Errorf("界線倒退時不應該有任何列，得到 %v", got)
	}
	h.fake.SetCompleteUntil(defaultC + hourMs)
	if g := gameOf(t, h.build()); g.Status != backoffice.StatusRegressed {
		t.Errorf("界線回升後仍要等人工清除，得到 %v", g.Status)
	}
}

// 訪客怎麼換參數都不會多打遊戲的查詢；白名單以外的參數回 400。
func TestVisitorCannotTriggerQueries(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	v := h.build()
	d0, q0 := h.fake.Calls()
	s, err := backoffice.NewServer("/ops/", backoffice.RateConfig{PerMinute: 600, Burst: 600}, 0, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	s.SetView(v)
	for _, target := range []string{"/ops/", "/ops/?range=24h", "/ops/?range=7d", "/ops/?range=all"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s 應該是 200，得到 %d", target, rec.Code)
		}
	}
	for _, target := range []string{"/ops/?range=1y", "/ops/?drill=d0", "/ops/?from=0&to=99999999999999", "/ops/?range=all&player_kind=HUMAN"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s 應該是 400，得到 %d", target, rec.Code)
		}
	}
	if d1, q1 := h.fake.Calls(); d1 != d0 || q1 != q0 {
		t.Errorf("訪客的請求不應該打到遊戲：Describe %d→%d、QueryStats %d→%d", d0, d1, q0, q1)
	}
}

func newTestServer(t *testing.T, rate backoffice.RateConfig, hops int) *backoffice.Server {
	t.Helper()
	s, err := backoffice.NewServer("/ops/", rate, hops, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	s.SetView(&backoffice.View{GeneratedAt: nowT})
	return s
}

func TestServerReadOnlyAndHeaders(t *testing.T) {
	s := newTestServer(t, backoffice.RateConfig{PerMinute: 600, Burst: 600}, 0)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), m, "/ops/", strings.NewReader("x")))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s 應該是 405，得到 %d", m, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ops/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET 應該是 200，得到 %d", rec.Code)
	}
	hd := rec.Result().Header
	csp := hd.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "style-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP 應該包含 %q，得到 %q", want, csp)
		}
	}
	if strings.Contains(csp, "script-src") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP 不應該允許腳本或內嵌：%q", csp)
	}
	for k, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "X-Frame-Options": "DENY"} {
		if hd.Get(k) != want {
			t.Errorf("%s 應該是 %q，得到 %q", k, want, hd.Get(k))
		}
	}
	if strings.Contains(rec.Body.String(), "<script") {
		t.Error("頁面不應該有腳本")
	}
	for target, want := range map[string]int{"/ops/healthz": 200, "/ops/static/style.css": 200, "/ops/nope": 404, "/": 404, "/ops/static/../config.yaml": 404} {
		rec = httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if rec.Code != want {
			t.Errorf("%s 應該是 %d，得到 %d", target, want, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodHead, "/ops/", nil))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD 應該是 200 且沒有本文，得到 %d、%d 位元組", rec.Code, rec.Body.Len())
	}
}

// 第一次刷新之前，頁面回 503 並說明資料準備中，健康檢查仍是 200。
func TestServerBeforeFirstRefresh(t *testing.T) {
	s, err := backoffice.NewServer("/ops/", backoffice.RateConfig{PerMinute: 60, Burst: 10}, 0, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ops/", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Errorf("第一次刷新前應該回 503 並帶 Retry-After，得到 %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ops/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("健康檢查應該是 200，得到 %d", rec.Code)
	}
}

func TestServerRateLimit(t *testing.T) {
	s := newTestServer(t, backoffice.RateConfig{PerMinute: 60, Burst: 5}, 1)
	get := func(xff string) int {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ops/", nil)
		r.RemoteAddr = "10.0.0.2:5555" // 反向代理
		r.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		if rec.Code == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
			t.Error("429 應該帶 Retry-After")
		}
		return rec.Code
	}
	for i := range 5 {
		// 最左邊的值由訪客自己填，換掉它不能繞過限流；以代理附加的最後一個值為準。
		if c := get(fmt.Sprintf("198.51.100.%d, 203.0.113.7", i)); c != http.StatusOK {
			t.Fatalf("第 %d 個請求應該是 200，得到 %d", i+1, c)
		}
	}
	if c := get("198.51.100.99, 203.0.113.7"); c != http.StatusTooManyRequests {
		t.Errorf("同一個來源第 6 個請求應該是 429，得到 %d", c)
	}
	if c := get("203.0.113.8"); c != http.StatusOK {
		t.Errorf("另一個來源應該不受影響，得到 %d", c)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ops/healthz", nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	s.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Errorf("健康檢查不受限流，得到 %d", rec.Code)
	}
}

// 樣式表裡的顏色、字級、間距、圓角都來自平台設計符記，值與符記檔一致；樣式表的其他地方不寫死顏色（驗收 BO10）。
func TestStyleUsesPlatformTokens(t *testing.T) {
	css, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../art/styles/platform/tokens.json")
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
	root := string(css)
	if i := strings.Index(root, "}"); i >= 0 {
		root = root[:i]
	}
	used := 0
	for name, val := range want {
		if strings.HasPrefix(name, "--font-family") {
			continue
		}
		re := regexp.MustCompile(regexp.QuoteMeta(name) + `:\s*([^;]+);`)
		m := re.FindStringSubmatch(root)
		if m == nil {
			continue
		}
		used++
		got := strings.TrimSpace(m[1])
		if strings.HasPrefix(val, "#") {
			if !strings.EqualFold(got, val) {
				t.Errorf("%s 應該是 %s，得到 %s", name, val, got)
			}
		} else if got != val+"px" && got != val {
			t.Errorf("%s 應該是 %s（px），得到 %s", name, val, got)
		}
	}
	if used < 15 {
		t.Errorf(":root 只用了 %d 個符記，應該把顏色、間距、圓角、字級都從符記來", used)
	}
	rest := string(css)[len(root):]
	if m := regexp.MustCompile(`#[0-9A-Fa-f]{3,8}\b|rgba?\(`).FindString(rest); m != "" {
		t.Errorf(":root 以外不應該寫死顏色，找到 %q", m)
	}
}

// HTTP 用戶端照 SPEC §2 呼叫統計監聽埠：Bearer 金鑰、protobuf；錯誤照狀態碼與 arcadeops.v1.Error 解。
func TestHTTPClientAgainstFakeHandler(t *testing.T) {
	f := statsfake.New(describe())
	f.SetCompleteUntil(defaultC)
	f.Add(drillRec(at(10), "d1", 100, 90))
	srv := httptest.NewServer(statsfake.Handler(f, "k-0123456789abcdef0123456789abcdef"))
	defer srv.Close()

	good := statsapi.NewHTTPClient(srv.URL, "k-0123456789abcdef0123456789abcdef")
	d, err := good.Describe(context.Background(), &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion})
	if err != nil || d.GetGameId() != gameID {
		t.Fatalf("Describe：%v、%v", d, err)
	}
	resp, err := good.QueryStats(context.Background(), &opsv1.QueryStatsRequest{
		InterfaceVersion: statsapi.InterfaceVersion,
		FromUnixMs:       openAlign, ToUnixMs: defaultC, Bucket: opsv1.Bucket_BUCKET_ALL,
		GroupBy: []opsv1.Dimension{opsv1.Dimension_DIMENSION_DRILL_ID}, Filter: &opsv1.DimensionFilter{PlayerKind: opsv1.PlayerKind_PLAYER_KIND_BOT},
	})
	if err != nil || len(resp.GetEconomyRows()) != 1 || resp.GetCompleteUntilUnixMs() != defaultC {
		t.Fatalf("QueryStats：%v、%v", resp, err)
	}

	_, err = statsapi.NewHTTPClient(srv.URL, "wrong").Describe(context.Background(), &opsv1.DescribeRequest{})
	var se *statsapi.Error
	if !errors.As(err, &se) || se.HTTPStatus != http.StatusUnauthorized || se.Code != opsv1.ErrorCode_ERROR_CODE_UNAUTHENTICATED {
		t.Errorf("錯的金鑰應該得 401 UNAUTHENTICATED，得到 %v", err)
	}
	_, err = good.QueryStats(context.Background(), &opsv1.QueryStatsRequest{InterfaceVersion: 9, FromUnixMs: openAlign, ToUnixMs: defaultC, Bucket: opsv1.Bucket_BUCKET_ALL})
	if !statsapi.IsVersionMismatch(err) {
		t.Errorf("不支援的版本應該判成介面版本不符，得到 %v", err)
	}
}

// 設定範例要一直讀得進來（README 指向它），而且每款的開關預設關閉。
func TestConfigExampleParses(t *testing.T) {
	c, err := backoffice.LoadConfig("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Games) == 0 {
		t.Fatal("範例沒有任何遊戲")
	}
	for _, g := range c.Games {
		if g.Public.Enabled {
			t.Errorf("%s：範例的開關應該是關閉", g.ID)
		}
	}
}

// 頁首先講結論：幾款公開、幾組 RTP 在帶內或超出；每款遊戲在頁首有一行摘要可以跳過去（介面審查 2026-12-09 第 2 條）。
func TestPageSummaryFirst(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000), drillRec(at(10), "d2", 50000, 60000))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	mustContain(t, body, "1 款遊戲公開中", "2 組 RTP", "1 組在容許帶內", "1 組超出", `href="#g-`+gameID+`"`)
	if strings.Index(body, "1 款遊戲公開中") > strings.Index(body, `<section class="game"`) {
		t.Error("結論要在各款遊戲之前")
	}
}

// 頁面沒有自動刷新，不能寫成會自己更新；頁尾放平台規定的積分聲明（screens-and-states.md §4）。
func TestPageHonestRefreshAndDeclaration(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	mustContain(t, body, backoffice.PointsOnlyNotice, "重新整理")
	mustNotContain(t, body, "每 30 秒刷新")
}

var vhRe = regexp.MustCompile(`<summary>.*?<span class="vh">[^<]+</span>`)

// 讀屏軟體念到每個數字時要知道是哪一項：summary 裡帶一段只給讀屏的欄名（介面審查第 8 條）。
func TestEveryNumberHasAccessibleName(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	ms := metricRe.FindAllString(body, -1)
	if len(ms) == 0 {
		t.Fatal("沒有可點開的數字")
	}
	for _, m := range ms {
		if !vhRe.MatchString(m) {
			t.Errorf("數字的 summary 沒有給讀屏的欄名：%s", firstLine(m))
		}
	}
}

// 樣本不足的說明要和定義一致：看的是有效樣本數 (ΣW)²/Q，不是押注金額（介面審查 2026-12-09）。
func TestInsufficientNoteMatchesDefinition(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 5000, 4800)) // 有效樣本數 = 5000²/5000 = 5,000，不到 10,000。
	_, _, body := render(t, h.build(), "/ops/?range=all")
	// 列上的說明和頁尾的定義用同一個門檻數字，改門檻時兩處一起變。
	mustContain(t, body, "樣本不足", "有效樣本不到 10,000 筆", "有效樣本數不到 10,000 標「樣本不足」")
	mustNotContain(t, body, "押注還太少", "1 萬筆")
}

// 示範模式：數字來自契約替身時，頁首在大標之前講明不是實際營運數字，
// 開頭那句也不能再說「只放演練 bot 玩出來的數字」（協調線 2026-12-10，營運後台上正式站前先用示範資料）。
func TestDemoDataLabeled(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000))
	v := h.buildDemo()
	if !v.Demo {
		t.Fatal("資料來自替身時 View.Demo 要是 true")
	}
	_, _, body := render(t, v, "/ops/?range=all")
	mustContain(t, body, backoffice.DemoNotice, "<title>營運後台（示範資料）｜即時街機</title>")
	mustNotContain(t, body, "這一頁只放")
	if i, j := strings.Index(body, backoffice.DemoNotice), strings.Index(body, `class="alert`); i < 0 || j < 0 || i > j {
		t.Error("示範標示要在頁首大標之前")
	}
	// 介面審查 2026-12-10：任何一屏被單獨截圖轉傳時都看得出是示範。
	// 頁首大標（全頁最大的字）本身帶「示範：」；每款帳目的標題旁、頁尾聲明各標一次；
	// 讀屏跳到 h1 時也會念到標示；不寫「每 30 秒更新、看到最新的」（示範數字啟動後不會增加）。
	if !regexp.MustCompile(`class="alert tone-[a-z]+">示範：`).MatchString(body) {
		t.Error("示範模式的頁首大標要以「示範：」開頭")
	}
	if n := strings.Count(body, `<span class="chip demo">示範</span>`); n != len(v.Games) {
		t.Errorf("每款帳目的標題旁都要標「示範」，%d 款只標了 %d 次", len(v.Games), n)
	}
	mustContain(t, body, `<p class="declare"><span class="declare-demo">`+backoffice.DemoNotice, `<h1 aria-describedby="demo-note">`, `id="demo-note"`)
	mustNotContain(t, body, "看到最新的")
}

// 正式模式不變：資料來自真的統計端點時沒有示範標示，開頭那句照舊。
func TestLiveDataHasNoDemoLabel(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 50000, 48000))
	v := h.build()
	if v.Demo {
		t.Fatal("資料來自真的統計端點時 View.Demo 要是 false")
	}
	_, _, body := render(t, v, "/ops/?range=all")
	mustContain(t, body, "這一頁只放<strong>演練 bot</strong> 玩出來的數字", "<title>營運後台｜即時街機</title>")
	mustNotContain(t, body, backoffice.DemoNotice, "示範資料", "契約替身", "示範：", `chip demo`, "aria-describedby")
	mustContain(t, body, "重新整理頁面可以看到最新的")
}
