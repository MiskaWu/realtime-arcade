package opsstats

import (
	"errors"
	"math"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 驗收 T11：五種目標各一列理論 RTP 0.96 與 game-rules §10 的變異數；metric_sources 涵蓋三個訊息的每一個欄位。
func TestDescribe(t *testing.T) {
	d := NewService(amountStore(t), "b1", noon).Describe()
	if d.GetGameId() != GameID || d.GetBuildVersion() != "b1" || d.GetStartedAtUnixMs() != ms(noon) || d.GetInterfaceVersion() != InterfaceVersion ||
		d.GetSettlementScope() != pb.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER || d.GetDisplayName() == "" {
		t.Errorf("基本欄位：%v", d)
	}
	want := map[string]float64{"memory-card": 0.9984, "memory-module": 3.8784, "ssd": 8.6784, "refurb": 27.8784, "gpu-boss": 95.0784}
	if len(d.GetTheoreticalRtps()) != len(want) {
		t.Fatalf("理論 RTP 應有 %d 列，得 %d", len(want), len(d.GetTheoreticalRtps()))
	}
	for _, r := range d.GetTheoreticalRtps() {
		v, ok := want[r.GetBetType()]
		if !ok || r.GetRtpVersion() != "1" || math.Abs(r.GetRtp()-0.96) > 1e-12 || r.PayoutVariancePerUnit == nil ||
			math.Abs(r.GetPayoutVariancePerUnit()-v) > 1e-9 || r.GetMathReportPath() == "" {
			t.Errorf("理論 RTP 列不符：%v（變異數應為 %v）", r, v)
		}
	}
	covered := map[string]pb.SourceKind{}
	for _, s := range d.GetMetricSources() {
		if s.GetDescription() == "" || s.GetCodePath() == "" {
			t.Errorf("來源要有說明與程式路徑：%v", s)
		}
		if s.GetKind() != pb.SourceKind_SOURCE_KIND_NOT_PROVIDED && s.GetQuery() == "" {
			t.Errorf("有實作的欄位要附查詢文字：%v", s)
		}
		covered[s.GetField()] = s.GetKind()
	}
	for _, m := range []protoreflect.MessageDescriptor{
		(&pb.EconomyValues{}).ProtoReflect().Descriptor(), (&pb.OperationsValues{}).ProtoReflect().Descriptor(), (&pb.ClientValues{}).ProtoReflect().Descriptor(),
	} {
		for i := range m.Fields().Len() {
			name := string(m.Name()) + "." + string(m.Fields().Get(i).Name())
			if _, ok := covered[name]; !ok {
				t.Errorf("metric_sources 缺 %s", name)
			}
		}
	}
	// 最小集合的欄位都要有實作；跨場的欄位這次不提供（裁決 M-01 第 6 點 (f)）。
	for _, f := range []string{
		"EconomyValues.wager_total", "EconomyValues.payout_total", "EconomyValues.refund_total", "EconomyValues.distinct_players",
		"OperationsValues.rounds", "OperationsValues.duplicate_settlements", "OperationsValues.ledger_wager_total", "OperationsValues.ledger_payout_total", "OperationsValues.ledger_refund_total",
	} {
		if covered[f] == pb.SourceKind_SOURCE_KIND_NOT_PROVIDED {
			t.Errorf("%s 應有實作", f)
		}
	}
	for _, f := range []string{"OperationsValues.distinct_players", "OperationsValues.online_peak", "OperationsValues.schedule_lateness", "OperationsValues.client"} {
		if covered[f] != pb.SourceKind_SOURCE_KIND_NOT_PROVIDED {
			t.Errorf("%s 這次不提供，應標 NOT_PROVIDED", f)
		}
	}
}

// 驗收 T12：回應裡找不到玩家編號、場次編號與補位 bot 的內部鍵。
func TestResponsesDoNotLeakIdentity(t *testing.T) {
	g := amountGame()
	s := storeOf(t, g)
	svc := NewService(s, "b1", noon)
	all := groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID,
		pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BUILD_VERSION, pb.Dimension_DIMENSION_BET_TYPE)
	res, err := svc.Query(t.Context(), request(both(minutes, all)), opsmetrics.Exclusion{})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []interface{ ProtoReflect() protoreflect.Message }{res, svc.Describe()} {
		b, err := protojson.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{g.m.ID, g.m.Players[0].PlayerID, "fill:"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("回應裡出現了 %q", secret)
			}
		}
	}
}

// 讀不到資料時回一般錯誤（HTTP 層轉成 503），不是請求本身有錯。
func TestQueryReportsStoreFailure(t *testing.T) {
	_, err := NewService(failingReader{}, "b1", noon).Query(t.Context(), request(nil), opsmetrics.Exclusion{})
	var e *opsmetrics.Error
	if err == nil || errors.As(err, &e) {
		t.Fatalf("資料庫掛掉時應回一般錯誤，得 %v", err)
	}
}
