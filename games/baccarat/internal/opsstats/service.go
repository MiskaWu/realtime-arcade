package opsstats

import (
	"context"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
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
	bound   bounder // 完整界線的做法（boundary.go）；性質測試換成錯誤的做法
	step    func()  // 只有測試設：取完快照、算界線之前呼叫，在讀取點與回應之間插入寫入與別的查詢
}

// NewService 建立統計服務。
func NewService(j *Journal, build string, started time.Time) *Service {
	return &Service{journal: j, build: build, started: started, bound: &memBound{}}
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

// Query 回答 QueryStats（opsmetrics.Backend）；錯誤一律是 *opsmetrics.Error。外殼已經驗過金鑰、本文與範圍，
// 這裡照 SPEC §3、§4 驗欄位，並在累加與列數上限之前套用排除條件。
func (s *Service) Query(_ context.Context, req *pb.QueryStatsRequest, ex opsmetrics.Exclusion) (*pb.QueryStatsResponse, error) {
	return s.query(req, ex.EmptyDrill())
}

// query 是 Query 的本體；emptyDrill 為真時排除演練編號為空的紀錄（真人與補位 bot）。
func (s *Service) query(req *pb.QueryStatsRequest, emptyDrill bool) (*pb.QueryStatsResponse, error) {
	p, err := validate(req)
	if err != nil {
		return nil, err
	}
	p.emptyDrill = emptyDrill
	// 回報過的最大界線在取快照之前讀（memBound 的說明）；資料與界線出自同一份快照（SPEC §4 性質 3）。
	prior := s.bound.before()
	v := s.journal.snapshot()
	if s.step != nil {
		s.step()
	}
	res, err := run(v, p)
	if err != nil {
		return nil, err
	}
	res.CompleteUntilUnixMs = s.bound.bound(s.journal, &v, prior)
	return res, nil
}
