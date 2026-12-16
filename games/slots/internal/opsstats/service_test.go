package opsstats

import (
	"math/big"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

func rat(t *testing.T, s string) *big.Rat {
	t.Helper()
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		t.Fatalf("分數 %q 解不開", s)
	}
	return r
}

// valueFields 是三個值訊息的每一個欄位，寫成「訊息名.欄位名」（SPEC §9 第 2 項）。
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

// 驗收 S9：Describe 回報遊戲本身、每個（版本, 款式）的理論 RTP 與 σ²、每個欄位的來源。
func TestDescribe(t *testing.T) {
	variants := []Variant{
		{Title: "neon-orchard", Version: "rtp96", RTP: big.NewRat(24, 25), Variance: rat(t, "137338633/15187500"), Report: "games/slots/titles/neon-orchard/math-report.md"},
		{Title: "neon-quarry", Version: "rtp94", RTP: big.NewRat(47, 50), Report: "games/slots/titles/neon-quarry/math-report.md"},
	}
	started := noon.Add(-time.Hour)
	d := NewService(newJournal("b7", 0), "b7", started, variants).Describe()
	if d.GetGameId() != "slots" || d.GetDisplayName() == "" || d.GetBuildVersion() != "b7" || d.GetStartedAtUnixMs() != ms(started) ||
		d.GetInterfaceVersion() != 1 || d.GetSettlementScope() != pb.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER {
		t.Fatalf("遊戲本身的欄位不對：%v", d)
	}
	rtps := d.GetTheoreticalRtps()
	if len(rtps) != 2 {
		t.Fatalf("每個（版本, 款式）一筆，得 %d", len(rtps))
	}
	orchard, quarry := rtps[0], rtps[1]
	if orchard.GetBetType() != "neon-orchard" || orchard.GetRtpVersion() != "rtp96" || orchard.GetRtp() != 0.96 ||
		orchard.PayoutVariancePerUnit == nil || orchard.GetPayoutVariancePerUnit() != 137338633.0/15187500.0 || orchard.GetMathReportPath() == "" {
		t.Fatalf("neon-orchard rtp96：%v", orchard)
	}
	if quarry.GetBetType() != "neon-quarry" || quarry.GetRtp() != 0.94 || quarry.PayoutVariancePerUnit != nil {
		t.Fatalf("數學報告沒有 σ² 時不帶（後台不畫容許帶）：%v", quarry)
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
		if len(seen[f]) == 0 {
			t.Errorf("欄位 %s 沒有來源", f)
		}
		kinds := map[pb.SourceKind]bool{}
		for _, s := range seen[f] {
			kinds[s.GetKind()] = true
		}
		if kinds[pb.SourceKind_SOURCE_KIND_NOT_PROVIDED] && len(kinds) > 1 {
			t.Errorf("欄位 %s 同時標了沒提供與有實作", f)
		}
	}
	for _, f := range []string{"OperationsValues.ledger_wager_total", "OperationsValues.ledger_payout_total", "OperationsValues.ledger_refund_total"} {
		for _, s := range seen[f] {
			if s.GetKind() != pb.SourceKind_SOURCE_KIND_LEDGER_QUERY {
				t.Errorf("%s 是帳本那一側，來源種類要是 LEDGER_QUERY，得 %s", f, s.GetKind())
			}
		}
	}
	// 老虎機每一列都帶回報總額（第五款有收集條，SPEC §6.1）：有預設值的欄位，帶的遊戲要列來源（SPEC §6）。
	if len(seen["EconomyValues.return_total"]) == 0 {
		t.Error("每一列都帶回報總額，要列它的來源")
	}
	for _, f := range []string{"EconomyValues.wager_total", "EconomyValues.payout_total", "EconomyValues.return_total", "EconomyValues.refund_total", "OperationsValues.duplicate_settlements"} {
		for _, s := range seen[f] {
			if s.GetKind() != pb.SourceKind_SOURCE_KIND_STORE_QUERY {
				t.Errorf("%s 是結算紀錄那一側，來源種類要是 STORE_QUERY，得 %s", f, s.GetKind())
			}
		}
	}
}

// 驗收 S9：標了沒提供的欄位在每一列都不帶值（後台顯示「無資料」而不是 0）。
func TestNotProvidedFieldsAreAbsent(t *testing.T) {
	j := newJournal("b1", 0)
	recordAll(j, amountData())
	fields := valueFields()
	var absent []protoreflect.FieldDescriptor
	for _, s := range NewService(j, "b1", noon, nil).Describe().GetMetricSources() {
		if s.GetKind() == pb.SourceKind_SOURCE_KIND_NOT_PROVIDED {
			absent = append(absent, fields[s.GetField()])
		}
	}
	res := query(t, j, both(minutes, groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE)))
	values := make([]protoreflect.Message, 0, len(res.GetEconomyRows())+len(res.GetOperationsRows()))
	for _, r := range res.GetEconomyRows() {
		values = append(values, r.GetValues().ProtoReflect())
	}
	for _, r := range res.GetOperationsRows() {
		values = append(values, r.GetValues().ProtoReflect())
	}
	if len(values) == 0 {
		t.Fatal("沒有列可以檢查")
	}
	for _, v := range values {
		for _, f := range absent {
			if f.ContainingMessage() == v.Descriptor() && v.Has(f) {
				t.Fatalf("%s 標了沒提供，列裡卻有值", f.FullName())
			}
		}
	}
}

// 驗收 S9：σ² 從已提交的數學報告讀，依版本雜湊對到每個版本；雜湊對不上（資料改了、報告沒重產）就不帶。
func TestVariancesComeFromTheMathReport(t *testing.T) {
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range cat.Titles() {
		hashes := map[string][32]byte{}
		for _, v := range title.Versions {
			hashes[v.ID] = v.Hash
		}
		got := Variances(titles.Reports, title.Model.ID, hashes)
		for id := range hashes {
			if got[id] == nil || got[id].Sign() <= 0 {
				t.Errorf("%s %s 讀不到 σ²", title.Model.ID, id)
			}
		}
		if title.Model.ID == "neon-orchard" && got["rtp96"].Cmp(rat(t, "137338633/15187500")) != 0 {
			t.Errorf("neon-orchard rtp96 的 σ² 是 %v，報告寫的是 137338633/15187500", got["rtp96"])
		}
		// 有收集條的款式：σ² 是每局回報的（game-rules §17、neon-hive §7），不是路數贏分的 14761941851012653/379687500000000。
		if title.Model.ID == "neon-hive" && got["rtp96"].Cmp(rat(t, "14787006361412653/379687500000000")) != 0 {
			t.Errorf("neon-hive rtp96 的 σ² 是 %v，應為回報的變異數 14787006361412653/379687500000000", got["rtp96"])
		}
		for id, h := range hashes {
			h[0] ^= 0xff
			if v := Variances(titles.Reports, title.Model.ID, map[string][32]byte{id: h}); v[id] != nil {
				t.Errorf("%s %s 的雜湊對不上，不得帶 σ²", title.Model.ID, id)
			}
		}
	}
	if v := Variances(titles.Reports, "no-such-title", map[string][32]byte{"rtp96": {}}); len(v) != 0 {
		t.Fatalf("沒有報告的款式不帶 σ²，得 %v", v)
	}
}

// 驗收 S10：回應與 Describe 裡沒有玩家編號、局號。
func TestResponsesCarryNoPlayerOrRoundIDs(t *testing.T) {
	j := newJournal("b1", 0)
	spins := amountData()
	recordAll(j, spins)
	svc := NewService(j, "b1", noon, nil)
	all := groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID,
		pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BUILD_VERSION, pb.Dimension_DIMENSION_BET_TYPE)
	text := make([]string, 0, 2)
	for _, m := range []proto.Message{svc.Describe(), query(t, j, both(minutes, all))} {
		b, err := protojson.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		text = append(text, string(b))
	}
	joined := strings.Join(text, "\n")
	for _, s := range spins {
		uuid := s.player[strings.LastIndex(s.player, ".")+1:]
		for _, secret := range []string{s.player, uuid, s.id, strings.ReplaceAll(s.id, "-", "")} {
			if strings.Contains(joined, secret) {
				t.Fatalf("回應裡出現玩家編號或局號 %q", secret)
			}
		}
	}
}

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// journalBudget 是統計紀錄塞滿時可以用的堆積。容器的 GOMEMLIMIT 是 96 MiB：記憶體儲存 48 MiB
// （app 的 TestMemoryStoreFitsTheContainer），統計紀錄 13 MiB，其餘留給連線與執行環境。
const journalBudget = 13 << 20

// 驗收 S11：寫到上限的兩倍（中間丟掉最舊的塊），每局都是新玩家（最壞情況：玩家很多也不能讓紀錄長出上限以外的東西）。
func TestJournalFitsItsBudget(t *testing.T) {
	base := liveHeap()
	j := newJournal("b1", 0)
	for n := 0; n < 2*DefaultLimit/3; n++ {
		p := "6f1c2a3b-0000-4000-8000-" + strings.Repeat("0", 4) + big.NewInt(int64(n)).Text(16)
		spin{player: p, title: "neon-orchard", version: "rtp96", id: rid(n), at: hms(0, 0), bet: 1, win: 1}.record(j)
	}
	used := liveHeap() - base
	runtime.KeepAlive(j)
	t.Logf("統計紀錄塞滿：%.1f MiB（預算 %d MiB），丟掉 %d 筆", float64(used)/(1<<20), journalBudget>>20, j.Dropped())
	if used > journalBudget {
		t.Fatalf("統計紀錄用了 %.1f MiB，超過預算 %d MiB", float64(used)/(1<<20), journalBudget>>20)
	}
	if j.Dropped() == 0 {
		t.Fatal("寫到上限的兩倍，應該丟過最舊的塊")
	}
}

// 超過上限時整塊丟掉最舊的紀錄，留下的照舊查得到；Describe 寫明丟了幾筆。
func TestJournalDropsTheOldestChunk(t *testing.T) {
	j := newJournal("b1", 2*chunkSize)
	for n := range 3 * chunkSize {
		s := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(n), at: hms(0, 0).Add(time.Duration(n) * 100 * time.Millisecond), bet: 1} // 共約 20 分鐘
		j.Record(s.player, s.round(), nil)
	}
	if j.Dropped() != chunkSize {
		t.Fatalf("應該丟掉一塊（%d 筆），得 %d", chunkSize, j.Dropped())
	}
	res := query(t, j, func(r *pb.QueryStatsRequest) { r.ToUnixMs = ms(hms(30, 0)) })
	if got := only(t, res).GetSettlements(); got != 2*chunkSize {
		t.Fatalf("留下 %d 筆，查到 %d", 2*chunkSize, got)
	}
	// 最舊的一塊是前 4096 局（前 409.6 秒）：12:00–12:06 一局都不剩。
	if early := query(t, j, func(r *pb.QueryStatsRequest) { r.ToUnixMs = ms(hms(6, 0)) }); len(early.GetEconomyRows()) != 0 {
		t.Fatalf("丟掉的應該是最舊的那一塊，12:00–12:06 還有 %v", early.GetEconomyRows())
	}
	for _, s := range NewService(j, "b1", noon, nil).Describe().GetMetricSources() {
		if s.GetKind() != pb.SourceKind_SOURCE_KIND_NOT_PROVIDED && !strings.Contains(s.GetDescription(), "4096") {
			t.Fatalf("%s 的說明要寫明丟掉了幾筆：%s", s.GetField(), s.GetDescription())
		}
	}

	// 丟塊不拆開同一局：一次寫入（一局與它的分錄）一定在同一塊，丟掉時一起丟，對帳不出現假差額（SPEC §6.3）。
	// 第 0 局有贏分（3 筆），其餘沒有（每局 2 筆）：第 2,047 局的結算紀錄剛好落在第一塊的最後一格。
	j = newJournal("b1", chunkSize)
	for n := range chunkSize {
		s := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(n), at: hms(0, 0).Add(time.Duration(n) * 100 * time.Millisecond), bet: 10}
		if n == 0 {
			s.win = 25
		}
		s.record(j)
	}
	if j.Dropped() == 0 {
		t.Fatal("上限一塊、寫了兩塊多，應該丟過")
	}
	if d := reconcile(t, j); len(d) != 0 {
		t.Fatalf("丟塊之後三個對帳差額要逐桶為 0（押注、派彩、退款），得 %v", d)
	}
	if got := only(t, query(t, j, nil)).GetSettlements(); got == 0 {
		t.Fatal("最後一塊應該留著最近的局")
	}
}
