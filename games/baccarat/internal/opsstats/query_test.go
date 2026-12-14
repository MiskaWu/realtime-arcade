package opsstats

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
	"unsafe"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

const (
	human = pb.PlayerKind_PLAYER_KIND_HUMAN
	bot   = pb.PlayerKind_PLAYER_KIND_BOT
)

// 驗收 S4：查詢形狀被拒的例子；不截斷、不回部分結果。
func TestQueryShape(t *testing.T) {
	t.Parallel()
	midnight := time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)
	day := 24 * time.Hour
	span := func(b pb.Bucket, from time.Time, d time.Duration) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, ms(from), ms(from.Add(d)) }
	}
	filter := func(f *pb.DimensionFilter) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Filter = f }
	}
	const invalid, tooLarge = pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, pb.ErrorCode_ERROR_CODE_RANGE_TOO_LARGE
	// 兩端都對齊分鐘、差值超過 int64：相減之前就要擋下，否則差值溢位成負數而通過上限，分鐘桶接著配置時 panic（lessons L-806）。
	const top = int64(1) << 53
	ends := func(b pb.Bucket, from, to int64) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, from, to }
	}
	lo, hi := (math.MinInt64/minuteMS+1)*minuteMS, (math.MaxInt64/minuteMS-1)*minuteMS
	cases := []struct {
		name string
		mod  func(*pb.QueryStatsRequest)
		code pb.ErrorCode
	}{
		{"起點沒對齊分鐘", func(r *pb.QueryStatsRequest) { r.FromUnixMs++ }, invalid},
		{"終點沒對齊分鐘", func(r *pb.QueryStatsRequest) { r.ToUnixMs-- }, invalid},
		{"小時桶沒對齊小時", span(pb.Bucket_BUCKET_HOUR, hms(30, 0), time.Hour), invalid},
		{"日桶對齊 UTC 午夜而不是台北午夜", span(pb.Bucket_BUCKET_DAY, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), day), invalid},
		{"起點等於終點", span(pb.Bucket_BUCKET_ALL, noon, 0), invalid},
		{"起點晚於終點", span(pb.Bucket_BUCKET_ALL, noon, -time.Minute), invalid},
		{"分鐘桶超過一天", span(pb.Bucket_BUCKET_MINUTE, midnight, day+time.Minute), tooLarge},
		{"小時桶超過 31 天", span(pb.Bucket_BUCKET_HOUR, midnight, 31*day+time.Hour), tooLarge},
		{"日桶超過 366 天", span(pb.Bucket_BUCKET_DAY, midnight, 367*day), tooLarge},
		{"整段超過 366 天", span(pb.Bucket_BUCKET_ALL, midnight, 366*day+time.Minute), tooLarge},
		{"兩端在 ±9×10^18（分鐘桶）", ends(pb.Bucket_BUCKET_MINUTE, -9e18, 9e18), invalid},
		{"兩端在 ±9×10^18（小時桶）", ends(pb.Bucket_BUCKET_HOUR, -9e18, 9e18), invalid},
		{"兩端在 ±9×10^18（日桶）", ends(pb.Bucket_BUCKET_DAY, -9e18, 9e18), invalid},
		{"兩端在 ±9×10^18（整段）", ends(pb.Bucket_BUCKET_ALL, -9e18, 9e18), invalid},
		{"兩端貼近 int64 極值（分鐘桶）", ends(pb.Bucket_BUCKET_MINUTE, lo, hi), invalid},
		{"兩端貼近 int64 極值（小時桶）", ends(pb.Bucket_BUCKET_HOUR, lo, hi), invalid},
		{"兩端貼近 int64 極值（日桶）", ends(pb.Bucket_BUCKET_DAY, lo, hi), invalid},
		{"兩端貼近 int64 極值（整段）", ends(pb.Bucket_BUCKET_ALL, lo, hi), invalid},
		{"起點是負的", ends(pb.Bucket_BUCKET_ALL, -minuteMS, minuteMS), invalid},
		{"終點超過 2^53 毫秒", ends(pb.Bucket_BUCKET_ALL, top-top%minuteMS, top-top%minuteMS+minuteMS), invalid},
		{"分桶沒指定", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket_BUCKET_UNSPECIFIED }, invalid},
		{"不認得的分桶", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket(9) }, invalid},
		{"不認得的維度", groupBy(pb.Dimension(8)), invalid},
		{"維度沒指定", groupBy(pb.Dimension_DIMENSION_UNSPECIFIED), invalid},
		{"維度重複", groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_BET_TYPE), invalid},
		{"不認得的玩家種類", filter(&pb.DimensionFilter{PlayerKind: pb.PlayerKind(3)}), invalid},
		{"game_id 有大寫", filter(&pb.DimensionFilter{GameId: proto.String("Baccarat")}), invalid},
		{"game_id 是空字串", filter(&pb.DimensionFilter{GameId: proto.String("")}), invalid},
		{"drill_id 有大寫", filter(&pb.DimensionFilter{DrillId: proto.String("D1")}), invalid},
		{"bot_cohort 超過 40 字", filter(&pb.DimensionFilter{BotCohort: proto.String(strings.Repeat("a", 41))}), invalid},
		{"rtp_version 是空字串", filter(&pb.DimensionFilter{RtpVersion: proto.String("")}), invalid},
		{"build_version 有空白", filter(&pb.DimensionFilter{BuildVersion: proto.String("v 1")}), invalid},
		{"bet_type 有斜線", filter(&pb.DimensionFilter{BetType: proto.String("player/tie")}), invalid},
		{"介面版本不支援", func(r *pb.QueryStatsRequest) { r.InterfaceVersion = 2 }, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION},
	}
	f := newFixture(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := (&fixture{t: t, j: f.j}).queryErr(c.mod)
			if e.Status != http.StatusBadRequest || e.Code != c.code {
				t.Fatalf("得 %d %s，應該是 400 %s", e.Status, e.Code, c.code)
			}
		})
	}
	// 剛好在上限上的範圍要收；drill_id、bot_cohort、bet_type 的空字串是合法的過濾值。
	for _, mod := range []func(*pb.QueryStatsRequest){
		span(pb.Bucket_BUCKET_MINUTE, midnight, day),
		span(pb.Bucket_BUCKET_HOUR, midnight, 31*day),
		span(pb.Bucket_BUCKET_DAY, midnight, 366*day),
		span(pb.Bucket_BUCKET_ALL, midnight.Add(time.Minute), 366*day),
		ends(pb.Bucket_BUCKET_ALL, 0, minuteMS), // 起點 0 在範圍內
		filter(&pb.DimensionFilter{DrillId: proto.String(""), BotCohort: proto.String(""), BetType: proto.String("")}),
	} {
		f.query(mod)
	}
}

// 驗收 S4：列數超過 10,000 時整個拒絕，不截斷；不分組時同一個範圍收。
func TestQueryRejectsTooManyRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	midnight := time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)
	for m := range 1440 { // 1,440 分鐘 × 7 個族群 = 10,080 列
		f.now = midnight.Add(time.Duration(m) * time.Minute)
		for c := range 7 {
			w := f.bet(fmt.Sprintf("r-%d-%d", m, c), ledger.PlayerID(fmt.Sprintf("bot.d1.c%d.%d", c, m)), rules.AreaPlayer, 20)
			f.settle(f.now.Add(time.Second), rules.BankerWins, w)
		}
	}
	whole := func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = ms(midnight), ms(midnight.Add(24*time.Hour)) }
	e := f.queryErr(both(whole, minutes, groupBy(pb.Dimension_DIMENSION_BOT_COHORT)))
	if e.Code != pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS || e.Status != http.StatusBadRequest {
		t.Fatalf("得 %d %s，應該是 400 TOO_MANY_ROWS", e.Status, e.Code)
	}
	res := f.query(both(whole, minutes))
	if len(res.GetEconomyRows()) != 1440 || len(res.GetOperationsRows()) != 1440 || len(res.GetBuckets()) != 1440 {
		t.Fatalf("不分組時每分鐘一列：經濟 %d、營運 %d、桶 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()), len(res.GetBuckets()))
	}
}

// 驗收 S4：分組、零值、排序、全零的列、每個桶一筆、營運列沒有版本與下注種類、過濾版本或下注種類時沒有營運列、日桶依台北。
func TestQueryShapes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now = hms(0, 5)
	f.settle(hms(0, 10), rules.PlayerWins, f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", botD1A, rules.AreaTie, 20))
	f.now = hms(1, 5)
	f.settle(hms(1, 30), rules.BankerWins, f.bet("r2", alice, rules.AreaPlayer, 40))
	fiveMinutes := func(r *pb.QueryStatsRequest) { r.ToUnixMs = ms(hms(5, 0)) }

	type row struct {
		minute        int
		dims          *pb.Dimensions
		wager, payout int64
	}
	rows := func(res *pb.QueryStatsResponse) []row {
		out := make([]row, 0, len(res.GetEconomyRows()))
		for _, r := range res.GetEconomyRows() {
			out = append(out, row{int((r.GetBucketStartUnixMs() - ms(noon)) / minuteMS), r.GetDimensions(), r.GetValues().GetWagerTotal(), r.GetValues().GetPayoutTotal()})
		}
		return out
	}
	same := func(t *testing.T, got, want []row) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("得 %d 列，應該是 %d 列：%v", len(got), len(want), got)
		}
		for i := range want {
			g, w := got[i], want[i]
			if g.minute != w.minute || !proto.Equal(g.dims, w.dims) || g.wager != w.wager || g.payout != w.payout {
				t.Fatalf("第 %d 列：得 %+v，應該是 %+v", i, g, w)
			}
		}
	}

	t.Run("不在分組的維度回零值、照桶再照維度編號排序、全零的列不回", func(t *testing.T) {
		t.Parallel()
		res := (&fixture{t: t, j: f.j}).query(both(minutes, fiveMinutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_PLAYER_KIND)))
		same(t, rows(res), []row{
			{0, &pb.Dimensions{PlayerKind: human, BetType: "player"}, 100, 200},
			{0, &pb.Dimensions{PlayerKind: bot, BetType: "tie"}, 20, 0},
			{1, &pb.Dimensions{PlayerKind: human, BetType: "player"}, 40, 0},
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
		t.Parallel()
		all := groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_DRILL_ID,
			pb.Dimension_DIMENSION_BOT_COHORT, pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BUILD_VERSION, pb.Dimension_DIMENSION_BET_TYPE)
		res := (&fixture{t: t, j: f.j}).query(all)
		same(t, rows(res), []row{
			{0, &pb.Dimensions{GameId: "baccarat", PlayerKind: human, RtpVersion: "baccarat-r1", BuildVersion: "b1", BetType: "player"}, 140, 200},
			{0, &pb.Dimensions{GameId: "baccarat", PlayerKind: bot, DrillId: "d1", BotCohort: "a", RtpVersion: "baccarat-r1", BuildVersion: "b1", BetType: "tie"}, 20, 0},
		})
		for _, r := range res.GetOperationsRows() {
			if d := r.GetDimensions(); d.GetBetType() != "" || d.GetRtpVersion() != "" || d.GetGameId() != "baccarat" {
				t.Fatalf("營運列的維度不對：%v", d)
			}
		}
	})

	t.Run("過濾 RTP 版本或下注種類時沒有營運列", func(t *testing.T) {
		t.Parallel()
		for _, flt := range []*pb.DimensionFilter{{RtpVersion: proto.String("baccarat-r1")}, {BetType: proto.String("tie")}} {
			res := (&fixture{t: t, j: f.j}).query(func(r *pb.QueryStatsRequest) { r.Filter = flt })
			if len(res.GetOperationsRows()) != 0 || len(res.GetEconomyRows()) != 1 {
				t.Fatalf("過濾 %v：營運列 %d（應為 0）、經濟列 %d（應為 1）", flt, len(res.GetOperationsRows()), len(res.GetEconomyRows()))
			}
		}
	})

	t.Run("日桶依台北的午夜切", func(t *testing.T) {
		t.Parallel()
		g := newFixture(t)
		late := time.Date(2026, 12, 9, 23, 59, 0, 0, taipei)
		early := time.Date(2026, 12, 10, 0, 1, 0, 0, taipei) // UTC 還是 12/9
		g.settle(late, rules.BankerWins, g.bet("d1", alice, rules.AreaPlayer, 20))
		g.settle(early, rules.BankerWins, g.bet("d2", alice, rules.AreaPlayer, 40))
		res := g.query(func(r *pb.QueryStatsRequest) {
			r.Bucket = pb.Bucket_BUCKET_DAY
			r.FromUnixMs, r.ToUnixMs = ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)), ms(time.Date(2026, 12, 11, 0, 0, 0, 0, taipei))
		})
		rs := res.GetEconomyRows()
		if len(rs) != 2 || rs[0].GetBucketStartUnixMs() != ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)) ||
			rs[1].GetBucketStartUnixMs() != ms(time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)) || rs[1].GetValues().GetWagerTotal() != 40 {
			t.Fatalf("兩手應該分在台北的 12/9 與 12/10：%v", rs)
		}
	})
}

// 驗收 S5、S11：寫入值等於查到的值；和局退注算派彩；未決的注不進任何一側；作廢局的退款由帳本依局列出押注分錄；界線恆為 0。
func TestAmounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now = hms(0, 5)
	w1, w2 := f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", bob, rules.AreaBanker, 200)
	f.now = hms(0, 20)
	f.settle(hms(0, 18), rules.BankerWins, w1, w2) // 閒輸 0；莊贏 390
	f.now = hms(1, 5)
	w3, w4 := f.bet("r2", alice, rules.AreaPlayer, 100), f.bet("r2", alice, rules.AreaTie, 20)
	f.now = hms(1, 20)
	f.settle(hms(1, 18), rules.Tie, w3, w4) // 閒退注 100（算派彩）；和贏 180
	f.now = hms(2, 0)
	f.bet("r3", carol, rules.AreaPlayer, 40) // 未決：已扣款、還沒開出結果
	f.now = hms(3, 0)
	w6 := f.bet("r4", bob, rules.AreaPlayer, 60)
	f.now = hms(3, 10)
	f.j.Voided("r4", f.now)
	f.now = hms(3, 30)
	f.refund(w6)

	res := f.query(nil)
	if c := res.GetCompleteUntilUnixMs(); c != ms(hms(2, 0)) { // 驗收 C4：查詢時是 12:03:30，r3 那注還沒開出結果
		t.Fatalf("完整界線應停在未決那注收下的 12:02:00，得 %s", clock(c))
	}
	v := only(t, res)
	if v.GetWagerTotal() != 420 || v.GetPayoutTotal() != 670 || v.GetSettlements() != 4 || v.GetRefundTotal() != 60 || v.GetDistinctPlayers() != 2 {
		t.Fatalf("經濟值 %v，應為押注 420、派彩 670、結算 4、退款 60、玩家 2", v)
	}
	e, o := econTotal(res.GetEconomyRows()), opsTotal(res.GetOperationsRows())
	if o != (opsSum{rounds: 2, ledgerWager: 480, ledgerPayout: 670, refund: 60}) {
		t.Fatalf("營運值 %+v，應為局數 2、帳本押注 480、派彩 670、退款 60、重複 0", o)
	}
	if d := diffs(e, o); d != [3]int64{} {
		t.Fatalf("對帳差額 %v，應全為 0", d)
	}
	// 退款歸作廢的時刻（12:03），未決的注那一分鐘（12:02）沒有任何金額。
	m := f.query(minutes)
	if eb, ob := econByMinute(m), opsByMinute(m); eb[3].refund != 60 || ob[3].ledgerWager != 60 || ob[3].refund != 60 || eb[2] != (econSum{}) || ob[2] != (opsSum{}) {
		t.Fatalf("分鐘桶：經濟 %+v、營運 %+v", eb, ob)
	}
	// 依下注種類分組：和局退注留在閒那一列的派彩；只有退款的玩家不算下注的玩家。
	g := f.query(groupBy(pb.Dimension_DIMENSION_BET_TYPE))
	want := map[string][4]int64{"banker": {200, 390, 0, 1}, "player": {200, 100, 60, 1}, "tie": {20, 180, 0, 1}}
	for _, r := range g.GetEconomyRows() {
		x := r.GetValues()
		if got := [4]int64{x.GetWagerTotal(), x.GetPayoutTotal(), x.GetRefundTotal(), int64(x.GetDistinctPlayers())}; got != want[r.GetDimensions().GetBetType()] {
			t.Errorf("%s 列 %v，應為 %v", r.GetDimensions().GetBetType(), got, want[r.GetDimensions().GetBetType()])
		}
	}
}

// 驗收 S6：同一手同一區的注先加總再平方；列不是單一（RTP 版本, 下注種類）時不帶；分鐘桶相加等於 BUCKET_ALL；
// 下注在前一分鐘、發完牌在後一分鐘時，注全部歸發完牌那一分鐘。
func TestEventWagerSquares(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now = hms(0, 50)
	f.settle(hms(1, 0).Add(500*time.Millisecond), rules.PlayerWins,
		f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", bob, rules.AreaPlayer, 60), f.bet("r1", alice, rules.AreaBanker, 40))
	f.now = hms(3, 0)
	f.settle(hms(3, 10), rules.PlayerWins, f.bet("r2", alice, rules.AreaPlayer, 20))
	single := groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE)

	res := f.query(single)
	got := map[string]float64{}
	for _, r := range res.GetEconomyRows() {
		if r.GetValues().EventWagerSqSum == nil {
			t.Fatalf("單一（RTP 版本, 下注種類）的列要帶平方和：%v", r)
		}
		got[r.GetDimensions().GetBetType()] = r.GetValues().GetEventWagerSqSum()
	}
	if got["player"] != 160*160+20*20 || got["banker"] != 40*40 || len(got) != 2 {
		t.Fatalf("平方和 %v，應為閒 %d、莊 %d", got, 160*160+20*20, 40*40)
	}
	filtered := f.query(both(groupBy(pb.Dimension_DIMENSION_BET_TYPE), func(r *pb.QueryStatsRequest) {
		r.Filter = &pb.DimensionFilter{RtpVersion: proto.String("baccarat-r1")}
	}))
	if s := econTotal(filtered.GetEconomyRows()).sq; s != 160*160+20*20+40*40 {
		t.Fatalf("過濾 RTP 版本、依下注種類分組時也帶，總和 %v", s)
	}
	for _, mod := range []func(*pb.QueryStatsRequest){nil, groupBy(pb.Dimension_DIMENSION_BET_TYPE), groupBy(pb.Dimension_DIMENSION_RTP_VERSION)} {
		for _, r := range f.query(mod).GetEconomyRows() {
			if r.GetValues().EventWagerSqSum != nil {
				t.Fatalf("列不是單一（RTP 版本, 下注種類）時不帶，得 %v", r)
			}
		}
	}
	m := f.query(both(single, minutes))
	eb, ob := econByMinute(m), opsByMinute(m)
	if all := econTotal(res.GetEconomyRows()); econTotal(m.GetEconomyRows()) != all || eb[1].sq != 160*160+40*40 || eb[0] != (econSum{}) {
		t.Fatalf("分鐘桶 %+v，相加要等於整段 %+v，且 12:00 沒有金額", eb, all)
	}
	if ob[0] != (opsSum{}) || ob[1].ledgerWager != 200 || ob[1].rounds != 1 {
		t.Fatalf("帳本那一側也歸 12:01：%+v", ob)
	}
}

// 驗收 S7：一手有押注開出結果才算 1，歸發完牌的時刻；作廢、未決不算；同一手多位玩家只算 1，分組後每列各算一次。
func TestRounds(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now = hms(0, 10)
	f.settle(hms(0, 30), rules.PlayerWins, f.bet("r1", alice, rules.AreaPlayer, 100), f.bet("r1", botD1A, rules.AreaBanker, 40))
	f.now = hms(1, 10)
	f.settle(hms(1, 30), rules.Tie, f.bet("r2", alice, rules.AreaPlayer, 100), f.bet("r2", bob, rules.AreaTie, 20))
	f.now = hms(2, 0)
	f.j.Voided("r3", f.now)
	f.bet("r4", carol, rules.AreaPlayer, 20)

	if o := opsTotal(f.query(nil).GetOperationsRows()); o.rounds != 2 {
		t.Fatalf("不分組時局數 %d，應為 2", o.rounds)
	}
	byKind := map[pb.PlayerKind]uint64{}
	for _, r := range f.query(groupBy(pb.Dimension_DIMENSION_PLAYER_KIND)).GetOperationsRows() {
		byKind[r.GetDimensions().GetPlayerKind()] += r.GetValues().GetRounds()
	}
	if byKind[human] != 2 || byKind[bot] != 1 {
		t.Fatalf("依玩家種類分組的局數 %v，應為真人 2、bot 1", byKind)
	}
	if ob := opsByMinute(f.query(minutes)); ob[0].rounds != 1 || ob[1].rounds != 1 || ob[2].rounds != 0 {
		t.Fatalf("分鐘桶的局數 %+v，應為 12:00 與 12:01 各 1", ob)
	}
}

// 驗收 S8：重複結算從資料查。繞過寫入路徑直接寫重複的紀錄。
func TestDuplicates(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	settled := func(dealt time.Time, o rules.Outcome, ws ...wager) { f.j.Settled(ws[0].round, dealt, f.results(o, ws)) }

	f.now = hms(0, 10)
	k1 := f.bet("r1", alice, rules.AreaPlayer, 100) // 同一分鐘兩筆結算紀錄
	f.settle(hms(0, 30), rules.BankerWins, k1)
	settled(hms(0, 40), rules.BankerWins, k1)

	f.now = hms(1, 0)
	k2 := f.bet("r2", bob, rules.AreaBanker, 200) // 跨分鐘：第二筆在 12:04
	f.settle(hms(1, 10), rules.BankerWins, k2)
	settled(hms(4, 10), rules.BankerWins, k2)

	f.now = hms(5, 0)
	k3 := f.bet("r3", carol, rules.AreaTie, 20) // 跨部署版本：第二筆由 b2 寫
	f.settle(hms(5, 10), rules.Tie, k3)
	f.j.mu.Lock()
	f.j.build = f.j.builds.id("b2")
	f.j.mu.Unlock()
	settled(hms(5, 20), rules.Tie, k3)

	f.now = hms(6, 0) // 兩位玩家用同一個 bet_id：兩個結算鍵，不算重複；一筆押注加一筆結果也不算
	a := f.bet("r4", alice, rules.AreaPlayer, 40)
	b := a
	b.p = bob
	f.j.Posted(b.entry(sim.KindBet, b.stake))
	f.j.Accepted(b.round, b.p, b.id, f.now)
	f.settle(hms(6, 20), rules.PlayerWins, a, b)

	all := opsTotal(f.query(nil).GetOperationsRows())
	if all.dups != 3 {
		t.Fatalf("整段的重複 %d，應為 3", all.dups)
	}
	ob := opsByMinute(f.query(minutes))
	if ob[0].dups != 1 || ob[1].dups != 0 || ob[4].dups != 1 || ob[5].dups != 1 || ob[6].dups != 0 {
		t.Fatalf("分鐘桶的重複 %+v，應為 12:00、12:04、12:05 各 1", ob)
	}
	for _, r := range f.query(groupBy(pb.Dimension_DIMENSION_BUILD_VERSION)).GetOperationsRows() {
		if r.GetDimensions().GetBuildVersion() == "b2" && r.GetValues().GetDuplicateSettlements() != 1 {
			t.Fatalf("跨部署版本的重複歸第二筆的版本 b2：%v", r)
		}
	}

	t.Run("來源換手（SPEC §9）", func(t *testing.T) {
		t.Parallel()
		g := newFixture(t)
		g.now = hms(0, 5)
		k := g.bet("rk", alice, rules.AreaPlayer, 100)
		g.now = hms(0, 10)
		g.settle(hms(0, 10), rules.PlayerWins, k)
		g.j.Posted(k.entry(sim.KindPayout, 200)) // 第 2 筆結果類分錄
		if ob := opsByMinute(g.query(minutes)); ob[0].dups != 1 {
			t.Fatalf("12:00 的重複 %d，應為 1", ob[0].dups)
		}
		g.j.Settled("rk", hms(5, 0), g.results(rules.PlayerWins, []wager{k}))
		g.j.Settled("rk", hms(6, 0), g.results(rules.PlayerWins, []wager{k}))
		ob := opsByMinute(g.query(minutes))
		if ob[0].dups != 1 || ob[5].dups != 0 || ob[6].dups != 1 || opsTotal(g.query(nil).GetOperationsRows()).dups != 2 {
			t.Fatalf("分鐘桶的重複 %+v，應為 12:00 1、12:05 0、12:06 1，總數 2", ob)
		}
	})
}

// 驗收 S9：兩份紀錄對帳。差額＝（押注＋退款－帳本押注、派彩－帳本派彩、退款－帳本退款）。
func TestLedgerReconciliation(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, f *fixture, want [3]int64) {
		t.Helper()
		res := f.query(nil)
		if d := diffs(econTotal(res.GetEconomyRows()), opsTotal(res.GetOperationsRows())); d != want {
			t.Fatalf("對帳差額 %v，應為 %v", d, want)
		}
	}
	t.Run("少寫一筆帳本分錄", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		w := f.bet("r1", alice, rules.AreaPlayer, 100)
		f.j.Settled("r1", hms(0, 20), f.results(rules.PlayerWins, []wager{w})) // 帳本沒寫派彩
		check(t, f, [3]int64{0, 200, 0})
	})
	t.Run("多一筆找不到任何紀錄的分錄", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.settle(hms(0, 20), rules.BankerWins, f.bet("r1", alice, rules.AreaPlayer, 100))
		f.now = hms(3, 0)
		f.j.Posted(wager{round: "r9", p: bob, id: "ffff", area: rules.AreaBanker, stake: 100}.entry(sim.KindPayout, 195))
		check(t, f, [3]int64{0, -195, 0})
		if ob := opsByMinute(f.query(minutes)); ob[3].ledgerPayout != 195 {
			t.Fatalf("孤兒照自己的時刻（12:03）歸桶：%+v", ob)
		}
	})
	t.Run("結果類分錄的種類和結算紀錄不符是孤兒", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		w := f.bet("r1", alice, rules.AreaPlayer, 100)
		f.now = hms(3, 0)
		f.j.Posted(w.entry(sim.KindPayout, 200))                              // 帳本記派彩
		f.j.Settled("r1", hms(1, 0), f.results(rules.BankerWins, []wager{w})) // 牌桌記輸
		check(t, f, [3]int64{0, -200, 0})
		if ob := opsByMinute(f.query(minutes)); ob[3].ledgerPayout != 200 || ob[1].ledgerPayout != 0 || ob[1].ledgerWager != 100 {
			t.Fatalf("種類不符的派彩照自己的時刻（12:03）歸桶，押注歸結算（12:01）：%+v", ob)
		}
	})
	t.Run("帳本有派彩、遊戲只有未決的押注紀錄", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		w := f.bet("r1", alice, rules.AreaPlayer, 100)
		f.j.Posted(w.entry(sim.KindPayout, 200))
		check(t, f, [3]int64{0, -200, 0})
	})
	t.Run("作廢局不存注（SPEC §9）", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.now = hms(0, 50)
		w1 := f.bet("rv", alice, rules.AreaPlayer, 100)
		f.now = hms(1, 5)
		w2 := f.bet("rv", bob, rules.AreaBanker, 60)
		f.now = hms(1, 20)
		f.j.Voided("rv", f.now)
		f.now = hms(2, 3)
		f.refund(w1)
		f.refund(w2)
		m := f.query(minutes)
		eb, ob := econByMinute(m), opsByMinute(m)
		if eb[0] != (econSum{}) || eb[2] != (econSum{}) || ob[0] != (opsSum{}) || ob[2] != (opsSum{}) {
			t.Fatalf("12:00 與 12:02 不該有這局的金額（沒有孤兒）：經濟 %+v、營運 %+v", eb, ob)
		}
		if eb[1].refund != 160 || ob[1].ledgerWager != 160 || ob[1].refund != 160 || diffs(eb[1], ob[1]) != [3]int64{} {
			t.Fatalf("12:01：經濟 %+v、營運 %+v，三個值都應為 160、差額為 0", eb[1], ob[1])
		}
		f.now = hms(4, 0)
		f.refund(wager{round: "rx", p: carol, id: "eeee", area: rules.AreaTie, stake: 20}) // 找不到作廢局的純退款
		f.now = hms(5, 0)
		f.refund(wager{round: "rv", p: carol, id: "dddd", area: rules.AreaTie, stake: 40}) // 局作廢了，但沒有這個鍵的押注分錄
		if ob := opsByMinute(f.query(minutes)); ob[4].refund != 20 || ob[5].refund != 40 || ob[1].refund != 160 {
			t.Fatalf("找不到作廢局、或找不到押注分錄的純退款都是孤兒，照自己的時刻（12:04、12:05）：%+v", ob)
		}
	})
	t.Run("作廢局少寫一筆退款分錄", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		w := f.bet("rv", alice, rules.AreaPlayer, 100)
		f.bet("rv", bob, rules.AreaBanker, 60)
		f.j.Voided("rv", f.now)
		f.refund(w)
		check(t, f, [3]int64{0, 0, 60})
	})
}

// 驗收 S12：紀錄有上界，整塊丟最舊的；丟過時 Describe 的來源說明寫明。
func TestJournalBounded(t *testing.T) {
	t.Parallel()
	if size := unsafe.Sizeof(rec{}); size != 64 || DefaultLimit*size != 12<<20 {
		t.Fatalf("一筆 %d 位元組、上限 %d 位元組，應為 64 與 12 MiB", size, DefaultLimit*size)
	}
	j := NewJournal("b1", 2*chunkSize, time.Now, FromPlayerID{})
	for i := range 3*chunkSize + 1 {
		j.Voided(fmt.Sprintf("r%d", i), noon)
	}
	if j.Dropped() != 2*chunkSize || len(j.chunks) != 2 {
		t.Fatalf("丟了 %d 筆、留 %d 塊，應為 %d 筆、2 塊", j.Dropped(), len(j.chunks), 2*chunkSize)
	}
	found := false
	for _, s := range NewService(j, "b1", noon).Describe().GetMetricSources() {
		found = found || strings.Contains(s.GetDescription(), fmt.Sprintf("已丟掉最舊的 %d 筆", 2*chunkSize))
	}
	if !found {
		t.Fatal("丟過紀錄時，來源說明要寫明丟了幾筆")
	}
}

// 驗收 D4：統計的玩家維度從玩家編號讀（internal/drill）：演練登入簽出的帶演練與族群，訪客的 UUID 一律是真人。
func TestPlayersFromID(t *testing.T) {
	t.Parallel()
	p, err := drill.NewPlayer("d1", "a")
	if err != nil {
		t.Fatal(err)
	}
	if d := (FromPlayerID{}).Dims(ledger.PlayerID(p)); d != (PlayerDims{Bot: true, Drill: "d1", Cohort: "a"}) {
		t.Fatalf("演練 bot 的維度 %+v", d)
	}
	for _, h := range []ledger.PlayerID{"0f8fad5b-d9cb-469f-a165-70867728950e", "bot.d1.a", "bot..fill.9"} {
		if d := (FromPlayerID{}).Dims(h); d != (PlayerDims{}) {
			t.Fatalf("%q 應該是真人，得 %+v", h, d)
		}
	}
	var _ table.Stats = (*Journal)(nil)
	var _ ledger.Journal = (*Journal)(nil)
}

// L-807：這次開機還沒人下過注就排空，統計紀錄裡只有作廢紀錄（沒有玩家）時，查詢不 panic、沒有列。
func TestQueryVoidOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now = hms(1, 0)
	f.j.Voided("r1", f.now)
	for _, mod := range []func(*pb.QueryStatsRequest){nil, minutes, groupBy(pb.Dimension_DIMENSION_PLAYER_KIND)} {
		res := f.query(mod)
		if n := len(res.GetEconomyRows()) + len(res.GetOperationsRows()); n != 0 {
			t.Fatalf("只有作廢紀錄時不該有列，得 %d 列", n)
		}
	}
}
