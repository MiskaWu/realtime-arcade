package api

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

var testDrillKey = strings.Repeat("d", opsmetrics.MinKeyBytes)

func drillFixture(t *testing.T, keys ...[]byte) *fixture {
	t.Helper()
	f := newFixture(t, "")
	k, err := opsmetrics.NewKeys(keys...)
	if err != nil {
		t.Fatal(err)
	}
	fails, err := NewDrillFails()
	if err != nil {
		t.Fatal(err)
	}
	f.srv = New(Config{
		Signer: f.signer, Matcher: f.matcher, Store: f.store, Clock: f.srv.cfg.Clock, Logger: f.srv.cfg.Logger,
		Guests: testGuests(t, 10), Conns: testConns(t, looseConns), Drill: k, DrillFails: fails,
	})
	f.h = f.srv.Handler()
	return f
}

// drillDo 從 ip 送一個演練登入；key 空字串就不帶 Authorization。
func (f *fixture) drillDo(t *testing.T, method, ip, query, key string) *httptest.ResponseRecorder {
	t.Helper()
	b, err := proto.Marshal(&pb.GuestLoginRequest{DisplayName: "drill bot"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, "/v1/auth/drill"+query, bytes.NewReader(b))
	req.RemoteAddr = ip + ":40000"
	req.Header.Set("Content-Type", "application/x-protobuf")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// sameAsUnknownPath 斷言回應和 /v1/ 底下不存在的路徑逐位元相同：沒有憑證的人探不出這個端點。
func sameAsUnknownPath(t *testing.T, f *fixture, rec *httptest.ResponseRecorder) {
	t.Helper()
	want := f.do(t, "POST", "/v1/no-such-endpoint", nil, nil)
	// 狀態碼、本文與整組標頭都逐一相同（資安快審：只比幾個標頭時，多出一個標頭就看得出端點存在）。
	if rec.Code != want.Code || !bytes.Equal(rec.Body.Bytes(), want.Body.Bytes()) || !maps.EqualFunc(rec.Header(), want.Header(), slices.Equal[[]string]) {
		t.Fatalf("應和不存在的路徑一樣（%d %q %v），得 %d %q %v", want.Code, want.Body.Bytes(), want.Header(), rec.Code, rec.Body.Bytes(), rec.Header())
	}
}

// 驗收 m-drill D1–D3（platform/opsmetrics/SPEC.md §3）：演練身分只由演練憑證取得。
func TestDrillLogin(t *testing.T) {
	const ip = "192.0.2.10"
	t.Run("憑證對了：簽出帶演練與族群的工作階段，玩家記著演練身分，配對時帶出演練", func(t *testing.T) {
		f := drillFixture(t, []byte(testDrillKey))
		rec := f.drillDo(t, "POST", ip, "?drill_id=d1&bot_cohort=a", testDrillKey)
		if rec.Code != http.StatusOK {
			t.Fatalf("演練登入應成功，得 %d %s", rec.Code, rec.Body.Bytes())
		}
		var resp pb.GuestLoginResponse
		decodeInto(t, rec, &resp)
		var c accessClaims
		if err := f.signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c); err != nil {
			t.Fatal(err)
		}
		if c.Sub != resp.GetPlayerId() || c.Drill != "d1" || c.Cohort != "a" {
			t.Errorf("token 應帶演練 d1、族群 a，得 %+v", c)
		}
		if p, ok := f.store.Player(resp.GetPlayerId()); !ok || p.Drill != "d1" || p.Cohort != "a" {
			t.Errorf("玩家應記著演練身分，得 %+v %v", p, ok)
		}
		f.joinWith(t, resp.GetAccessToken())
		if got := f.matcher.got[len(f.matcher.got)-1]; got.Drill != "d1" {
			t.Errorf("配對時應帶演練 d1，得 %+v", got)
		}
	})
	t.Run("訪客永遠是真人：網址帶了演練參數也一樣", func(t *testing.T) {
		f := drillFixture(t, []byte(testDrillKey))
		rec := f.do(t, "POST", "/v1/auth/guest?drill_id=d1&bot_cohort=a", &pb.GuestLoginRequest{DisplayName: "x"}, nil)
		var resp pb.GuestLoginResponse
		decodeInto(t, rec, &resp)
		var c accessClaims
		if err := f.signer.Verify(resp.GetAccessToken(), session.KindAccess, time.Now(), &c); err != nil {
			t.Fatal(err)
		}
		if c.Drill != "" || c.Cohort != "" {
			t.Errorf("訪客的 token 不得帶演練身分，得 %+v", c)
		}
		if p, _ := f.store.Player(resp.GetPlayerId()); p.Drill != "" || p.Cohort != "" {
			t.Errorf("訪客玩家不得有演練身分，得 %+v", p)
		}
		f.joinWith(t, resp.GetAccessToken())
		if got := f.matcher.got[len(f.matcher.got)-1]; got.Drill != "" {
			t.Errorf("訪客配對時是真人，得 %+v", got)
		}
	})
	t.Run("失敗一律和不存在的路徑一樣", func(t *testing.T) {
		on := drillFixture(t, []byte(testDrillKey))
		off := drillFixture(t)
		cases := []struct {
			name, method, key string
			f                 *fixture
		}{
			{"沒帶憑證", "POST", "", on},
			{"憑證錯", "POST", strings.Repeat("x", opsmetrics.MinKeyBytes), on},
			{"憑證只差最後一碼", "POST", testDrillKey[:len(testDrillKey)-1] + "e", on},
			{"不是 POST", "GET", testDrillKey, on},
			{"沒開演練登入", "POST", testDrillKey, off},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sameAsUnknownPath(t, tc.f, tc.f.drillDo(t, tc.method, ip, "?drill_id=d1&bot_cohort=a", tc.key))
			})
		}
		if n := len(on.store.Players()) + len(off.store.Players()); n != 0 {
			t.Errorf("失敗不得建立玩家，建了 %d 位", n)
		}
	})
	t.Run("失敗計入上限：到了上限連正確的憑證也是 404，別的來源不受影響", func(t *testing.T) {
		f := drillFixture(t, []byte(testDrillKey))
		for range drillFailsPerMin {
			sameAsUnknownPath(t, f, f.drillDo(t, "POST", ip, "?drill_id=d1&bot_cohort=a", "wrong"))
		}
		sameAsUnknownPath(t, f, f.drillDo(t, "POST", ip, "?drill_id=d1&bot_cohort=a", testDrillKey))
		if rec := f.drillDo(t, "POST", "192.0.2.11", "?drill_id=d1&bot_cohort=a", testDrillKey); rec.Code != http.StatusOK {
			t.Errorf("別的來源應照常登入，得 %d", rec.Code)
		}
	})
	t.Run("來源和訪客登入相同：IPv6 在同一個 /64 裡換位址，失敗照樣累計；別的 /64 不受影響", func(t *testing.T) {
		f := drillFixture(t, []byte(testDrillKey))
		for i := range drillFailsPerMin {
			addr := fmt.Sprintf("[2001:db8:1:2::%x]", i+1)
			sameAsUnknownPath(t, f, f.drillDo(t, "POST", addr, "?drill_id=d1&bot_cohort=a", "wrong"))
		}
		sameAsUnknownPath(t, f, f.drillDo(t, "POST", "[2001:db8:1:2:ffff::1]", "?drill_id=d1&bot_cohort=a", testDrillKey))
		if rec := f.drillDo(t, "POST", "[2001:db8:1:3::1]", "?drill_id=d1&bot_cohort=a", testDrillKey); rec.Code != http.StatusOK {
			t.Errorf("別的 /64 應照常登入，得 %d", rec.Code)
		}
	})
	t.Run("憑證對了才看格式：演練編號或族群不合是 400", func(t *testing.T) {
		f := drillFixture(t, []byte(testDrillKey))
		for _, q := range []string{
			"", "?drill_id=d1", "?bot_cohort=a", "?drill_id=D1&bot_cohort=a", "?drill_id=d1&bot_cohort=a.b",
			"?drill_id=" + strings.Repeat("a", 41) + "&bot_cohort=a",
		} {
			wantError(t, f.drillDo(t, "POST", ip, q, testDrillKey), http.StatusBadRequest, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		}
		if rec := f.drillDo(t, "POST", ip, "?drill_id="+strings.Repeat("a", 40)+"&bot_cohort=fill-2", testDrillKey); rec.Code != http.StatusOK {
			t.Errorf("40 字元的演練編號應合法，得 %d", rec.Code)
		}
	})
}

func (f *fixture) joinWith(t *testing.T, token string) {
	t.Helper()
	rec := f.do(t, "POST", "/v1/match/join", &pb.JoinMatchRequest{ProtocolVersion: replay.ProtocolVersion},
		map[string]string{"Authorization": "Bearer " + token})
	if rec.Code != http.StatusOK {
		t.Fatalf("配對失敗：%d", rec.Code)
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

// 驗收 m-drill D3（L-908）：失敗上限在同時送來的請求下也成立。同一個來源同時送 50 個錯的憑證，
// 一分鐘內真正拿去比對的不超過上限；憑證對了不扣次（連續成功超過上限也照常登入）。
func TestDrillLoginLimitHoldsUnderConcurrency(t *testing.T) {
	const ip = "192.0.2.20"
	synctest.Test(t, func(t *testing.T) {
		f := drillFixture(t)
		keys := &countingKeys{ok: testDrillKey}
		f.srv.cfg.Drill = keys
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() { f.drillDo(t, "POST", ip, "?drill_id=d1&bot_cohort=a", "wrong") })
		}
		wg.Wait()
		if n := keys.n.Load(); n > drillFailsPerMin {
			t.Errorf("同時送 50 個錯的憑證：拿去比對的應不超過 %d 次，得 %d 次", drillFailsPerMin, n)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		f := drillFixture(t)
		f.srv.cfg.Drill = &countingKeys{ok: testDrillKey}
		for k := range 2 * drillFailsPerMin {
			if rec := f.drillDo(t, "POST", ip, "?drill_id=d1&bot_cohort=a", testDrillKey); rec.Code != http.StatusOK {
				t.Fatalf("第 %d 次正確的演練登入應成功（對了不扣次），得 %d", k+1, rec.Code)
			}
		}
	})
}

// 資安快審（#229）：沒給失敗上限（Config.DrillFails 為 nil）時演練登入關著。
// 不 panic，也不會變成沒有上限、可以一直猜憑證的入口：連正確的憑證也和不存在的路徑一樣，不建玩家。
func TestDrillLoginOffWithoutFailLimit(t *testing.T) {
	f := newFixture(t, "")
	k, err := opsmetrics.NewKeys([]byte(testDrillKey))
	if err != nil {
		t.Fatal(err)
	}
	f.srv = New(Config{
		Signer: f.signer, Matcher: f.matcher, Store: f.store, Clock: f.srv.cfg.Clock, Logger: f.srv.cfg.Logger,
		Guests: testGuests(t, 10), Conns: testConns(t, looseConns), Drill: k,
	})
	f.h = f.srv.Handler()
	for range 2 * drillFailsPerMin {
		sameAsUnknownPath(t, f, f.drillDo(t, "POST", "192.0.2.30", "?drill_id=d1&bot_cohort=a", testDrillKey))
	}
	if n := len(f.store.Players()); n != 0 {
		t.Errorf("沒給失敗上限時不得建立玩家，建了 %d 位", n)
	}
}
