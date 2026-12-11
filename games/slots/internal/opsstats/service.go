package opsstats

import (
	"context"
	"math/big"
	"time"

	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// displayName 是給人看的遊戲名稱。
const displayName = "老虎機"

// Variant 是一個（RTP 版本, 款式）：下注種類就是款式 id（SPEC §6.1：同一組內每單位押注的派彩分佈相同）。
type Variant struct {
	Title    string   // 款式 id，也是 bet_type
	Version  string   // RTP 版本 id
	RTP      *big.Rat // 款式資料的宣告值（載入時已核對等於理論值）
	Variance *big.Rat // 整轉（含觸發的免費遊戲）每單位總押注的派彩變異數；nil = 數學報告沒有（不畫容許帶）
	Report   string   // repo 內數學報告的路徑
}

// Service 回答 Describe 與 QueryStats。
type Service struct {
	journal  *Journal
	build    string
	started  time.Time
	variants []Variant
	step     func() // 讀完快照之後、算回應之前呼叫：測試在這個間隙寫入（SPEC §9 的步驟鉤子），平常什麼都不做
}

// NewService 建立統計服務；variants 是這次載入的每一款的每一個版本。
func NewService(j *Journal, build string, started time.Time, variants []Variant) *Service {
	return &Service{journal: j, build: build, started: started, variants: variants, step: func() {}}
}

// Describe 回報遊戲本身、理論 RTP 與每個欄位的來源（SPEC §9 第 2 項）。
func (s *Service) Describe() *pb.DescribeResponse {
	out := &pb.DescribeResponse{
		GameId: GameID, DisplayName: displayName, BuildVersion: s.build, StartedAtUnixMs: s.started.UnixMilli(),
		InterfaceVersion: InterfaceVersion, SettlementScope: pb.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER,
		MetricSources: sources(s.journal.Dropped()),
	}
	for _, v := range s.variants {
		rtp, _ := v.RTP.Float64()
		t := &pb.TheoreticalRtp{RtpVersion: v.Version, BetType: v.Title, Rtp: rtp, MathReportPath: v.Report}
		if v.Variance != nil && v.Variance.Sign() > 0 {
			f, _ := v.Variance.Float64()
			t.PayoutVariancePerUnit = proto.Float64(f)
		}
		out.TheoreticalRtps = append(out.TheoreticalRtps, t)
	}
	return out
}

// Query 回答 QueryStats（opsmetrics.Backend）；錯誤一律是 *opsmetrics.Error。
// ex 是外殼依監聽的範圍給的排除條件：backoffice 範圍排除 drill_id 為空的紀錄，在累加與列數上限之前。
// 資料在記憶體裡，查詢不會停住，所以不看 ctx。
func (s *Service) Query(_ context.Context, req *pb.QueryStatsRequest, ex opsmetrics.Exclusion) (*pb.QueryStatsResponse, error) {
	return s.query(req, ex.EmptyDrill())
}

// query 是 Query 的本體；emptyDrill 單獨傳，測試才量得到「在累加與列數上限之前」排除（Exclusion 只有外殼建得出來）。
func (s *Service) query(req *pb.QueryStatsRequest, emptyDrill bool) (*pb.QueryStatsResponse, error) {
	p, err := validate(req)
	if err != nil {
		return nil, err
	}
	p.emptyDrill = emptyDrill
	v := s.journal.snapshot()
	s.step()
	res, err := run(v, p)
	if err != nil {
		return nil, err
	}
	return res, nil
}
