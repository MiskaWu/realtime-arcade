package opsstats

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// valueFields 是三個值訊息的每一個欄位，寫成「訊息名.欄位名」（SPEC §9 第 2 項），用反射列，不手抄。
func valueFields() map[string]protoreflect.FieldDescriptor {
	out := map[string]protoreflect.FieldDescriptor{}
	for _, m := range []proto.Message{&pb.EconomyValues{}, &pb.OperationsValues{}, &pb.ClientValues{}} {
		d := m.ProtoReflect().Descriptor()
		for i := range d.Fields().Len() {
			f := d.Fields().Get(i)
			out[string(d.Name())+"."+string(f.Name())] = f
		}
	}
	return out
}

// 驗收 S10：Describe 回報遊戲本身、三區的理論 R 與 σ²（等於 game-rules §7.3）、每個欄位的來源。
func TestDescribe(t *testing.T) {
	t.Parallel()
	started := noon.Add(-time.Hour)
	d := NewService(NewJournal("b7", 0, time.Now, FromPlayerID{}), "b7", started).Describe()
	if d.GetGameId() != "baccarat" || d.GetDisplayName() == "" || d.GetBuildVersion() != "b7" || d.GetStartedAtUnixMs() != ms(started) ||
		d.GetInterfaceVersion() != 1 || d.GetSettlementScope() != pb.SettlementScope_SETTLEMENT_SCOPE_SHARED_ROUND {
		t.Fatalf("遊戲本身的欄位不對：%v", d)
	}
	want := map[string]struct{ rtp, variance float64 }{ // game-rules §7.3，照抄規格（不經 rules 套件）
		"player": {19283843717413.0 / 19524993263685.0, 0.904691489387},
		"banker": {10732465128097.0 / 10847218479825.0, 0.860018866805},
		"tie":    {619306544887.0 / 723147898655.0, 6.974206091623},
	}
	rtps := d.GetTheoreticalRtps()
	if len(rtps) != rules.NumAreas {
		t.Fatalf("三區各一筆，得 %d", len(rtps))
	}
	for _, r := range rtps {
		w, ok := want[r.GetBetType()]
		if !ok || r.GetRtpVersion() != "baccarat-r1" || r.GetRtp() != w.rtp || r.PayoutVariancePerUnit == nil ||
			r.GetPayoutVariancePerUnit() != w.variance || r.GetMathReportPath() == "" {
			t.Errorf("理論值 %v，應為 RTP %v、σ² %v、版本 baccarat-r1", r, w.rtp, w.variance)
		}
	}

	fields := valueFields()
	seen := map[string][]*pb.MetricSource{}
	for _, s := range d.GetMetricSources() {
		if _, ok := fields[s.GetField()]; !ok {
			t.Fatalf("來源 %q 不是三個值訊息的欄位", s.GetField())
		}
		seen[s.GetField()] = append(seen[s.GetField()], s)
		if s.GetDescription() == "" || s.GetCodePath() == "" {
			t.Fatalf("來源 %s 要有說明與程式路徑", s.GetField())
		}
		if s.GetKind() != pb.SourceKind_SOURCE_KIND_NOT_PROVIDED && s.GetQuery() == "" {
			t.Fatalf("有實作的來源 %s 要貼查詢原文", s.GetField())
		}
	}
	for _, f := range opsmetrics.SourceFields() { // 有預設值的欄位（SPEC §6，例如回報總額）不用列來源
		kinds := map[pb.SourceKind]bool{}
		for _, s := range seen[f] {
			kinds[s.GetKind()] = true
		}
		if len(kinds) == 0 {
			t.Errorf("欄位 %s 沒有來源", f)
		}
		if kinds[pb.SourceKind_SOURCE_KIND_NOT_PROVIDED] && len(kinds) > 1 {
			t.Errorf("欄位 %s 同時標了沒提供與有實作", f)
		}
	}
	kindsOf := func(f string) map[pb.SourceKind]bool {
		out := map[pb.SourceKind]bool{}
		for _, s := range seen[f] {
			out[s.GetKind()] = true
		}
		return out
	}
	for _, f := range []string{"OperationsValues.ledger_wager_total", "OperationsValues.ledger_payout_total", "OperationsValues.ledger_refund_total"} {
		if k := kindsOf(f); len(k) != 1 || !k[pb.SourceKind_SOURCE_KIND_LEDGER_QUERY] {
			t.Errorf("%s 是帳本那一側，來源種類只能是 LEDGER_QUERY，得 %v", f, k)
		}
	}
	for _, f := range []string{"EconomyValues.wager_total", "EconomyValues.payout_total", "OperationsValues.duplicate_settlements", "OperationsValues.rounds"} {
		if k := kindsOf(f); len(k) != 1 || !k[pb.SourceKind_SOURCE_KIND_STORE_QUERY] {
			t.Errorf("%s 是結算紀錄那一側，來源種類只能是 STORE_QUERY，得 %v", f, k)
		}
	}
	// 作廢局不存注：refund_total 至少一筆 LEDGER_QUERY，後台才會標「不是獨立對帳」（SPEC §6.3）。
	if !kindsOf("EconomyValues.refund_total")[pb.SourceKind_SOURCE_KIND_LEDGER_QUERY] {
		t.Error("refund_total 要有一筆 SOURCE_KIND_LEDGER_QUERY")
	}
	for _, f := range []string{"OperationsValues.distinct_players", "OperationsValues.online_peak", "OperationsValues.bet_ack_latency", "OperationsValues.client", "ClientValues.reports"} {
		if k := kindsOf(f); !k[pb.SourceKind_SOURCE_KIND_NOT_PROVIDED] {
			t.Errorf("%s 這一版沒提供，得 %v", f, k)
		}
	}
}

// 驗收 S10：標了沒提供的欄位在每一列都不帶值（後台顯示「無資料」而不是 0）。
func TestNotProvidedFieldsAreAbsent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.settle(hms(0, 30), rules.Tie, f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", bob, rules.AreaTie, 20))
	fields := valueFields()
	var absent []protoreflect.FieldDescriptor
	for _, s := range NewService(f.j, "b1", noon).Describe().GetMetricSources() {
		if s.GetKind() == pb.SourceKind_SOURCE_KIND_NOT_PROVIDED {
			absent = append(absent, fields[s.GetField()])
		}
	}
	res := f.query(both(minutes, groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE)))
	values := make([]protoreflect.Message, 0, len(res.GetEconomyRows())+len(res.GetOperationsRows()))
	for _, r := range res.GetEconomyRows() {
		values = append(values, r.GetValues().ProtoReflect())
	}
	for _, r := range res.GetOperationsRows() {
		values = append(values, r.GetValues().ProtoReflect())
	}
	if len(values) == 0 || len(absent) == 0 {
		t.Fatalf("沒有列（%d）或沒有標沒提供的欄位（%d）可以檢查", len(values), len(absent))
	}
	for _, v := range values {
		for _, fd := range absent {
			if fd.ContainingMessage() == v.Descriptor() && v.Has(fd) {
				t.Fatalf("%s 標了沒提供，列裡卻有值", fd.FullName())
			}
		}
	}
}
