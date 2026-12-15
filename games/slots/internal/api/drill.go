package api

import (
	"io"
	"net/http"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/keyring"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// drillFailsPerMin 是每個來源位址每分鐘可以失敗幾次演練登入（platform/opsmetrics/SPEC.md §3）。
const drillFailsPerMin = 10

// drillLogin 是 bot 的演練登入：POST /v1/auth/drill?drill_id=<演練>&bot_cohort=<族群>，`Authorization: Bearer <演練憑證>`。
// 回應和訪客登入相同，玩家編號帶演練身分（drill.NewPlayer），統計才分得出 bot、演練與族群；公開的訪客登入永遠是真人。
//
// 憑證缺少、錯誤、或沒開演練登入，回應都和不存在的路徑一樣（404），並計入失敗上限；失敗到上限的來源連正確的憑證也擋，
// 回應同樣是 404（回 429 就等於說這個路徑存在）。憑證對了才看演練編號與族群的格式，沒有憑證的人探不出這個端點。
// 計次是先扣一次再比對、憑證對了才退回：先看額度、錯了才扣的話，同時送來的請求都會在扣次之前通過檢查（L-504）。
// 日誌不記 Authorization。
func (s *Server) drillLogin(w http.ResponseWriter, r *http.Request) {
	ip, now := s.clientIP(r), s.cfg.Clock.Now()
	if !s.drillFails.allow(ip, now) {
		s.fail(w, r, http.StatusNotFound, pb.ApiErrorCode_API_ERROR_CODE_NOT_FOUND)
		return
	}
	tok, ok := keyring.Bearer(r.Header.Get("Authorization"))
	if !ok || s.cfg.Drill == nil || !s.cfg.Drill.Match(tok) {
		s.fail(w, r, http.StatusNotFound, pb.ApiErrorCode_API_ERROR_CODE_NOT_FOUND)
		return
	}
	s.drillFails.refund(ip)
	q := r.URL.Query()
	player, err := drill.NewPlayer(q.Get("drill_id"), q.Get("bot_cohort"))
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, pb.ApiErrorCode_API_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	// 本文是空的 GuestLoginRequest；照訪客登入的上限讀掉，不解析。
	_ = http.NewResponseController(w).SetReadDeadline(now.Add(bodyReadTimeout))
	if _, err = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, maxBodyBytes)); err != nil {
		s.fail(w, r, http.StatusBadRequest, pb.ApiErrorCode_API_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	tok, exp, err := s.cfg.Signer.Sign(player, now)
	if err != nil {
		s.cfg.Logger.ErrorContext(r.Context(), "簽發憑證失敗", "err", err)
		s.fail(w, r, http.StatusInternalServerError, pb.ApiErrorCode_API_ERROR_CODE_INTERNAL)
		return
	}
	s.write(w, r, http.StatusOK, &pb.GuestLoginResponse{PlayerId: player, AccessToken: tok, ExpiresAt: exp.Unix()})
}
