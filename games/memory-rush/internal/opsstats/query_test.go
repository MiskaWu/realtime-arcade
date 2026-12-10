package opsstats

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// 驗收 T4：不合 SPEC §4、§7 的請求一律拒絕，不回部分結果。
func TestQueryRejectsBadShapes(t *testing.T) {
	midnight := time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)
	day := 24 * time.Hour
	span := func(b pb.Bucket, from time.Time, d time.Duration) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, ms(from), ms(from.Add(d)) }
	}
	edges := func(b pb.Bucket, from, to int64) func(*pb.QueryStatsRequest) {
		return func(r *pb.QueryStatsRequest) { r.Bucket, r.FromUnixMs, r.ToUnixMs = b, from, to }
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
		{"分桶沒指定", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket_BUCKET_UNSPECIFIED }, invalid},
		{"不認得的分桶", func(r *pb.QueryStatsRequest) { r.Bucket = pb.Bucket(9) }, invalid},
		{"不認得的維度", groupBy(pb.Dimension(8)), invalid},
		{"維度沒指定", groupBy(pb.Dimension_DIMENSION_UNSPECIFIED), invalid},
		{"維度重複", groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_BET_TYPE), invalid},
		{"不認得的玩家種類", filter(&pb.DimensionFilter{PlayerKind: pb.PlayerKind(3)}), invalid},
		{"game_id 有大寫", filter(&pb.DimensionFilter{GameId: proto.String("Memory")}), invalid},
		{"game_id 是空字串", filter(&pb.DimensionFilter{GameId: proto.String("")}), invalid},
		{"drill_id 有大寫", filter(&pb.DimensionFilter{DrillId: proto.String("D1")}), invalid},
		{"bot_cohort 超過 40 字", filter(&pb.DimensionFilter{BotCohort: proto.String(strings.Repeat("a", 41))}), invalid},
		{"rtp_version 是空字串", filter(&pb.DimensionFilter{RtpVersion: proto.String("")}), invalid},
		{"build_version 有空白", filter(&pb.DimensionFilter{BuildVersion: proto.String("v 1")}), invalid},
		{"bet_type 有斜線", filter(&pb.DimensionFilter{BetType: proto.String("memory/card")}), invalid},
		{"bet_type 超過 64 字", filter(&pb.DimensionFilter{BetType: proto.String(strings.Repeat("x", 65))}), invalid},
		{"介面版本不支援", func(r *pb.QueryStatsRequest) { r.InterfaceVersion = 2 }, pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION},
		// 兩端都對齊分鐘、相減會溢位成負數：沒有限值域時整段桶會通過上限檢查掃全表，分鐘桶會在配置桶時 panic。
		{"兩端相減溢位（整段）", edges(pb.Bucket_BUCKET_ALL, -9223372036854720000, 9223372036854720000), invalid},
		{"兩端相減溢位（分鐘桶）", edges(pb.Bucket_BUCKET_MINUTE, -9223372036854720000, 9223372036854720000), invalid},
		{"起點是負數", edges(pb.Bucket_BUCKET_MINUTE, -60_000, 0), invalid},
		{"終點超過 2^53 毫秒", edges(pb.Bucket_BUCKET_MINUTE, 9007199254740000, 9007199254800000), invalid},
	}
	j := store.NewMemory()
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

// 驗收 T5、T7：金額與手算完全相等；押注與命中跨分鐘時兩側落在同一桶；分鐘桶相加等於整段；「輸」不進任何帳本值。
func TestQueryAmounts(t *testing.T) {
	s := amountStore(t)
	res := query(t, s, nil)
	if len(res.GetEconomyRows()) != 1 || len(res.GetOperationsRows()) != 1 {
		t.Fatalf("不分組時各一列：%v", res)
	}
	e, o := res.GetEconomyRows()[0].GetValues(), res.GetOperationsRows()[0].GetValues()
	if e.GetWagerTotal() != 11 || e.GetPayoutTotal() != 114 || e.GetSettlements() != 5 || e.GetRefundTotal() != 3 || e.GetDistinctPlayers() != 2 || e.EventWagerSqSum != nil {
		t.Errorf("經濟列：%v", e)
	}
	if o.GetRounds() != 1 || o.GetDuplicateSettlements() != 0 || o.GetLedgerWagerTotal() != 14 || o.GetLedgerPayoutTotal() != 114 || o.GetLedgerRefundTotal() != 3 {
		t.Errorf("營運列：%v", o)
	}
	if res.GetCompleteUntilUnixMs() != 0 {
		t.Errorf("完整界線應為 0（SPEC §4 過渡規則），得 %d", res.GetCompleteUntilUnixMs())
	}

	// 分鐘桶：12:00 有四發命中；12:01 有跨分鐘的那一發（12:00:58 開火、12:01:01 命中）與兩發退款，局也在 12:01 結束。
	byMin := query(t, s, minutes)
	type want struct{ wager, payout, refund, lw, lp, lr, rounds int64 }
	wants := map[int64]want{
		ms(hms(0, 0)): {9, 104, 0, 9, 104, 0, 0},
		ms(hms(1, 0)): {2, 10, 3, 5, 10, 3, 1},
	}
	got := map[int64]want{}
	for _, r := range byMin.GetEconomyRows() {
		w := got[r.GetBucketStartUnixMs()]
		w.wager, w.payout, w.refund = r.GetValues().GetWagerTotal(), r.GetValues().GetPayoutTotal(), r.GetValues().GetRefundTotal()
		got[r.GetBucketStartUnixMs()] = w
	}
	for _, r := range byMin.GetOperationsRows() {
		w := got[r.GetBucketStartUnixMs()]
		v := r.GetValues()
		w.lw, w.lp, w.lr, w.rounds = v.GetLedgerWagerTotal(), v.GetLedgerPayoutTotal(), v.GetLedgerRefundTotal(), int64(v.GetRounds())
		got[r.GetBucketStartUnixMs()] = w
	}
	if len(got) != len(wants) {
		t.Fatalf("分鐘桶：得 %v，應為 %v", got, wants)
	}
	for b, w := range wants {
		if got[b] != w {
			t.Errorf("%s 那一分鐘：得 %+v，應為 %+v", time.UnixMilli(b).In(taipei).Format("15:04"), got[b], w)
		}
		// 對帳：結算押注 = 帳本押注 − 帳本退款；派彩、退款兩側相等。
		if g := got[b]; g.wager != g.lw-g.lr || g.payout != g.lp || g.refund != g.lr {
			t.Errorf("%s 那一分鐘兩側對不上：%+v", time.UnixMilli(b).In(taipei).Format("15:04"), g)
		}
	}
	if len(byMin.GetBuckets()) != 10 {
		t.Errorf("十分鐘要有 10 個桶，得 %d", len(byMin.GetBuckets()))
	}

	// 依（RTP 版本, 下注種類）分組：每列單一（版本, 種類），帶押注平方和；純退款的下注種類是空字串、不進結算筆數與下注玩家數。
	single := query(t, s, groupBy(pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE))
	type bet struct {
		bet                      string
		wager, payout, refund    int64
		settlements, players, sq uint64
	}
	wantBets := []bet{
		{"", 0, 0, 3, 0, 0, 0},
		{"gpu-boss", 1, 100, 0, 1, 1, 1},
		{"memory-card", 2, 4, 0, 1, 1, 4},
		{"memory-module", 2, 10, 0, 1, 1, 4},
		{"refurb", 1, 0, 0, 1, 1, 1},
		{"ssd", 5, 0, 0, 1, 1, 25},
	}
	rows := single.GetEconomyRows()
	if len(rows) != len(wantBets) {
		t.Fatalf("依下注種類分組：得 %d 列，應為 %d：%v", len(rows), len(wantBets), rows)
	}
	for i, w := range wantBets {
		v, d := rows[i].GetValues(), rows[i].GetDimensions()
		g := bet{d.GetBetType(), v.GetWagerTotal(), v.GetPayoutTotal(), v.GetRefundTotal(), v.GetSettlements(), v.GetDistinctPlayers(), uint64(v.GetEventWagerSqSum())}
		if g != w || d.GetRtpVersion() != "1" || v.EventWagerSqSum == nil {
			t.Errorf("第 %d 列：得 %+v（rtp %q、平方和 %v），應為 %+v", i, g, d.GetRtpVersion(), v.EventWagerSqSum, w)
		}
	}
}

// 驗收 T6：重複結算照 SPEC §6.2。每個例子都繞過寫入路徑直接寫進紀錄。
func TestDuplicateSettlements(t *testing.T) {
	cases := []struct {
		name  string
		build func() *game
		mod   func(*pb.QueryStatsRequest)
		total uint64
		at    map[int]uint64 // 分鐘 → 次數
	}{
		{"正常資料：不同座位同一個用戶端序號、一筆押注加一筆結果，都是 0", amountGame, nil, 0, nil},
		{"同一分鐘", func() *game { return amountGame().settle(0, 1, hms(0, 15), 2, 4, "memory-card") }, nil, 1, map[int]uint64{0: 1}},
		{"跨分鐘", func() *game { return amountGame().settle(0, 1, hms(2, 0), 2, 4, "memory-card") }, nil, 1, map[int]uint64{2: 1}},
		{"重複的退款紀錄", func() *game { return amountGame().refundRec(0, 4, hms(1, 20), 2) }, nil, 1, map[int]uint64{1: 1}},
		{"命中又退款", func() *game { return amountGame().refundRec(0, 1, hms(0, 50), 2) }, nil, 1, map[int]uint64{0: 1}},
		{"跨部署版本：依版本過濾時歸到第 2 筆的版本", func() *game {
			g := amountGame()
			g.build = "b2"
			return g.settle(0, 1, hms(0, 15), 2, 4, "memory-card")
		}, filter(&pb.DimensionFilter{BuildVersion: proto.String("b2")}), 1, map[int]uint64{0: 1}},
		{"跨部署版本：另一個版本是 0", func() *game {
			g := amountGame()
			g.build = "b2"
			return g.settle(0, 1, hms(0, 15), 2, 4, "memory-card")
		}, filter(&pb.DimensionFilter{BuildVersion: proto.String("b1")}), 0, nil},
		{
			"場外的重複：只查那一分鐘也抓得到", func() *game { return amountGame().settle(0, 1, hms(9, 0), 2, 4, "memory-card") },
			func(r *pb.QueryStatsRequest) { r.FromUnixMs = ms(hms(9, 0)) }, 1,
			map[int]uint64{9: 1},
		},
		{"來源換手：12:00 仍是 1、12:05 是 0、12:06 是 1", func() *game {
			return newGame(hms(1, 0), 0).
				entry(0, 7, hms(0, 9), opsrec.EntryWager, 2).settle(0, 7, hms(0, 10), 2, 4, "memory-card").
				entry(0, 7, hms(0, 10), opsrec.EntryPayout, 4).entry(0, 7, hms(0, 10), opsrec.EntryPayout, 4).
				settle(0, 7, hms(5, 0), 2, 4, "memory-card").settle(0, 7, hms(6, 0), 2, 4, "memory-card")
		}, nil, 2, map[int]uint64{0: 1, 6: 1}},
		{"來源換手之前：12:00 是 1", func() *game {
			return newGame(hms(1, 0), 0).
				entry(0, 7, hms(0, 9), opsrec.EntryWager, 2).settle(0, 7, hms(0, 10), 2, 4, "memory-card").
				entry(0, 7, hms(0, 10), opsrec.EntryPayout, 4).entry(0, 7, hms(0, 10), opsrec.EntryPayout, 4)
		}, nil, 1, map[int]uint64{0: 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := storeOf(t, c.build())
			all := query(t, s, c.mod)
			if got := opsTotal(all, -1, dups); got != c.total {
				t.Fatalf("整段：得 %d 次重複，應為 %d", got, c.total)
			}
			byMin := query(t, s, both(minutes, func(r *pb.QueryStatsRequest) {
				if c.mod != nil {
					c.mod(r)
				}
			}))
			if got := opsTotal(byMin, -1, dups); got != c.total {
				t.Fatalf("分鐘桶相加得 %d，應等於整段 %d", got, c.total)
			}
			for m := range 10 {
				if got := opsTotal(byMin, m, dups); got != c.at[m] {
					t.Errorf("12:%02d：得 %d 次，應為 %d", m, got, c.at[m])
				}
			}
		})
	}
}

// 驗收 T7：帳本對帳抓得到少寫、多寫（孤兒）、結果種類不符；三個差額在正常資料都是 0（TestQueryAmounts）。
func TestLedgerReconciliation(t *testing.T) {
	cases := []struct {
		name  string
		build func() *game
	}{
		{"少寫一筆派彩分錄", func() *game {
			return newGame(hms(1, 0), 0).entry(0, 1, hms(0, 9), opsrec.EntryWager, 2).settle(0, 1, hms(0, 10), 2, 4, "memory-card")
		}},
		{"少寫一筆押注分錄", func() *game {
			return newGame(hms(1, 0), 0).settle(0, 1, hms(0, 10), 2, 4, "memory-card").entry(0, 1, hms(0, 10), opsrec.EntryPayout, 4)
		}},
		{"多一筆找不到紀錄的派彩分錄（孤兒）", func() *game {
			return amountGame().entry(0, 99, hms(0, 30), opsrec.EntryPayout, 7)
		}},
		{"多一筆找不到紀錄的押注分錄（孤兒）", func() *game {
			return amountGame().entry(0, 99, hms(0, 30), opsrec.EntryWager, 7)
		}},
		{"結果種類不符：沒有派彩的結算對上派彩分錄", func() *game {
			return newGame(hms(1, 0), 0).entry(0, 1, hms(0, 9), opsrec.EntryWager, 2).settle(0, 1, hms(0, 10), 2, 0, "ssd").
				entry(0, 1, hms(0, 10), opsrec.EntryPayout, 5)
		}},
		{"退款紀錄少了純退款分錄", func() *game {
			return newGame(hms(1, 0), 0).entry(0, 1, hms(0, 9), opsrec.EntryWager, 2).refundRec(0, 1, hms(0, 50), 2)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := query(t, storeOf(t, c.build()), nil)
			var wager, payout, refund int64
			for _, r := range res.GetEconomyRows() {
				wager += r.GetValues().GetWagerTotal()
				payout += r.GetValues().GetPayoutTotal()
				refund += r.GetValues().GetRefundTotal()
			}
			for _, r := range res.GetOperationsRows() {
				v := r.GetValues()
				wager -= v.GetLedgerWagerTotal() - v.GetLedgerRefundTotal()
				payout -= v.GetLedgerPayoutTotal()
				refund -= v.GetLedgerRefundTotal()
			}
			if wager == 0 && payout == 0 && refund == 0 {
				t.Errorf("三個差額都是 0，對帳沒抓到")
			}
		})
	}
}

// 驗收 T8：局數與玩家數。
func TestRoundsAndPlayers(t *testing.T) {
	// 第二場：真人只有一發退款、沒有開出結果，bot 有一發命中；這一場只在 bot 那一列算一局。
	second := newGame(hms(5, 0), 0).refund(0, 1, hms(4, 0), hms(4, 10), 1).shot(2, 1, hms(4, 20), hms(4, 21), 1, 0, "memory-card")
	s := storeOf(t, amountGame(), second)
	human, bot := pb.PlayerKind_PLAYER_KIND_HUMAN, pb.PlayerKind_PLAYER_KIND_BOT

	if got := opsTotal(query(t, s, nil), -1, func(v *pb.OperationsValues) uint64 { return v.GetRounds() }); got != 2 {
		t.Errorf("不分組：兩場各算一次，得 %d", got)
	}
	res := query(t, s, groupBy(pb.Dimension_DIMENSION_PLAYER_KIND, pb.Dimension_DIMENSION_BOT_COHORT))
	rounds := map[pb.PlayerKind]uint64{}
	for _, r := range res.GetOperationsRows() {
		d := r.GetDimensions()
		rounds[d.GetPlayerKind()] += r.GetValues().GetRounds()
		if (d.GetPlayerKind() == bot) != (d.GetBotCohort() == fillCohort) {
			t.Errorf("補位 bot 的族群是 fill、真人是空字串：%v", d)
		}
	}
	if rounds[human] != 1 || rounds[bot] != 2 {
		t.Errorf("依玩家種類分組：真人 1 場、bot 2 場，得 %v", rounds)
	}
	players := map[pb.PlayerKind]uint64{}
	for _, r := range res.GetEconomyRows() {
		players[r.GetDimensions().GetPlayerKind()] += r.GetValues().GetDistinctPlayers()
	}
	if players[human] != 1 || players[bot] != 2 {
		t.Errorf("下注玩家數：真人 1（只有退款的那場不算）、bot 2（兩場各一個補位座位），得 %v", players)
	}
	// 一場跨分鐘時，局數歸在結束那一分鐘（12:01:30）。
	byMin := query(t, storeOf(t, amountGame()), minutes)
	if r0, r1 := opsTotal(byMin, 0, func(v *pb.OperationsValues) uint64 { return v.GetRounds() }),
		opsTotal(byMin, 1, func(v *pb.OperationsValues) uint64 { return v.GetRounds() }); r0 != 0 || r1 != 1 {
		t.Errorf("局數應在 12:01：12:00 得 %d、12:01 得 %d", r0, r1)
	}
}

// 驗收 T4：列數超過 10,000 時整個拒絕，不截斷；不分組時收。
func TestQueryRejectsTooManyRows(t *testing.T) {
	midnight := time.Date(2026, 12, 10, 0, 0, 0, 0, taipei)
	targets := []string{"memory-card", "memory-module", "ssd", "refurb", "gpu-boss"}
	s := store.NewMemory()
	for m := range 1440 { // 1,440 分鐘 × 5 種 × 2 種玩家 = 14,400 列
		at := midnight.Add(time.Duration(m)*time.Minute + 10*time.Second)
		g := newGame(at.Add(20*time.Second), 0)
		for i, target := range targets {
			g.shot(0, uint32(i+1), at, at, 1, 0, target).shot(1, uint32(i+1), at, at, 1, 0, target)
		}
		if err := s.SaveMatch(t.Context(), g.m); err != nil {
			t.Fatal(err)
		}
	}
	day := func(r *pb.QueryStatsRequest) { r.FromUnixMs, r.ToUnixMs = ms(midnight), ms(midnight.Add(24*time.Hour)) }
	e := queryErr(t, s, both(day, minutes, groupBy(pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_PLAYER_KIND)))
	if e.Code != pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS || e.Status != http.StatusBadRequest {
		t.Fatalf("得 %d %s，應該是 400 TOO_MANY_ROWS", e.Status, e.Code)
	}
	res := query(t, s, both(day, minutes))
	if len(res.GetEconomyRows()) != 1440 || len(res.GetOperationsRows()) != 1440 {
		t.Fatalf("不分組時每分鐘一列：經濟 %d、營運 %d", len(res.GetEconomyRows()), len(res.GetOperationsRows()))
	}
}

// 驗收 T4：日桶依台北的午夜切；營運列沒有 RTP 版本與下注種類；過濾這兩個時營運列是空的。
func TestQueryShapes(t *testing.T) {
	late := time.Date(2026, 12, 9, 23, 59, 0, 0, taipei)
	early := time.Date(2026, 12, 10, 0, 1, 0, 0, taipei) // UTC 還是 12/9
	s := storeOf(t, newGame(late.Add(30*time.Second), 0).shot(0, 1, late, late, 1, 0, "ssd"),
		newGame(early.Add(30*time.Second), 0).shot(0, 1, early, early, 2, 0, "ssd"))
	res := query(t, s, func(r *pb.QueryStatsRequest) {
		r.Bucket = pb.Bucket_BUCKET_DAY
		r.FromUnixMs, r.ToUnixMs = ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)), ms(time.Date(2026, 12, 11, 0, 0, 0, 0, taipei))
	})
	rows := res.GetEconomyRows()
	if len(rows) != 2 || rows[0].GetBucketStartUnixMs() != ms(time.Date(2026, 12, 9, 0, 0, 0, 0, taipei)) || rows[1].GetValues().GetWagerTotal() != 2 {
		t.Fatalf("兩場應分在台北的 12/9 與 12/10：%v", rows)
	}

	all := query(t, amountStore(t), groupBy(pb.Dimension_DIMENSION_GAME_ID, pb.Dimension_DIMENSION_RTP_VERSION, pb.Dimension_DIMENSION_BET_TYPE, pb.Dimension_DIMENSION_BUILD_VERSION))
	for _, r := range all.GetOperationsRows() {
		if d := r.GetDimensions(); d.GetBetType() != "" || d.GetRtpVersion() != "" || d.GetGameId() != GameID || d.GetBuildVersion() != "b1" {
			t.Errorf("營運列的維度不對：%v", d)
		}
	}
	for _, f := range []*pb.DimensionFilter{{RtpVersion: proto.String("1")}, {BetType: proto.String("ssd")}} {
		res := query(t, amountStore(t), filter(f))
		if len(res.GetOperationsRows()) != 0 || len(res.GetEconomyRows()) != 1 {
			t.Errorf("過濾 %v：營運列 %d（應為 0）、經濟列 %d（應為 1）", f, len(res.GetOperationsRows()), len(res.GetEconomyRows()))
		}
	}
}

// 驗收 T7：對不上的分錄是孤兒，歸到分錄自己的時刻（SPEC §6.3）。結果種類不符（沒有派彩的結算對上派彩分錄）也是孤兒。
func TestOrphansUseTheirOwnTime(t *testing.T) {
	g := newGame(hms(3, 0), 0).entry(0, 1, hms(0, 9), opsrec.EntryWager, 2).settle(0, 1, hms(0, 10), 2, 0, "ssd").
		entry(0, 1, hms(2, 0), opsrec.EntryPayout, 5).entry(0, 2, hms(2, 30), opsrec.EntryWager, 7)
	res := query(t, storeOf(t, g), minutes)
	payout := func(v *pb.OperationsValues) uint64 { return uint64(v.GetLedgerPayoutTotal()) }
	wager := func(v *pb.OperationsValues) uint64 { return uint64(v.GetLedgerWagerTotal()) }
	if p0, p2 := opsTotal(res, 0, payout), opsTotal(res, 2, payout); p0 != 0 || p2 != 5 {
		t.Errorf("種類不符的派彩分錄應在 12:02（自己的時刻）：12:00 得 %d、12:02 得 %d", p0, p2)
	}
	if w0, w2 := opsTotal(res, 0, wager), opsTotal(res, 2, wager); w0 != 2 || w2 != 7 {
		t.Errorf("押注分錄：對上結算的在 12:00、孤兒在 12:02，得 %d、%d", w0, w2)
	}
}
