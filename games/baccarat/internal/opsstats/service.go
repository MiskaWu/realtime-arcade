package opsstats

import (
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// displayName 是給人看的遊戲名稱。
const displayName = "百家樂"

// mathReport 是理論 RTP 與變異數的出處（game-rules §7.3；窮舉測試 TestRTPExhaustive 核對）。
const mathReport = "games/baccarat/docs/spec/game-rules.md"

// Service 回答 Describe 與 QueryStats。
type Service struct {
	journal *Journal
	build   string
	started time.Time
}

// NewService 建立統計服務。
func NewService(j *Journal, build string, started time.Time) *Service {
	return &Service{journal: j, build: build, started: started}
}

// Describe 回報遊戲本身、三區的理論 RTP 與 σ²、每個欄位的來源（SPEC §9 第 2 項）。
func (s *Service) Describe() *pb.DescribeResponse {
	out := &pb.DescribeResponse{
		GameId: GameID, DisplayName: displayName, BuildVersion: s.build, StartedAtUnixMs: s.started.UnixMilli(),
		InterfaceVersion: InterfaceVersion, SettlementScope: pb.SettlementScope_SETTLEMENT_SCOPE_SHARED_ROUND,
		MetricSources: sources(s.journal.Dropped()),
	}
	for a := rules.AreaPlayer; a <= rules.AreaTie; a++ {
		th, _ := rules.TheoryOf(a)
		out.TheoreticalRtps = append(out.TheoreticalRtps, &pb.TheoreticalRtp{
			RtpVersion: RTPVersion, BetType: betType(a), Rtp: float64(th.RTPNum) / float64(th.RTPDen),
			PayoutVariancePerUnit: proto.Float64(float64(th.VarianceE12) / 1e12), MathReportPath: mathReport,
		})
	}
	return out
}

// Query 回答 QueryStats；錯誤一律是 *Error。
func (s *Service) Query(req *pb.QueryStatsRequest) (*pb.QueryStatsResponse, error) {
	p, err := validate(req)
	if err != nil {
		return nil, err
	}
	res, err := run(s.journal.snapshot(), p)
	if err != nil {
		return nil, err
	}
	return res, nil
}
