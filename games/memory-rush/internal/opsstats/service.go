package opsstats

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// displayName 是給人看的遊戲名稱。
const displayName = "搶記憶體"

// mathReportPath 是理論 RTP 與變異數的出處：數學報告（由 cmd/mathreport 從規則數值重算，L1 比對；推導在 game-rules §10）。
const mathReportPath = "games/memory-rush/docs/math-report.md"

// Service 回答 Describe 與 QueryStats。
type Service struct {
	reader  Reader
	build   string
	started time.Time
}

// NewService 建立統計服務；build 是這個行程的部署版本（和寫進紀錄的是同一個）。
func NewService(r Reader, build string, started time.Time) *Service {
	return &Service{reader: r, build: build, started: started}
}

// Describe 回報遊戲本身、理論 RTP 與每個欄位的來源（SPEC §9 第 2 項）。
// rtp_version 就是 rules_version（裁決 M-01 第 3 點）；下注種類是五種目標，每單位押注的派彩分佈各自不同（SPEC §6.1）。
func (s *Service) Describe() *pb.DescribeResponse {
	out := &pb.DescribeResponse{
		GameId: GameID, DisplayName: displayName, BuildVersion: s.build, StartedAtUnixMs: s.started.UnixMilli(),
		InterfaceVersion: InterfaceVersion, SettlementScope: pb.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER,
		MetricSources: sources(),
	}
	version := strconv.Itoa(rules.RulesVersion)
	for k := rules.Kind(1); k <= rules.NumKinds; k++ {
		rtp, variance := theory(k)
		out.TheoreticalRtps = append(out.TheoreticalRtps, &pb.TheoreticalRtp{
			RtpVersion: version, BetType: opsrec.BetType(k), Rtp: rtp, PayoutVariancePerUnit: proto.Float64(variance), MathReportPath: mathReportPath,
		})
	}
	return out
}

// theory 是一種目標每單位押注的理論 RTP 與派彩變異數（game-rules §10）：派彩只有兩種結果，
// 機率 p 拿到 M 倍、否則 0，所以 RTP = M·p、Var = M²·p − RTP²。翻新貨的 p 再乘上不是假貨的機率。從規則數值精確算出。
func theory(k rules.Kind) (rtp, variance float64) {
	spec := rules.Kinds[k]
	p := big.NewRat(int64(spec.KillPPM), 1_000_000)
	if k == rules.KindRefurb {
		p.Mul(p, big.NewRat(1_000_000-rules.RefurbFakePPM, 1_000_000))
	}
	m := new(big.Rat).SetUint64(spec.Multiplier)
	r := new(big.Rat).Mul(m, p)
	v := new(big.Rat).Mul(new(big.Rat).Mul(m, m), p)
	v.Sub(v, new(big.Rat).Mul(r, r))
	rtp, _ = r.Float64()
	variance, _ = v.Float64()
	return rtp, variance
}

// Query 回答 QueryStats（opsmetrics.Backend）；請求本身的錯誤是 *opsmetrics.Error，讀不到資料是一般錯誤（外殼回 503）。
// ex 是外殼依監聽的範圍給的排除條件：backoffice 範圍排除 drill_id 為空的紀錄，在累加與列數上限之前。
func (s *Service) Query(ctx context.Context, req *pb.QueryStatsRequest, ex opsmetrics.Exclusion) (*pb.QueryStatsResponse, error) {
	return s.query(ctx, req, ex.EmptyDrill())
}

// query 是 Query 的本體；emptyDrill 單獨傳，測試才量得到「在累加與列數上限之前」排除（Exclusion 只有外殼建得出來）。
func (s *Service) query(ctx context.Context, req *pb.QueryStatsRequest, emptyDrill bool) (*pb.QueryStatsResponse, error) {
	p, verr := validate(req)
	if verr != nil {
		return nil, verr
	}
	p.emptyDrill = emptyDrill
	res, err := run(ctx, s.reader, p)
	if err != nil {
		var e *opsmetrics.Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, fmt.Errorf("query stats: %w", err)
	}
	return res, nil
}
