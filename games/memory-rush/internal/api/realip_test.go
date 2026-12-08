package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/clock"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/match"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/token"
)

const (
	proxyPeer = "10.89.0.2:41000"
	otherPeer = "10.89.0.3:41000" // 同一個 edge 網路上的其他容器
)

var proxyOnly = []netip.Addr{netip.MustParseAddr("10.89.0.2")}

type guestReq struct {
	peer   string
	realIP []string // 每個元素是一個 X-Real-IP 標頭
}

// 驗收 E4：來源 IP 只在對端是 edge-caddy 時讀轉發標頭。訪客登入上限設 1，
// 用「第二次登入會不會被擋」看兩次請求是不是被算成同一個來源。
// 標頭異常的幾列，第一次登入用代理自己的位址當標頭：第二次退回的若不是對端位址（例如固定字串），就會分開計而通過。
func TestGuestLimitKeyedByRealIPOnlyFromTrustedProxy(t *testing.T) {
	tests := []struct {
		name          string
		trust         []netip.Addr
		first, second guestReq
		want          int
	}{
		{
			"受信任的代理：不同來源分開計", proxyOnly,
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			guestReq{proxyPeer, []string{"203.0.113.2"}},
			http.StatusOK,
		},
		{
			"受信任的代理：同一來源合計", proxyOnly,
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			http.StatusTooManyRequests,
		},
		{
			"受信任的代理：IPv4 對映的寫法算同一來源", proxyOnly,
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			guestReq{proxyPeer, []string{"::ffff:203.0.113.1"}},
			http.StatusTooManyRequests,
		},
		{
			"受信任的代理經雙堆疊監聽：照樣採用標頭", proxyOnly,
			guestReq{"[::ffff:10.89.0.2]:41000", []string{"203.0.113.1"}},
			guestReq{"[::ffff:10.89.0.2]:41000", []string{"203.0.113.2"}},
			http.StatusOK,
		},
		{
			"不受信任的對端：偽造的標頭不採用", proxyOnly,
			guestReq{otherPeer, []string{"203.0.113.1"}},
			guestReq{otherPeer, []string{"203.0.113.2"}},
			http.StatusTooManyRequests,
		},
		{
			"沒設定代理：標頭不採用", nil,
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			guestReq{proxyPeer, []string{"203.0.113.2"}},
			http.StatusTooManyRequests,
		},
		{
			"受信任的代理沒帶標頭：算成代理本身", proxyOnly,
			guestReq{proxyPeer, []string{"10.89.0.2"}},
			guestReq{proxyPeer, nil},
			http.StatusTooManyRequests,
		},
		{
			"標頭不是位址：退回代理本身", proxyOnly,
			guestReq{proxyPeer, []string{"10.89.0.2"}},
			guestReq{proxyPeer, []string{"not-an-ip"}},
			http.StatusTooManyRequests,
		},
		{
			"標頭重複：退回代理本身", proxyOnly,
			guestReq{proxyPeer, []string{"10.89.0.2"}},
			guestReq{proxyPeer, []string{"203.0.113.1", "203.0.113.2"}},
			http.StatusTooManyRequests,
		},
		{
			"標頭前後有空白：去掉後照樣採用", proxyOnly,
			guestReq{proxyPeer, []string{" 203.0.113.1 "}},
			guestReq{proxyPeer, []string{"203.0.113.2\t"}},
			http.StatusOK,
		},
		{
			"標頭前後有空白：跟沒空白的算同一來源", proxyOnly,
			guestReq{proxyPeer, []string{" 203.0.113.1 "}},
			guestReq{proxyPeer, []string{"203.0.113.1"}},
			http.StatusTooManyRequests,
		},
		{
			"標頭帶介面代號：去掉後算同一來源", proxyOnly,
			guestReq{proxyPeer, []string{"fe80::1%eth0"}},
			guestReq{proxyPeer, []string{"fe80::1%eth1"}},
			http.StatusTooManyRequests,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login := guestLogin(t, tt.trust, slog.New(slog.DiscardHandler))
			if got := login(tt.first.request(t)); got != http.StatusOK {
				t.Fatalf("第一次登入應成功，實際 %d", got)
			}
			if got := login(tt.second.request(t)); got != tt.want {
				t.Errorf("第二次登入 %d，要 %d", got, tt.want)
			}
		})
	}
}

// X-Forwarded-For 用戶端自己就能填，即使對端是受信任的代理也一律不看。
func TestForwardedForIgnored(t *testing.T) {
	login := guestLogin(t, proxyOnly, slog.New(slog.DiscardHandler))
	for i, xff := range []string{"203.0.113.1", "203.0.113.2"} {
		req := guestReq{proxyPeer, nil}.request(t)
		req.Header.Set("X-Forwarded-For", xff)
		want := []int{http.StatusOK, http.StatusTooManyRequests}[i]
		if got := login(req); got != want {
			t.Errorf("第 %d 次登入（X-Forwarded-For: %s）%d，要 %d", i+1, xff, got, want)
		}
	}
}

// 受信任的代理沒帶有效的 X-Real-IP（例如站台設定漏了 header_up）時，全站訪客會被算成同一個來源而互相擋掉；
// 退回對端位址是保守的做法，但要留警告，否則只看得到一堆 429。不受信任的對端不記（不讓外部灌日誌）。
func TestTrustedProxyWithoutRealIPWarns(t *testing.T) {
	tests := []struct {
		name string
		req  guestReq
		warn bool
	}{
		{"受信任的代理沒帶標頭", guestReq{proxyPeer, nil}, true},
		{"受信任的代理帶了不是位址的標頭", guestReq{proxyPeer, []string{"not-an-ip"}}, true},
		{"受信任的代理帶了重複的標頭", guestReq{proxyPeer, []string{"203.0.113.1", "203.0.113.2"}}, true},
		{"受信任的代理帶了有效的標頭", guestReq{proxyPeer, []string{"203.0.113.1"}}, false},
		{"不受信任的對端沒帶標頭", guestReq{otherPeer, nil}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			login := guestLogin(t, proxyOnly, slog.New(slog.NewTextHandler(&logs, nil)))
			login(tt.req.request(t))
			warned := false
			for line := range strings.Lines(logs.String()) {
				warned = warned || strings.Contains(line, "level=WARN") && strings.Contains(line, "peer=10.89.0.2")
			}
			if warned != tt.warn {
				t.Errorf("記了警告：%v，要 %v；日誌：\n%s", warned, tt.warn, logs.String())
			}
		})
	}
}

func (g guestReq) request(t *testing.T) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/auth/guest", http.NoBody)
	req.RemoteAddr = g.peer
	for _, v := range g.realIP {
		req.Header.Add("X-Real-IP", v)
	}
	return req
}

// guestLogin 回傳送訪客登入的函式（回狀態碼）；每個來源的訪客登入上限是 1 次。
func guestLogin(t *testing.T, trust []netip.Addr, logger *slog.Logger) func(*http.Request) int {
	t.Helper()
	h := New(Config{
		Signer: token.New(testKey), Matcher: &fakeMatcher{ticket: match.Ticket{RoomID: "room-1", MatchID: "match-1"}},
		Store: &countingStore{Memory: store.NewMemory()}, Clock: clock.Real{}, Logger: logger,
		GuestCap: 1, Proxies: trust,
	}).Handler()
	return func(req *http.Request) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
}
