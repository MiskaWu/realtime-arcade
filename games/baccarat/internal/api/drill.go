package api

import (
	"fmt"
	"net/http"
	"strings"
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
	// 來源照 platform/sourcelimit 歸類：IPv4 一個位址、IPv6 一個 /64，在同一個 /64 裡換位址換不到新的額度。
	drillFailsPerMin = 10
	// drillFailSources 是失敗表最多記幾個來源：換很多來源灌不爆記憶體；和訪客登入的表同一個量級（platform/sourcelimit README 的建議值）。
	drillFailSources = 10_000
)

// NewDrillFails 建立演練登入失敗的每來源上限，由 app 放進 Config.DrillFails。
func NewDrillFails() (*sourcelimit.Rate, error) {
	r, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: drillFailsPerMin, Per: time.Minute, MaxKeys: drillFailSources})
	if err != nil {
		return nil, fmt.Errorf("建立演練登入的失敗上限: %w", err)
	}
	return r, nil
}

// drillLogin 是 bot 的演練登入：POST /v1/auth/drill?drill_id=<演練>&bot_cohort=<族群>，`Authorization: Bearer <演練憑證>`，
// 本文和訪客登入相同（GuestLoginRequest，只用顯示名稱）。回應也和訪客登入相同，玩家編號帶演練身分（drill.NewPlayer），
// 統計才分得出 bot、演練與族群；公開的訪客登入永遠是真人。
//
// 憑證缺少、錯誤、或沒開演練登入，回應都和不存在的路徑一樣（404），並計入失敗上限；失敗到上限的來源連正確的憑證也擋，
// 回應同樣是 404（回 429 就等於說這個路徑存在）。憑證對了才看演練編號與族群的格式，沒有憑證的人探不出這個端點。
// 成功不計入：一台機器開很多 bot 不會被擋。日誌不記 Authorization。
// 計次是先扣一次再比對、對了才退回（platform/sourcelimit 的 Allow 與 Refund）：查和扣在同一次取鎖完成，
// 先看額度、錯了才扣的話，同時送來的請求都會在扣次之前通過檢查（L-809）。
func (s *Server) drillLogin(w http.ResponseWriter, r *http.Request) {
	ip, now := s.clientIP(r), s.cfg.Clock.Now()
	if !s.cfg.DrillFails.Allow(ip, now) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
		return
	}
	tok, ok := bearer(r.Header.Get("Authorization"))
	if !ok || s.cfg.Drill == nil || !s.cfg.Drill.Match(tok) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND)
		return
	}
	s.cfg.DrillFails.Refund(ip, now)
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
