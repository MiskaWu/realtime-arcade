package api

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

const (
	// drillFailsPerMin 是每個來源每分鐘可以失敗幾次演練登入（platform/opsmetrics/SPEC.md §3）。
	drillFailsPerMin = 10
	// drillFailSources 是失敗計數表的筆數上限：換很多來源灌不爆記憶體。
	drillFailSources = 4096
)

// drillLogin 是 bot 的演練登入：POST /v1/auth/drill?drill_id=<演練>&bot_cohort=<族群>，`Authorization: Bearer <演練憑證>`，
// 本文和訪客登入相同（GuestLoginRequest，只用顯示名稱）。回應也和訪客登入相同，玩家編號帶演練身分（drill.NewPlayer），
// 統計才分得出 bot、演練與族群；公開的訪客登入永遠是真人。
//
// 憑證缺少、錯誤、或沒開演練登入，回應都和不存在的路徑一樣（404），並計入失敗上限；失敗到上限的來源連正確的憑證也擋，
// 回應同樣是 404（回 429 就等於說這個路徑存在）。憑證對了才看演練編號與族群的格式，沒有憑證的人探不出這個端點。
// 成功不計入：一台機器開很多 bot 不會被擋。日誌不記 Authorization。
// 計次是先扣一次再比對、對了才退回：先看額度、錯了才扣的話，同時送來的請求都會在扣次之前通過檢查（L-809）。
func (s *Server) drillLogin(w http.ResponseWriter, r *http.Request) {
	ip, now := s.clientIP(r), s.cfg.Clock.Now()
	if !s.drillFails.take(ip, now) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
		return
	}
	tok, ok := bearer(r.Header.Get("Authorization"))
	if !ok || s.cfg.Drill == nil || !s.cfg.Drill.Match(tok) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
		return
	}
	s.drillFails.refund(ip)
	q := r.URL.Query()
	id, err := drill.NewPlayer(q.Get("drill_id"), q.Get("bot_cohort"))
	if err != nil {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	var req pb.GuestLoginRequest
	if !s.decode(w, r, &req) {
		return
	}
	s.issue(w, r, id, session.DisplayName(req.GetDisplayName(), ids.Uint64()), drillWSURL, now)
}

// issue 簽發登入憑證並寫出登入回應；訪客與演練登入共用，ws 是要進的那張桌（真人桌或演練桌）。積分在連上牌桌時才發（table.join）：只登入不進桌的不佔帳本。
func (s *Server) issue(w http.ResponseWriter, r *http.Request, id, name, ws string, now time.Time) {
	claims := session.Claims{Kind: session.KindAccess, Sub: id, Name: name}
	tok, err := s.cfg.Signer.Sign(&claims, now, session.AccessTTL)
	if err != nil {
		s.internal(w, r, "簽發 access token 失敗", err)
		return
	}
	s.write(w, r, http.StatusOK, &pb.GuestLoginResponse{
		PlayerId: id, DisplayName: name, AccessToken: tok, ExpiresAt: claims.Exp,
		WsUrl: ws, Balance: ledger.NewPlayerGrant,
	})
}

// bearer 取出 Authorization 標頭裡的憑證；不是 Bearer 或是空的回 false。
func bearer(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	return header[len(prefix):], true
}

// failures 是每個來源一個權杖桶（容量 n、每 per 回滿），只算失敗：take 在同一次取鎖裡檢查並扣一次，成功的再 refund 退回。
// 沒有「只看不扣」的查詢：看與扣分兩次取鎖，同時送來的請求會一起通過檢查（L-809）。
// 來源照 platform/sourcelimit 歸類（IPv4 位址、IPv6 的 /64）。表滿時擠掉最接近回滿的一筆：被擋的來源不會因為別人灌表而解封。
// 待遷移：platform/sourcelimit 的 Rate 有了退回（先扣、對了退回）之後改用它（老虎機、搶記憶體的演練登入同一件事）。
type failures struct {
	mu      sync.Mutex
	n, per  float64 // 容量；回滿要幾秒
	max     int
	buckets map[netip.Prefix]bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newFailures(n int, per time.Duration, maxSources int) *failures {
	return &failures{n: float64(n), per: per.Seconds(), max: maxSources, buckets: map[netip.Prefix]bucket{}}
}

func (f *failures) left(b bucket, now time.Time) float64 {
	if el := now.Sub(b.last).Seconds(); el > 0 {
		return min(f.n, b.tokens+f.n*el/f.per)
	}
	return b.tokens
}

// take 先當成一次失敗扣掉：還有額度就扣一次、回 true；沒有額度回 false、不扣。檢查與扣次在同一次取鎖裡。
func (f *failures) take(addr netip.Addr, now time.Time) bool {
	key := sourcelimit.Key(addr)
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.buckets[key]
	if !ok {
		if len(f.buckets) >= f.max {
			f.evict(now)
		}
		b = bucket{tokens: f.n, last: now}
	}
	left := f.left(b, now)
	if left < 1 {
		return false
	}
	b.tokens = left - 1
	if now.After(b.last) {
		b.last = now
	}
	f.buckets[key] = b
	return true
}

// refund 退回 take 扣掉的一次（憑證對了）。紀錄已被擠掉就不用退：沒有紀錄等於額度全滿。
func (f *failures) refund(addr netip.Addr) {
	key := sourcelimit.Key(addr)
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, ok := f.buckets[key]; ok {
		b.tokens = min(f.n, b.tokens+1)
		f.buckets[key] = b
	}
}

// evict 擠掉剩下額度最多的一筆（回滿的等於沒有紀錄）。只在表滿、又有新來源失敗時才走一遍。
func (f *failures) evict(now time.Time) {
	var (
		victim netip.Prefix
		most   = -1.0
	)
	for k, b := range f.buckets {
		if l := f.left(b, now); l > most {
			victim, most = k, l
		}
	}
	delete(f.buckets, victim)
}

func (f *failures) len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.buckets)
}
