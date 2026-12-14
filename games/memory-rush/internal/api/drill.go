package api

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
)

// drillFailsPerMin 是每個來源位址每分鐘可以失敗幾次演練登入（platform/opsmetrics/SPEC.md §3）。
const drillFailsPerMin = 10

// drillLabel 是演練編號與族群的格式（SPEC §3；演練登入不收空字串）。
var drillLabel = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// accessClaims 是登入 token：平台欄位加演練身分。演練身分只由演練登入簽進去；訪客登入兩欄都是空的，JSON 裡也不出現。
type accessClaims struct {
	session.Claims
	Drill  string `json:"drl,omitempty"`
	Cohort string `json:"coh,omitempty"`
}

// drillLogin 是 bot 的演練登入（protocol.md §4）：POST /v1/auth/drill?drill_id=<演練>&bot_cohort=<族群>，
// `Authorization: Bearer <演練憑證>`，本文與回應和訪客登入相同；簽出的工作階段帶演練身分，配對時自成一組，統計算成那個演練的 bot。
//
// 憑證缺少、錯誤、不是 POST、或沒開演練登入，回應都和 /v1/ 底下不存在的路徑一樣（404），並計入失敗上限；
// 失敗到上限的來源連正確的憑證也擋，回應同樣是 404（回 429 就等於說這個路徑存在）。憑證對了才看演練編號與族群的格式。
// 計次是先扣一次再比對、對了才退回：先看額度、錯了才扣的話，同時送來的請求都會在扣次之前通過檢查（L-908）。
// 憑證的比較方式與營運金鑰相同（opsmetrics.Keys）。日誌不記 Authorization。
func (s *Server) drillLogin(w http.ResponseWriter, r *http.Request) {
	ip, now := s.clientIP(r), s.cfg.Clock.Now()
	notFound := func() { s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND) }
	if !s.drillFails.allow(ip, now) {
		notFound()
		return
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.Method != http.MethodPost || !ok || s.cfg.Drill == nil || !s.cfg.Drill.Match(tok) {
		notFound()
		return
	}
	s.drillFails.refund(ip)
	q := r.URL.Query()
	drill, cohort := q.Get("drill_id"), q.Get("bot_cohort")
	if !drillLabel.MatchString(drill) || !drillLabel.MatchString(cohort) {
		s.fail(w, r, pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT)
		return
	}
	var req pb.GuestLoginRequest
	if !s.decode(w, r, &req) {
		return
	}
	name := session.DisplayName(req.GetDisplayName(), ids.Uint64())
	s.issue(w, r, store.Player{ID: ids.UUID(), Name: name, Drill: drill, Cohort: cohort})
}
