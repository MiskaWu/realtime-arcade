package opsstats

import (
	"cmp"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 驗收 S2：不合 SPEC §4、§7 的請求一律拒絕，不回部分結果。
func TestQueryRejectsBadShapes(t *testing.T) {
	midnight := time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)
	day := 24 * time.Hour
	span := func(b pb.Bucket, from time.Time, d time.Duration) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, ms(from), ms(from.Add(d)) }
	}
	filter := func(f *pb.DimensionFilter) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Filter = f }
	}
	const invalid, tooLarge = pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, pb.ErrorCode_ERROR_CODE_RANGE_TOO_LARGE
	cases := []struct {
		name string
		mod  func(*pb.QueryStatsRequest)
		code pb.ErrorCode
	}{
		{"起點沒對齊分鐘", func(r *pb.QueryStatsRequest) { r.FromUnixMs++ }, invalid},
		{"終點沒對齊分鐘", func(r *pb.QueryStatsRequest) { r.ToUnixMs-- }, invalid},
		{"小時桶沒對齊小時", span(pb.Bucket_BUCKET_HOUR, hms(30, 0), time.Hour), invalid},
		{"日桶對齊 UTC 午夜而不是台北午夜", span(pb.Bucket_BUCKET_DAY, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), day), invalid},
		{"起點等於終點", span(pb.Bucket_BUCKET_ALL, noon, 0), invalid},
		{"起點晚於終點", span(pb.Bucket_BUCKET_ALL, noon, -time.Minute), invalid},
		{"分鐘桶超過一天", span(pb.Bucket_BUCKET_MINUTE, midnight, day+time.Minute), tooLarge},
		{"小時桶超過 31 天", span(pb.Bucket_BUCKET_HOUR, midnight, 31*day+time.Hour), tooLarge},
		{"日桶超過 366 天", span(pb.Bucket_BUCKET_DAY, midnight, 367*day), tooLarge},
		{"整段超過 366 天", span(pb.Bucket_BUCKET_ALL, midnight, 366*day+time.Minute), tooLarge},
		// 兩端都對齊分鐘、差值超過 int64：相減之前就要擋下，否則差值變負數而通過上限（分鐘桶接著配置時 panic）。
		{"兩端在極端值（分鐘桶）", extremes(pb.Bucket_BUCKET_MINUTE), invalid},
		{"兩端在極端值（整段）", extremes(pb.Bucket_BUCKET_ALL), invalid},
		{"起點是負的", func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = -60_000, 60_000 }, invalid},
		{"終點超過 2^53 毫秒", func(r *pb.QueryStatsRequest) {
			r.FromUnixMs, r.ToUnixMs = top-top%60_000, top-top%60_000+60_000
		}, invalid},
		{"分桶沒指定", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket_BUCKET_UNSPECIFIED }, invalid},
		{"不認得的分桶", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket(9) }, invalid},
		{"不認得的維度", groupBy(pb.Dimension(8)), invalid},
		{"維度沒指定", groupBy(pb.Dimension_DIMENSION_UNSPECIFIED), invalid},
		{"維度重複", groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_BET_TYPE), invalid},
		{"不認得的玩家種類", filter(&pb.DimensionFilter{PlayerKind: pb.PlayerKind(3)}), invalid},
		{"game_id 有大寫", filter(&pb.DimensionFilter{GameId: proto.String("Slots")}), invalid},
		{"game_id 是空字串", filter(&pb.DimensionFilter{GameId: proto.String("")}), invalid},
		{"drill_id 有大寫", filter(&pb.DimensionFilter{DrillId: proto.String("D1")}), invalid},
		{"bot_cohort 超過 40 字", filter(&pb.DimensionFilter{BotCohort: proto.String(strings.Repeat("a", 41))}), invalid},
		{"rtp_version 是空字串", filter(&pb.DimensionFilter{RtpVersion: proto.String("")}), invalid},
		{"build_version 有空白", filter(&pb.DimensionFilter{BuildVersion: proto.String("v 1")}), invalid},
		{"bet_type 有斜線", filter(&pb.DimensionFilter{BetType: proto.String("neon/orchard")}), invalid},
		{"bet_type 超過 64 字", filter(&pb.DimensionFilter{BetType: proto.String(strings.Repeat("x", 65))}), invalid},
		{"介面版本不支援", func(r *pb.QueryStatsRequest) { r.InterfaceVersion = 2 }, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION},
	}
	j := newJournal("b1", 0)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := queryErr(t, j, c.mod)
			if e.Status != http.StatusBadRequest || e.Code != c.code {
				t.Fatalf("得 %d %s，應該是 400 %s", e.Status, e.Code, c.code)
			}
		})
	}
	// 剛好在上限上的範圍要收；drill_id、bot_cohort、bet_type 的空字串是合法的過濾值（真人、沒有族群）。
	ok := []func(*pb.QueryStatsRequest){
		span(pb.Bucket_BUCKET_MINUTE, midnight, day),
		span(pb.Bucket_BUCKET_HOUR, midnight, 31*day),
		span(pb.Bucket_BUCKET_DAY, midnight, 366*day),
		span(pb.Bucket_BUCKET_ALL, midnight.Add(time.Minute), 366*day),
		filter(&pb.DimensionFilter{DrillId: proto.String(""), BotCohort: proto.String(""), BetType: proto.String("")}),
	}
	for _, mod := range ok {
		query(t, j, mod)
	}
}

// 驗收 S2：列數超過 10,000 時整個拒絕，不截斷；營運列不分下注種類，所以同一個範圍不分組時收。
func TestQueryRejectsTooManyRows(t *testing.T) {
	j := newJournal("b1", 0)
	midnight := time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)
	titles := []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7"} // 1,440 分鐘 × 7 款 = 10,080 列
	n := 0
	for m := range 1440 {
		for _, title := range titles {
			n++
			spin{player: human1, title: title, version: "rtp96", id: rid(n), at: midnight.Add(time.Duration(m) * time.Minute), bet: 1}.record(j)
		}
	}
	day := func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = ms(midnight), ms(midnight.Add(24*time.Hour)) }
	e := queryErr(t, j, both(day, minutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE)))
	if e.Code != pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS || e.Status != http.StatusBadRequest {
		t.Fatalf("得 %d %s，應該是 400 TOO_MANY_ROWS", e.Status, e.Code)
	}
	res := query(t, j, both(day, minutes))
	if len(res.GetEconomyRows()) != 1440 || len(res.GetOperationsRows()) != 1440 || len(res.GetBuckets()) != 1440 {
		t.Fatalf("不分組時每分鐘一列：經濟 %d、營運 %d、桶 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()), len(res.GetBuckets()))
	}
}

// shapeData：真人在 12:00 與 12:01 各一局（neon-orchard、rtp96），演練 d1 族群 a 的 bot 在 12:00 一局（neon-quarry、rtp94）。
func shapeData(j *Journal) {
	spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: hms(0, 10), bet: 10, win: 25}.record(j)
	spin{player: botD1A, title: "neon-quarry", version: "rtp94", id: rid(2), at: hms(0, 20), bet: 20, win: 5}.record(j)
	spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(3), at: hms(1, 30), bet: 10}.record(j)
}

type row struct {
	minute int
	dims   *pb.Dimensions
	wager  int64
	payout int64
}

func econRows(res *pb.QueryStatsResponse) []row {
	out := make([]row, 0, len(res.GetEconomyRows()))
	for _, r := range res.GetEconomyRows() {
		out = append(out, row{int((r.GetBucketStartUnixMs() - ms(noon)) / minuteMS), r.GetDimensions(), r.GetValues().GetWagerTotal(), r.GetValues().GetPayoutTotal()})
	}
	return out
}

func sameRows(t *testing.T, what string, got, want []row) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s：得 %d 列，應該是 %d 列：%v", what, len(got), len(want), got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.minute != w.minute || !proto.Equal(g.dims, w.dims) || g.wager != w.wager || g.payout != w.payout {
			t.Fatalf("%s 第 %d 列：得 %+v，應該是 %+v", what, i, g, w)
		}
	}
}

// 驗收 S2：分組、零值、排序、全零的列、每個桶一筆、營運列沒有版本與下注種類、過濾版本時沒有營運列。
func TestQueryShapes(t *testing.T) {
	j := newJournal("b1", 0)
	shapeData(j)
	human, bot := pb.PlayerKind_PLAYER_KIND_HUMAN, pb.PlayerKind_PLAYER_KIND_BOT
	fiveMinutes := func(r *pb.QueryStatsRequest) { r.ToUnixMs = ms(hms(5, 0)) }

	t.Run("不在分組的維度回零值、照桶再照維度編號排序、全零的列不回", func(t *testing.T) {
		res := query(t, j, both(minutes, fiveMinutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_PLAYER_KIND)))
		sameRows(t, "經濟列", econRows(res), []row{
			{0, &pb.Dimensions{PlayerKind: human, BetType: "neon-orchard"}, 10, 25},
			{0, &pb.Dimensions{PlayerKind: bot, BetType: "neon-quarry"}, 20, 5},
			{1, &pb.Dimensions{PlayerKind: human, BetType: "neon-orchard"}, 10, 0},
		})
		ops := make([]string, 0, len(res.GetOperationsRows()))
		for _, r := range res.GetOperationsRows() {
			d := r.GetDimensions()
			if d.GetBetType() != "" || d.GetRtpVersion() != "" {
				t.Fatalf("營運列的 RTP 版本與下注種類恆為空字串，得 %v", d)
			}
			ops = append(ops, time.UnixMilli(r.GetBucketStartUnixMs()).In(taipei).Format("15:04")+" "+d.GetPlayerKind().String())
		}
		if want := "12:00 PLAYER_KIND_HUMAN,12:00 PLAYER_KIND_BOT,12:01 PLAYER_KIND_HUMAN"; strings.Join(ops, ",") != want {
			t.Fatalf("營運列 %v，應該是 %s", ops, want)
		}
		if len(res.GetBuckets()) != 5 {
			t.Fatalf("五分鐘要有 5 個桶，得 %d", len(res.GetBuckets()))
		}
		for i, b := range res.GetBuckets() {
			if b.GetBucketStartUnixMs() != ms(hms(i, 0)) {
				t.Fatalf("第 %d 個桶從 %d 開始，應該是 %d", i, b.GetBucketStartUnixMs(), ms(hms(i, 0)))
			}
		}
	})

	t.Run("七個維度全分組", func(t *testing.T) {
		all := groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID,
			pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BUILD_VERSION, pb.Dimension_DIMENSION_BET_TYPE)
		res := query(t, j, all)
		sameRows(t, "經濟列", econRows(res), []row{
			{0, &pb.Dimensions{GameId: "slots", PlayerKind: human, RtpVersion: "rtp96", BuildVersion: "b1", BetType: "neon-orchard"}, 20, 25},
			{0, &pb.Dimensions{GameId: "slots", PlayerKind: bot, DrillId: "d1", BotCohort: "a", RtpVersion: "rtp94", BuildVersion: "b1", BetType: "neon-quarry"}, 20, 5},
		})
		for _, r := range res.GetOperationsRows() {
			if r.GetDimensions().GetBetType() != "" || r.GetDimensions().GetRtpVersion() != "" || r.GetDimensions().GetGameId() != "slots" {
				t.Fatalf("營運列的維度不對：%v", r.GetDimensions())
			}
		}
	})

	t.Run("過濾 RTP 版本或下注種類時沒有營運列", func(t *testing.T) {
		for _, f := range []*pb.DimensionFilter{{RtpVersion: proto.String("rtp96")}, {BetType: proto.String("neon-quarry")}} {
			res := query(t, j, func(r *pb.QueryStatsRequest) { r.Filter = f })
			if len(res.GetOperationsRows()) != 0 || len(res.GetEconomyRows()) != 1 {
				t.Fatalf("過濾 %v：營運列 %d（應為 0）、經濟列 %d（應為 1）", f, len(res.GetOperationsRows()), len(res.GetEconomyRows()))
			}
		}
	})

	t.Run("日桶依台北的午夜切", func(t *testing.T) {
		k := newJournal("b1", 0)
		late := time.Date(2026, 12, 9, 23, 59, 0, 0, taipei)
		early := time.Date(2026, 12, 10, 0, 1, 0, 0, taipei) // UTC 還是 12/9
		spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: late, bet: 1}.record(k)
		spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(2), at: early, bet: 2}.record(k)
		res := query(t, k, func(r *pb.QueryStatsRequest) {
			r.Bucket = pb.Bucket_BUCKET_DAY
			r.FromUnixMs, r.ToUnixMs = ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)), ms(time.Date(2026, 12, 11, 0, 0, 0, 0, taipei))
		})
		rows := res.GetEconomyRows()
		if len(rows) != 2 || rows[0].GetBucketStartUnixMs() != ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)) ||
			rows[1].GetBucketStartUnixMs() != ms(time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)) || rows[1].GetValues().GetWagerTotal() != 2 {
			t.Fatalf("兩局應該分在台北的 12/9 與 12/10：%v", rows)
		}
	})
}

// amountData：三位玩家、兩款、兩個版本、三分鐘，金額各不相同。
func amountData() []spin {
	return []spin{
		{player: human1, title: "neon-orchard", version: "rtp96", at: hms(0, 5), bet: 10, win: 40},
		{player: human1, title: "neon-orchard", version: "rtp92", at: hms(0, 50), bet: 30},
		{player: human2, title: "neon-quarry", version: "rtp96", at: hms(1, 0), bet: 25, win: 5},
		{player: botD1A, title: "neon-orchard", version: "rtp96", at: hms(1, 59), bet: 50, win: 125},
		{player: botD1A, title: "neon-quarry", version: "rtp92", at: hms(2, 30), bet: 75, win: 1},
		{player: human2, title: "neon-orchard", version: "rtp96", at: hms(2, 59), bet: 5},
	}
}

func recordAll(j *Journal, spins []spin) {
	for i := range spins {
		spins[i].id = rid(100 + i)
		spins[i].record(j)
	}
}

// 驗收 S3、S9 的完整界線：金額與手算完全相等，分鐘桶相加等於整段；Q 只在列是單一（版本, 款式）時帶。
func TestQueryAmounts(t *testing.T) {
	j := newJournal("b1", 0)
	spins := amountData()
	recordAll(j, spins)
	want := total(spins, nil)

	all := query(t, j, nil)
	if all.GetCompleteUntilUnixMs() != ms(hms(10, 0)) {
		t.Fatalf("沒有還沒寫完的局，完整界線是現在（12:10:30）往前對齊到分鐘（SPEC §4 記憶體儲存的過渡規則），得 %d", all.GetCompleteUntilUnixMs())
	}
	v := only(t, all)
	if v.GetWagerTotal() != want.wager || v.GetPayoutTotal() != want.payout || v.GetSettlements() != want.settlements ||
		v.GetDistinctPlayers() != uint64(len(want.players)) || v.GetRefundTotal() != 0 {
		t.Fatalf("整段：得 %v，手算 押注 %d、派彩 %d、筆數 %d、玩家 %d", v, want.wager, want.payout, want.settlements, len(want.players))
	}
	if v.EventWagerSqSum != nil {
		t.Fatalf("列不是單一（版本, 款式）時不帶 event_wager_sq_sum，得 %v", v.GetEventWagerSqSum())
	}
	ops := opsTotal(all.GetOperationsRows())
	if ops != (opsSum{rounds: want.settlements, ledgerWager: want.wager, ledgerPayout: want.payout}) {
		t.Fatalf("營運列：得 %+v", ops)
	}
	for _, r := range all.GetOperationsRows() {
		if r.GetValues().DuplicateSettlements == nil || r.GetValues().LedgerRefundTotal == nil {
			t.Fatal("有實作的正確性欄位是 0 也要帶（SPEC §6「沒提供與 0」）")
		}
	}

	byMinute := query(t, j, minutes)
	if got := econTotal(byMinute.GetEconomyRows()); got.wager != want.wager || got.payout != want.payout || got.settlements != want.settlements {
		t.Fatalf("分鐘桶相加 %+v，整段是 %+v", got, want)
	}
	if got := opsTotal(byMinute.GetOperationsRows()); got != ops {
		t.Fatalf("營運列分鐘桶相加 %+v，整段是 %+v", got, ops)
	}

	// 單一（版本, 款式）：分組兩個都分、分一個過濾一個、兩個都過濾。
	type vb struct{ version, title string }
	single := []func(*pb.QueryStatsRequest){
		groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE),
		both(groupBy(pb.Dimension_DIMENSION_RTP_VERSION), func(r *pb.QueryStatsRequest) {
			r.Filter = &pb.DimensionFilter{BetType: proto.String("neon-orchard")}
		}),
		func(r *pb.QueryStatsRequest) {
			r.Filter = &pb.DimensionFilter{RtpVersion: proto.String("rtp96"), BetType: proto.String("neon-orchard")}
		},
	}
	for i, mod := range single {
		res := query(t, j, mod)
		if len(res.GetEconomyRows()) == 0 {
			t.Fatalf("第 %d 種單一的查法沒有列", i)
		}
		for _, r := range res.GetEconomyRows() {
			// 沒分組的那一個維度是零值，值就是過濾指定的那一個。
			key := vb{cmp.Or(r.GetDimensions().GetRtpVersion(), "rtp96"), cmp.Or(r.GetDimensions().GetBetType(), "neon-orchard")}
			w := total(spins, func(s spin) bool { return s.version == key.version && s.title == key.title })
			got := r.GetValues()
			if got.EventWagerSqSum == nil || got.GetEventWagerSqSum() != float64(w.sq) || got.GetWagerTotal() != w.wager || got.GetPayoutTotal() != w.payout {
				t.Fatalf("第 %d 種查法 %v：得 %v，手算 Q %d、押注 %d、派彩 %d", i, key, got, w.sq, w.wager, w.payout)
			}
		}
	}
	// 分鐘桶的 Q 相加等於整段的 Q。
	q := groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE)
	if a, b := econTotal(query(t, j, q).GetEconomyRows()).sq, econTotal(query(t, j, both(q, minutes)).GetEconomyRows()).sq; a != b || a != want.sq {
		t.Fatalf("Q：整段 %d、分鐘桶相加 %d、手算 %d", a, b, want.sq)
	}
}

// returnData：第五款的局（存入、滿格、沒有花蜜）和沒有收集條的款式，分在三分鐘，同一列會混著兩種局。
// 回報照 SPEC §6.1：判獎贏分 + 這一局存入的值。
//   - 存入 16、沒中：回報 16、派彩 0
//   - 第一款中 40：回報 = 派彩 = 40
//   - 局前 136、存入 16 滿格付出 152，判獎 40：總贏分 192，回報 40 + 16 = 56
//   - 沒有花蜜、中 30：回報 = 派彩 = 30
func returnData() []spin {
	return []spin{
		{player: human1, title: "neon-hive", version: "rtp96", at: hms(0, 10), bet: 25, bank: []int64{0, 16}},
		{player: human1, title: "neon-orchard", version: "rtp96", at: hms(0, 40), bet: 10, win: 40},
		{player: human1, title: "neon-hive", version: "rtp96", at: hms(1, 20), bet: 25, win: 192, bank: []int64{136, 0}},
		{player: botD1A, title: "neon-hive", version: "rtp96", at: hms(2, 5), bet: 50, win: 30, bank: []int64{0, 0}},
	}
}

// 驗收 H14（SPEC §6.1、§9 金額）：每一列都帶回報總額，和手算完全相等；派彩照舊是實際入帳；
// 分鐘桶照 SPEC §6 的合併規則（逐列有帶用帶的、沒帶用派彩）相加等於整段；沒有收集條的款式回報等於派彩。
func TestQueryReturnTotal(t *testing.T) {
	j := newJournal("b1", 0)
	spins := returnData()
	recordAll(j, spins)
	want := total(spins, nil)
	if want.ret != 142 || want.payout != 262 {
		t.Fatalf("手算的前提：回報 16 + 40 + 56 + 30 = 142、派彩 0 + 40 + 192 + 30 = 262，得 %d、%d", want.ret, want.payout)
	}

	shapes := map[string]func(*pb.QueryStatsRequest){
		"整段不分組":   nil,
		"分鐘桶":     minutes,
		"依款式分組":   groupBy(pb.Dimension_DIMENSION_BET_TYPE),
		"依玩家種類分組": groupBy(pb.Dimension_DIMENSION_PLAYER_KIND),
		"分鐘桶依款式":  both(minutes, groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE)),
	}
	for name, mod := range shapes {
		res := query(t, j, mod)
		for _, r := range res.GetEconomyRows() {
			if r.GetValues().ReturnTotal == nil {
				t.Fatalf("%s：有收集條款式的遊戲每一列都帶回報總額（SPEC §6.1），這一列沒帶：%v", name, r)
			}
		}
		if got := econTotal(res.GetEconomyRows()); got.ret != want.ret || got.payout != want.payout || got.wager != want.wager {
			t.Fatalf("%s：逐列相加回報 %d、派彩 %d、押注 %d，手算 %d、%d、%d", name, got.ret, got.payout, got.wager, want.ret, want.payout, want.wager)
		}
	}

	for _, r := range query(t, j, groupBy(pb.Dimension_DIMENSION_BET_TYPE)).GetEconomyRows() {
		title := r.GetDimensions().GetBetType()
		w := total(spins, func(s spin) bool { return s.title == title })
		if got := r.GetValues(); got.GetReturnTotal() != w.ret || got.GetPayoutTotal() != w.payout {
			t.Fatalf("%s：回報 %d、派彩 %d，手算 %d、%d", title, got.GetReturnTotal(), got.GetPayoutTotal(), w.ret, w.payout)
		}
		if title == "neon-orchard" && r.GetValues().GetReturnTotal() != r.GetValues().GetPayoutTotal() {
			t.Fatalf("沒有收集條的款式回報等於派彩：%v", r.GetValues())
		}
	}
}

// 驗收 S4：記憶體儲存修剪舊局、移除玩家之後，統計不變。演練 bot 排在真人前面移除（c-slots-drill-bot DB5）。
func TestStatsSurviveTrimAndEviction(t *testing.T) {
	j := newJournal("b1", 0)
	store := settle.NewMemory(200) // 四位玩家各 60 局：每位約占 52 筆，第四位寫入時移除另一個演練 bot
	store.SetJournal(j)
	players := []string{human1, human2, botD1A, botD2A}
	spins := make([]spin, 0, 60*len(players))
	for i, p := range players {
		for n := range 60 {
			s := spin{player: p, title: "neon-orchard", version: "rtp96", id: rid(i*1000 + n), at: hms(0, 0).Add(time.Duration(i*60+n) * time.Second), bet: int64(1 + n%7), win: int64(n % 5)}
			err := store.Update(t.Context(), p, s.id, func(settle.Snapshot) (settle.Change, error) {
				return settle.Change{Account: &settle.Account{}, Round: s.round(), Entries: s.entries()}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			spins = append(spins, s)
		}
	}
	if h, _ := store.History(t.Context(), botD1A, 100); len(h) != 0 {
		t.Fatalf("先玩的演練 bot 應該已被移除，還有 %d 局", len(h))
	}
	for _, p := range []string{human1, human2} {
		if h, _ := store.History(t.Context(), p, 100); len(h) != settle.MaxHistory {
			t.Fatalf("演練 bot 寫入時真人 %s 要留著（修剪到 %d 局），得 %d", p, settle.MaxHistory, len(h))
		}
	}
	if h, _ := store.History(t.Context(), botD2A, 100); len(h) != settle.MaxHistory {
		t.Fatalf("最後一位玩家應該被修剪到 %d 局，得 %d", settle.MaxHistory, len(h))
	}
	want := total(spins, nil)
	res := query(t, j, nil)
	v := only(t, res)
	if v.GetWagerTotal() != want.wager || v.GetPayoutTotal() != want.payout || v.GetSettlements() != want.settlements || v.GetDistinctPlayers() != 4 {
		t.Fatalf("修剪與移除之後：得 %v，手算 押注 %d、派彩 %d、筆數 %d、玩家 4", v, want.wager, want.payout, want.settlements)
	}
	if ops := opsTotal(res.GetOperationsRows()); ops.ledgerWager != want.wager || ops.ledgerPayout != want.payout || ops.dups != 0 {
		t.Fatalf("帳本值：得 %+v", ops)
	}
}

// 驗收 S5：重複結算照 SPEC §6.2，跨時間、跨維度都不漏，分鐘桶相加等於整段。
func TestDuplicateSettlements(t *testing.T) {
	base := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: hms(0, 10), bet: 10, win: 30}
	check := func(t *testing.T, j *Journal, want uint64) {
		t.Helper()
		if got := opsTotal(query(t, j, nil).GetOperationsRows()).dups; got != want {
			t.Fatalf("整段 %d 次重複，應該是 %d", got, want)
		}
		if got := opsTotal(query(t, j, minutes).GetOperationsRows()).dups; got != want {
			t.Fatalf("分鐘桶相加 %d 次重複，應該是 %d", got, want)
		}
	}
	t.Run("同一分鐘寫兩次", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		again := base
		again.at = hms(0, 40)
		again.record(j)
		check(t, j, 1)
	})
	t.Run("跨分鐘", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		again := base
		again.at = hms(3, 5)
		again.record(j)
		check(t, j, 1)
	})
	t.Run("跨部署版本", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		j.build = j.builds.id("b2") // 換版後的行程寫的
		again := base
		again.at = hms(1, 0)
		again.record(j)
		check(t, j, 1)
		res := query(t, j, groupBy(pb.Dimension_DIMENSION_BUILD_VERSION))
		if got := opsTotal(res.GetOperationsRows()).dups; got != 1 {
			t.Fatalf("依部署版本分組相加 %d 次，應該是 1", got)
		}
	})
	t.Run("兩位玩家同一個局號", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		other := base
		other.player = human2
		other.record(j)
		check(t, j, 0)
	})
	t.Run("兩款同一個局號", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		other := base
		other.title = "neon-quarry"
		other.record(j)
		check(t, j, 0)
	})
	t.Run("一筆押注加一筆派彩", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)
		check(t, j, 0)
	})
	// SPEC §9 的來源換手：只取「筆數最多的那一種來源」的算法，會把 12:00 那一次搬到 12:05。
	t.Run("來源換手", func(t *testing.T) {
		j := newJournal("b1", 0)
		base.record(j)                                            // 結算紀錄 12:00:10、押注、派彩
		j.Record(base.player, nil, []settle.Entry{base.payout()}) // 繞過寫入路徑：第二筆派彩
		if got := dupsByMinute(query(t, j, minutes)); len(got) != 1 || got[0] != 1 {
			t.Fatalf("寫第二筆派彩之後，12:00 要有 1 次重複，得 %v", got)
		}
		for _, m := range []int{5, 6} {
			again := base
			again.at = hms(m, 0)
			j.Record(base.player, again.round(), nil) // 繞過寫入路徑：只寫結算紀錄
		}
		got := dupsByMinute(query(t, j, minutes))
		if len(got) != 2 || got[0] != 1 || got[5] != 0 || got[6] != 1 {
			t.Fatalf("再寫兩筆結算紀錄之後，應該是 12:00 一次、12:06 一次，得 %v", got)
		}
		check(t, j, 2)
	})
}

// reconcile 回傳每個（桶, 五個營運維度）的三個對帳差額（SPEC §6.3：經濟列在版本與下注種類上加總）。
func reconcile(t *testing.T, j *Journal) map[string][3]int64 {
	t.Helper()
	five := groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID,
		pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_BUILD_VERSION)
	res := query(t, j, both(minutes, five))
	out := map[string][3]int64{}
	key := func(bucket int64, d *pb.Dimensions) string {
		return time.UnixMilli(bucket).In(taipei).Format("15:04") + " " + d.GetPlayerKind().String() + "/" + d.GetDrillId() + "/" + d.GetBotCohort() + "/" + d.GetBuildVersion()
	}
	for _, r := range res.GetEconomyRows() {
		k := key(r.GetBucketStartUnixMs(), r.GetDimensions())
		d := out[k]
		d[0] += r.GetValues().GetWagerTotal() + r.GetValues().GetRefundTotal()
		d[1] += r.GetValues().GetPayoutTotal()
		d[2] += r.GetValues().GetRefundTotal()
		out[k] = d
	}
	for _, r := range res.GetOperationsRows() {
		k := key(r.GetBucketStartUnixMs(), r.GetDimensions())
		d := out[k]
		d[0] -= r.GetValues().GetLedgerWagerTotal()
		d[1] -= r.GetValues().GetLedgerPayoutTotal()
		d[2] -= r.GetValues().GetLedgerRefundTotal()
		out[k] = d
	}
	for k, d := range out {
		if d == [3]int64{} {
			delete(out, k)
		}
	}
	return out
}

// 驗收 S6：帳本對帳照 SPEC §6.3。
func TestLedgerReconciliation(t *testing.T) {
	t.Run("正常資料三個差額逐桶為 0", func(t *testing.T) {
		j := newJournal("b1", 0)
		recordAll(j, amountData())
		if d := reconcile(t, j); len(d) != 0 {
			t.Fatalf("差額應該全為 0，得 %v", d)
		}
	})
	t.Run("少寫一筆派彩分錄", func(t *testing.T) {
		j := newJournal("b1", 0)
		s := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: hms(0, 10), bet: 10, win: 30}
		j.Record(s.player, s.round(), []settle.Entry{s.wager()})
		if d := reconcile(t, j); len(d) != 1 || d["12:00 PLAYER_KIND_HUMAN///b1"] != [3]int64{0, 30, 0} {
			t.Fatalf("派彩差額應該是 30，得 %v", d)
		}
	})
	t.Run("多寫一筆找不到局的押注分錄", func(t *testing.T) {
		j := newJournal("b1", 0)
		orphan := spin{player: human1, title: "neon-orchard", id: rid(9), at: hms(3, 0), bet: 7}
		j.Record(orphan.player, nil, []settle.Entry{orphan.wager()})
		if d := reconcile(t, j); len(d) != 1 || d["12:03 PLAYER_KIND_HUMAN///b1"] != [3]int64{-7, 0, 0} {
			t.Fatalf("孤兒照自己的時刻歸桶，押注差額 -7，得 %v", d)
		}
	})
	t.Run("派彩分錄對上沒有贏分的局", func(t *testing.T) {
		j := newJournal("b1", 0)
		s := spin{player: human1, title: "neon-orchard", version: "rtp96", id: rid(1), at: hms(0, 10), bet: 10}
		s.record(j)
		wrong := s
		wrong.win, wrong.at = 4, hms(2, 0)
		j.Record(s.player, nil, []settle.Entry{wrong.payout()})
		if d := reconcile(t, j); len(d) != 1 || d["12:02 PLAYER_KIND_HUMAN///b1"] != [3]int64{0, -4, 0} {
			t.Fatalf("結果不符的派彩是孤兒、照自己的時刻歸桶，得 %v", d)
		}
	})
	t.Run("開戶發放不進任何帳本值", func(t *testing.T) {
		j := newJournal("b1", 0)
		j.Record(human1, nil, []settle.Entry{{From: "platform", To: "player/" + human1, Amount: settle.OpeningGrant, At: hms(0, 1)}})
		res := query(t, j, nil)
		if len(res.GetEconomyRows()) != 0 || len(res.GetOperationsRows()) != 0 {
			t.Fatalf("開戶發放是調整，不得出現在任何列：%v", res)
		}
	})
}

// 驗收 c-slots-gm-link G8：GM 調整（補發與扣回）和開戶發放一樣是 SPEC §6.3 的「調整」，不進任何統計列，
// 也不讓對帳出現差額。帳戶名稱取 settle 的常數：GM 帳戶改名成會被當成莊家或玩家的名字時這裡紅。
func TestJournalSkipsAdjustments(t *testing.T) {
	j := newJournal("b1", 0)
	j.Record(human1, nil, []settle.Entry{
		{From: settle.GMAccount, To: "player/" + human1, Amount: 700, At: hms(0, 1)},
		{From: "player/" + human1, To: settle.GMAccount, Amount: 200, At: hms(0, 2)},
	})
	if res := query(t, j, nil); len(res.GetEconomyRows()) != 0 || len(res.GetOperationsRows()) != 0 {
		t.Fatalf("GM 調整是調整，不得出現在任何列：%v", res)
	}
	recordAll(j, amountData())
	if d := reconcile(t, j); len(d) != 0 {
		t.Fatalf("GM 調整不得讓對帳出現差額，得 %v", d)
	}
}

// 驗收 S7：真人、兩次演練、兩個族群跨演練分布，四種過濾各等於手算的子集。
func TestPlayerDimensionFilters(t *testing.T) {
	j := newJournal("b1", 0)
	spins := make([]spin, 0, 18)
	for i, p := range []string{human1, human2, botD1A, botD1B, botD2A, botD2X} {
		for n := range 3 {
			s := spin{player: p, title: "neon-orchard", version: "rtp96", id: rid(i*10 + n), at: hms(n, i), bet: int64(1) << (i * 3), win: int64(n) << (i * 3)}
			s.record(j)
			spins = append(spins, s)
		}
	}
	cases := []struct {
		name   string
		filter *pb.DimensionFilter
		keep   func(spin) bool
	}{
		{"真人", &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_HUMAN}, func(s spin) bool { return s.player == human1 || s.player == human2 }},
		{"補位 bot（老虎機沒有）", &pb.DimensionFilter{PlayerKind: pb.PlayerKind_PLAYER_KIND_BOT, BotCohort: proto.String("fill")}, func(spin) bool { return false }},
		{"演練 d1", &pb.DimensionFilter{DrillId: proto.String("d1")}, func(s spin) bool { return s.player == botD1A || s.player == botD1B }},
		{"族群 a", &pb.DimensionFilter{BotCohort: proto.String("a")}, func(s spin) bool { return s.player == botD1A || s.player == botD2A || s.player == botD2X }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := query(t, j, func(r *pb.QueryStatsRequest) { r.Filter = c.filter })
			want := total(spins, c.keep)
			got := econTotal(res.GetEconomyRows())
			var players uint64
			for _, r := range res.GetEconomyRows() {
				players += r.GetValues().GetDistinctPlayers()
			}
			ops := opsTotal(res.GetOperationsRows())
			if got.wager != want.wager || got.payout != want.payout || got.settlements != want.settlements ||
				players != uint64(len(want.players)) || ops.rounds != want.settlements {
				t.Fatalf("得 押注 %d、派彩 %d、筆數 %d、玩家 %d、局數 %d；手算 %d、%d、%d、%d、%d",
					got.wager, got.payout, got.settlements, players, ops.rounds, want.wager, want.payout, want.settlements, len(want.players), want.settlements)
			}
		})
	}
	res := query(t, j, groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID, pb.Dimension_DIMENSION_BOT_COHORT))
	got := make([]string, 0, len(res.GetEconomyRows()))
	for _, r := range res.GetEconomyRows() {
		d := r.GetDimensions()
		got = append(got, d.GetPlayerKind().String()+"/"+d.GetDrillId()+"/"+d.GetBotCohort())
	}
	if want := "PLAYER_KIND_HUMAN//,PLAYER_KIND_BOT/d1/a,PLAYER_KIND_BOT/d1/b,PLAYER_KIND_BOT/d2/a"; strings.Join(got, ",") != want {
		t.Fatalf("依三個玩家維度分組：%v，應該是 %s", got, want)
	}
}
