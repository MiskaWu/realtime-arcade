package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/ids"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
	"github.com/MiskaWu/realtime-arcade/platform/session"
	"github.com/MiskaWu/realtime-arcade/platform/sourcelimit"
)

// drillFailsPerMin 是每個來源每分鐘可以失敗幾次演練登入（platform/opsmetrics/SPEC.md §3）。
// 來源和訪客登入相同（protocol.md §5）：IPv4 一個位址、IPv6 一個 /64，在同一個 /64 裡換位址換不到新的額度。
const drillFailsPerMin = 10

// drillFailSources 是演練登入失敗表最多記幾個來源；和訪客登入的表同一個量級（platform/sourcelimit README 的建議值）。
const drillFailSources = 10_000

// NewDrillFails 建立演練登入失敗的每來源上限，放進 Config.DrillFails。
func NewDrillFails() (*sourcelimit.Rate, error) {
	r, err := sourcelimit.NewRate(sourcelimit.RateConfig{Burst: drillFailsPerMin, Per: time.Minute, MaxKeys: drillFailSources})
	if err != nil {
		return nil, fmt.Errorf("建立演練登入的失敗上限: %w", err)
	}
	return r, nil
}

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
// 每一次都先扣一個、憑證對了才退回（platform/sourcelimit 的 Refund）：查和扣在同一次取鎖完成，
// 同時送來的錯憑證不會在扣之前一起通過（lessons L-104、L-908）。成功的演練登入不扣訪客登入的額度（SPEC §3 只限失敗）。
// 憑證的比較方式與營運金鑰相同（opsmetrics.Keys）。日誌不記 Authorization。
func (s *Server) drillLogin(w http.ResponseWriter, r *http.Request) {
	ip, now := s.clientIP(r), s.cfg.Clock.Now()
	notFound := func() { s.fail(w, r, pb.ErrorCode_ERROR_CODE_NOT_FOUND) }
	if s.cfg.Drill == nil { // 沒開演練登入（New 在沒給失敗上限時也會關掉）：沒有憑證可猜，不用計次
		notFound()
		return
	}
	if !s.cfg.DrillFails.Allow(ip, now) {
		notFound()
		return
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.Method != http.MethodPost || !ok || !s.cfg.Drill.Match(tok) {
		notFound()
		return
	}
	s.cfg.DrillFails.Refund(ip, now)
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
