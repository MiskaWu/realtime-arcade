package opsstats

import (
	"cmp"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// GameID 是百家樂在營運統計裡的遊戲代號（等於 games/<id>）。
const GameID = "baccarat"

// InterfaceVersion 是本遊戲實作的介面語意版本（SPEC §8）。
const InterfaceVersion = 1

// RTPVersion 是這個行程的 RTP 版本名（game-rules §10）：跟著 rules_version 走。
var RTPVersion = "baccarat-r" + strconv.Itoa(rules.Version)

// betTypes 是下注種類（game-rules §10）：三區。
var betTypes = [rules.NumAreas + 1]string{rules.AreaPlayer: "player", rules.AreaBanker: "banker", rules.AreaTie: "tie"}

func betType(a rules.Area) string {
	if int(a) >= len(betTypes) {
		return ""
	}
	return betTypes[a]
}

// 查詢的限制（SPEC §4）。
const (
	minuteMS = int64(60_000)
	hourMS   = 60 * minuteMS
	dayMS    = 24 * hourMS
	// taipeiMS 是台北時間（UTC+8，無日光節約）相對 UTC 的位移：日桶的邊界是台北的午夜。
	taipeiMS = 8 * hourMS
	maxRows  = 10_000
	// maxUnixMS 是範圍兩端的上限 2^53 毫秒（約西元 287396 年；前端的 number 也能精確表示）。
	// 兩端先限在 [0, maxUnixMS]，之後的相減、加時區位移與分桶都不會溢位（lessons L-806）。
	maxUnixMS = int64(1) << 53
)

// maxRange 是各分桶的範圍上限。
var maxRange = map[pb.Bucket]int64{
	pb.Bucket_BUCKET_MINUTE: dayMS,
	pb.Bucket_BUCKET_HOUR:   31 * dayMS,
	pb.Bucket_BUCKET_DAY:    366 * dayMS,
	pb.Bucket_BUCKET_ALL:    366 * dayMS,
}

// 維度字串的格式（SPEC §3），一律整串比對。
var (
	gamePattern    = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	labelPattern   = regexp.MustCompile(`^[a-z0-9-]{0,40}$`) // 演練編號與族群：空字串合法
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func invalid(format string, args ...any) *opsmetrics.Error {
	return &opsmetrics.Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, Message: fmt.Sprintf(format, args...)}
}

// dims 是一列的維度值；不在 group_by 裡的維度是零值（全部加總）。
type dims struct {
	game          string
	kind          pb.PlayerKind
	drill, cohort string
	rtp, build    string
	bet           string
}

func (d dims) proto() *pb.Dimensions {
	return &pb.Dimensions{GameId: d.game, PlayerKind: d.kind, DrillId: d.drill, BotCohort: d.cohort, RtpVersion: d.rtp, BuildVersion: d.build, BetType: d.bet}
}

// compareDims 依 Dimension 的編號順序比較（SPEC §4）：遊戲、玩家種類、演練、族群、RTP 版本、部署版本、下注種類。字串以位元組序。
func compareDims(a, b dims) int {
	return cmp.Or(cmp.Compare(a.game, b.game), cmp.Compare(a.kind, b.kind), cmp.Compare(a.drill, b.drill),
		cmp.Compare(a.cohort, b.cohort), cmp.Compare(a.rtp, b.rtp), cmp.Compare(a.build, b.build), cmp.Compare(a.bet, b.bet))
}

// plan 是驗證過的查詢。
type plan struct {
	from, to int64
	bucket   pb.Bucket
	group    map[pb.Dimension]bool
	filter   *pb.DimensionFilter
	// single：列一定是單一（RTP 版本, 下注種類），event_wager_sq_sum 才有值（SPEC §6.1.1）。
	single bool
	// noOps：filter 指定了 RTP 版本或下注種類，operations_rows 是空的（SPEC §4「過濾」）。
	noOps bool
	// emptyDrill：外殼要排除演練編號為空的紀錄（營運後台範圍，platform/opsmetrics/SPEC.md §2）。放在 match 裡，
	// 累加、重複計數與列數上限都先經過它。
	emptyDrill bool
}

// validate 依 SPEC §4、§7 檢查請求；不認得的值一律拒絕，不回部分結果。
func validate(req *pb.QueryStatsRequest) (*plan, *opsmetrics.Error) {
	if req.GetInterfaceVersion() != InterfaceVersion {
		return nil, &opsmetrics.Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, Message: fmt.Sprintf("interface_version 只支援 %d", InterfaceVersion)}
	}
	p := &plan{from: req.GetFromUnixMs(), to: req.GetToUnixMs(), bucket: req.GetBucket(), group: map[pb.Dimension]bool{}, filter: req.GetFilter()}
	limit, ok := maxRange[p.bucket]
	if !ok {
		return nil, invalid("bucket 不認得")
	}
	if p.from < 0 || p.to > maxUnixMS {
		return nil, invalid("範圍兩端要在 0 到 2^53 毫秒之間")
	}
	if p.from >= p.to {
		return nil, invalid("from_unix_ms 要早於 to_unix_ms")
	}
	if !p.aligned(p.from) || !p.aligned(p.to) {
		return nil, invalid("範圍兩端要對齊分桶的邊界（台北時間）")
	}
	if p.to-p.from > limit {
		return nil, &opsmetrics.Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_RANGE_TOO_LARGE, Message: "範圍超過這種分桶的上限"}
	}
	for _, d := range req.GetGroupBy() {
		if d <= pb.Dimension_DIMENSION_UNSPECIFIED || d > pb.Dimension_DIMENSION_BET_TYPE {
			return nil, invalid("group_by 有不認得的維度")
		}
		if p.group[d] {
			return nil, invalid("group_by 的維度重複")
		}
		p.group[d] = true
	}
	if p.filter == nil {
		p.filter = &pb.DimensionFilter{}
	}
	if err := checkFilter(p.filter); err != nil {
		return nil, err
	}
	f := p.filter
	p.single = (p.group[pb.Dimension_DIMENSION_RTP_VERSION] || f.RtpVersion != nil) && (p.group[pb.Dimension_DIMENSION_BET_TYPE] || f.BetType != nil)
	p.noOps = f.RtpVersion != nil || f.BetType != nil
	return p, nil
}

func checkFilter(f *pb.DimensionFilter) *opsmetrics.Error {
	switch f.GetPlayerKind() {
	case pb.PlayerKind_PLAYER_KIND_UNSPECIFIED, pb.PlayerKind_PLAYER_KIND_HUMAN, pb.PlayerKind_PLAYER_KIND_BOT:
	default:
		return invalid("filter.player_kind 不認得")
	}
	checks := []struct {
		name  string
		value *string
		ok    func(string) bool
	}{
		{"game_id", f.GameId, gamePattern.MatchString},
		{"drill_id", f.DrillId, labelPattern.MatchString},
		{"bot_cohort", f.BotCohort, labelPattern.MatchString},
		{"rtp_version", f.RtpVersion, versionPattern.MatchString},
		{"build_version", f.BuildVersion, versionPattern.MatchString},
		{"bet_type", f.BetType, func(s string) bool { return s == "" || versionPattern.MatchString(s) }},
	}
	for _, c := range checks {
		if c.value != nil && !c.ok(*c.value) {
			return invalid("filter.%s 的格式不對", c.name)
		}
	}
	return nil
}

// floor 把 at 往前對齊到 size 的邊界；邊界在 (邊界 + offset) 整除 size 的時刻。
func floor(at, size, offset int64) int64 {
	m := (at + offset) % size
	if m < 0 {
		m += size
	}
	return at - m
}

func (p *plan) aligned(at int64) bool {
	switch p.bucket {
	case pb.Bucket_BUCKET_HOUR:
		return floor(at, hourMS, taipeiMS) == at
	case pb.Bucket_BUCKET_DAY:
		return floor(at, dayMS, taipeiMS) == at
	case pb.Bucket_BUCKET_MINUTE, pb.Bucket_BUCKET_ALL, pb.Bucket_BUCKET_UNSPECIFIED: // 分鐘桶與 BUCKET_ALL 只需對齊分鐘
	}
	return floor(at, minuteMS, 0) == at
}

func (p *plan) bucketOf(at int64) int64 {
	switch p.bucket {
	case pb.Bucket_BUCKET_MINUTE:
		return floor(at, minuteMS, 0)
	case pb.Bucket_BUCKET_HOUR:
		return floor(at, hourMS, taipeiMS)
	case pb.Bucket_BUCKET_DAY:
		return floor(at, dayMS, taipeiMS)
	case pb.Bucket_BUCKET_ALL, pb.Bucket_BUCKET_UNSPECIFIED: // 整段一桶
	}
	return p.from
}

func (p *plan) buckets() []*pb.BucketInfo {
	step := map[pb.Bucket]int64{pb.Bucket_BUCKET_MINUTE: minuteMS, pb.Bucket_BUCKET_HOUR: hourMS, pb.Bucket_BUCKET_DAY: dayMS}[p.bucket]
	if step == 0 {
		return []*pb.BucketInfo{{BucketStartUnixMs: p.from}}
	}
	out := make([]*pb.BucketInfo, 0, (p.to-p.from)/step)
	for b := p.from; b < p.to; b += step {
		out = append(out, &pb.BucketInfo{BucketStartUnixMs: b})
	}
	return out
}

func (p *plan) in(at int64) bool { return at >= p.from && at < p.to }

// match 依排除條件與 filter 判斷；ops 為真時不看 RTP 版本與下注種類（營運列沒有這兩個維度）。
func (p *plan) match(d dims, ops bool) bool {
	f := p.filter
	if p.emptyDrill && d.drill == "" {
		return false
	}
	eq := func(want *string, got string) bool { return want == nil || *want == got }
	if k := f.GetPlayerKind(); k != pb.PlayerKind_PLAYER_KIND_UNSPECIFIED && k != d.kind {
		return false
	}
	if !eq(f.GameId, d.game) || !eq(f.DrillId, d.drill) || !eq(f.BotCohort, d.cohort) || !eq(f.BuildVersion, d.build) {
		return false
	}
	return ops || eq(f.RtpVersion, d.rtp) && eq(f.BetType, d.bet)
}

// mask 只留 group_by 裡的維度；營運列另外清掉 RTP 版本與下注種類（SPEC §3）。
func (p *plan) mask(d dims, ops bool) dims {
	var out dims
	keep := func(dim pb.Dimension, dst *string, src string) {
		if p.group[dim] {
			*dst = src
		}
	}
	keep(pb.Dimension_DIMENSION_GAME_ID, &out.game, d.game)
	if p.group[pb.Dimension_DIMENSION_PLAYER_KIND] {
		out.kind = d.kind
	}
	keep(pb.Dimension_DIMENSION_DRILL_ID, &out.drill, d.drill)
	keep(pb.Dimension_DIMENSION_BOT_COHORT, &out.cohort, d.cohort)
	keep(pb.Dimension_DIMENSION_BUILD_VERSION, &out.build, d.build)
	if !ops {
		keep(pb.Dimension_DIMENSION_RTP_VERSION, &out.rtp, d.rtp)
		keep(pb.Dimension_DIMENSION_BET_TYPE, &out.bet, d.bet)
	}
	return out
}

// dimsOf 是（玩家維度 tag、寫入行程 build、下注區 area）的維度。RTP 版本是這個行程的版本：一個行程只有一個 rules_version。
func (v *view) dimsOf(tag uint32, build uint16, area rules.Area) dims {
	t := v.tags[tag]
	kind := pb.PlayerKind_PLAYER_KIND_HUMAN
	if t.Bot {
		kind = pb.PlayerKind_PLAYER_KIND_BOT
	}
	return dims{game: GameID, kind: kind, drill: t.Drill, cohort: t.Cohort, rtp: RTPVersion, build: v.builds[build], bet: betType(area)}
}

// skey 是結算鍵（SPEC §6.2）：（玩家, bet_id）。
type skey struct{ player, bet uint64 }

func keyOf(r *rec) skey { return skey{r.player, r.bet} }

// source 是 SPEC §6.2 的三種來源（順序就是同一時刻時的取用順序）；不是來源的紀錄回 -1。
func source(r *rec) int {
	switch {
	case r.kind == kindSettled:
		return 0
	case r.kind == kindEntry && r.entry == sim.KindBet:
		return 1
	case r.kind == kindEntry:
		return 2
	}
	return -1
}

// how 是一筆紀錄怎麼歸屬（SPEC §4、§6.3）。
type how uint8

const (
	ownTime  how = iota // 結算紀錄自己的；或找不到該有的遊戲紀錄（孤兒），用分錄自己的
	bySettle            // 分錄：用同一個鍵最早的結算紀錄
	byVoid              // 分錄：作廢局不存注，用局的作廢紀錄
	pending             // 押注分錄：遊戲有押注紀錄、還沒開出結果也沒作廢，不在任何一側
)

// placed 是一筆紀錄歸到的時刻與維度。
type placed struct {
	at  int64
	seq int
	d   dims
}

// index 是第一趟走過全部紀錄得到的對照：每個結算鍵最早的結算紀錄、每局最早的作廢紀錄、收下過的注、有押注分錄的鍵，
// 以及每個鍵在三種來源各有幾筆。
type index struct {
	settled  map[skey]*rec
	voids    map[uint64]*rec
	accepted map[skey]bool
	wagered  map[skey]bool
	counts   map[skey][3]int
}

func indexOf(v *view) index {
	ix := index{settled: map[skey]*rec{}, voids: map[uint64]*rec{}, accepted: map[skey]bool{}, wagered: map[skey]bool{}, counts: map[skey][3]int{}}
	v.each(func(_ int, r *rec) {
		k := keyOf(r)
		if s := source(r); s >= 0 {
			c := ix.counts[k]
			c[s]++
			ix.counts[k] = c
		}
		switch r.kind {
		case kindSettled:
			if cur, ok := ix.settled[k]; !ok || r.at < cur.at {
				ix.settled[k] = r
			}
		case kindVoided:
			if cur, ok := ix.voids[r.round]; !ok || r.at < cur.at {
				ix.voids[r.round] = r
			}
		case kindAccepted:
			ix.accepted[k] = true
		case kindEntry:
			if r.entry == sim.KindBet {
				ix.wagered[k] = true
			}
		}
	})
	return ix
}

// place 是 SPEC §4 的歸屬時刻表加 §6.3 的孤兒判定：
//   - 結算紀錄用自己的時刻（發完牌）與維度。
//   - 押注分錄：有結算紀錄用最早那筆的；沒有而這局作廢了，用作廢紀錄的時刻與寫下它的行程（作廢局不存注）；
//     都沒有而牌桌收下過，是未決；連收下都沒有就是孤兒。
//   - 輸、和局退注、派彩分錄：結算紀錄的種類要相同，否則是孤兒。
//   - 純退款分錄：局要作廢、同一個鍵要有押注分錄，否則是孤兒。
func (ix *index) place(v *view, seq int, r *rec) (placed, how) {
	if r.kind == kindVoided { // 作廢紀錄沒有玩家（tag 是零值、不是索引），不進任何列，也不查玩家維度（L-807）
		return placed{at: r.at, seq: seq}, ownTime
	}
	own := placed{at: r.at, seq: seq, d: v.dimsOf(r.tag, r.build, r.area)}
	if r.kind != kindEntry {
		return own, ownTime
	}
	k := keyOf(r)
	s, settled := ix.settled[k]
	vd, voided := ix.voids[r.round]
	switch r.entry {
	case sim.KindBet:
		switch {
		case settled:
			return placed{at: s.at, seq: seq, d: v.dimsOf(s.tag, s.build, s.area)}, bySettle
		case voided:
			return placed{at: vd.at, seq: seq, d: v.dimsOf(r.tag, vd.build, r.area)}, byVoid
		case ix.accepted[k]:
			return own, pending
		}
	case sim.KindLose, sim.KindPush, sim.KindPayout:
		if settled && s.entry == r.entry {
			return placed{at: s.at, seq: seq, d: v.dimsOf(s.tag, s.build, s.area)}, bySettle
		}
	case sim.KindRefund:
		if voided && ix.wagered[k] {
			return placed{at: vd.at, seq: seq, d: v.dimsOf(r.tag, vd.build, r.area)}, byVoid
		}
	}
	return own, ownTime
}

type gkey struct {
	bucket int64
	d      dims
}

type econAcc struct {
	wager, payout, refund int64
	settlements           uint64
	hands                 map[uint64]int64 // 每一手這一列的押注合計：平方和要先加總再平方（SHARED_ROUND）
	players               map[uint64]struct{}
}

type opsAcc struct {
	rounds                map[uint64]struct{} // 這一列的玩家有押注開出結果的手
	dups                  uint64
	wager, payout, refund int64
}

// run 對一個快照算出回應。只讀快照，所以同一個回應裡的資料來自同一個讀取點。
func run(v view, p *plan) (*pb.QueryStatsResponse, *opsmetrics.Error) {
	ix := indexOf(&v)
	econ := map[gkey]*econAcc{}
	ops := map[gkey]*opsAcc{}
	econAt := func(pl placed) *econAcc {
		k := gkey{p.bucketOf(pl.at), p.mask(pl.d, false)}
		a := econ[k]
		if a == nil {
			a = &econAcc{hands: map[uint64]int64{}, players: map[uint64]struct{}{}}
			econ[k] = a
		}
		return a
	}
	opsAt := func(at int64, d dims) *opsAcc {
		k := gkey{p.bucketOf(at), p.mask(d, true)}
		a := ops[k]
		if a == nil {
			a = &opsAcc{rounds: map[uint64]struct{}{}}
			ops[k] = a
		}
		return a
	}
	dupSources := map[skey]*[3][]placed{}
	v.each(func(seq int, r *rec) {
		pl, h := ix.place(&v, seq, r)
		if s := source(r); s >= 0 {
			if c := ix.counts[keyOf(r)]; max(c[0], c[1], c[2]) > 1 {
				ds := dupSources[keyOf(r)]
				if ds == nil {
					ds = &[3][]placed{}
					dupSources[keyOf(r)] = ds
				}
				ds[s] = append(ds[s], pl)
			}
		}
		if h == pending || !p.in(pl.at) {
			return
		}
		econOK, opsOK := p.match(pl.d, false), !p.noOps && p.match(pl.d, true)
		switch {
		case r.kind == kindSettled:
			if econOK {
				a := econAt(pl)
				a.wager += r.amount
				a.payout += r.ret
				a.settlements++
				a.hands[r.round] += r.amount
				a.players[r.player] = struct{}{}
			}
			if opsOK {
				opsAt(pl.at, pl.d).rounds[r.round] = struct{}{}
			}
		case r.kind != kindEntry:
		case r.entry == sim.KindBet:
			if h == byVoid && econOK { // 作廢局不存注：遊戲那一側的退款就是帳本依局列出的押注（SPEC §6.3）
				econAt(pl).refund += r.amount
			}
			if opsOK {
				opsAt(pl.at, pl.d).wager += r.amount
			}
		case r.entry == sim.KindPush || r.entry == sim.KindPayout:
			if opsOK {
				opsAt(pl.at, pl.d).payout += r.amount
			}
		case r.entry == sim.KindRefund:
			if opsOK {
				opsAt(pl.at, pl.d).refund += r.amount
			}
		}
	})
	if !p.noOps {
		countDuplicates(p, dupSources, opsAt)
	}
	if len(econ) > maxRows || len(ops) > maxRows {
		return nil, &opsmetrics.Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS, Message: "列數超過上限，請縮小範圍或減少分組"}
	}
	return &pb.QueryStatsResponse{
		EconomyRows: economyRows(p, econ), OperationsRows: operationsRows(ops), Buckets: p.buckets(),
		// 不提供界線（SPEC §4 過渡規則）：統計紀錄在記憶體，重啟就清空，「重跑相同」做不到。
		CompleteUntilUnixMs: 0,
	}, nil
}

// countDuplicates 是 SPEC §6.2 第 3 點：一個鍵的第 k 次重複（k ≥ 2）在至少一種來源有 k 筆時存在，
// 歸到各來源第 k 筆裡時刻最早的那一筆；時刻相同依「結算紀錄、押注類、結果類」取。
// 每一種來源各自依（時刻, 寫入順序）排序。只取筆數最多的那一種來源的算法，會讓重複在別的來源變多時搬到別的桶。
func countDuplicates(p *plan, keys map[skey]*[3][]placed, at func(int64, dims) *opsAcc) {
	for _, s := range keys {
		n := 0
		for i := range s {
			slices.SortFunc(s[i], func(a, b placed) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.seq, b.seq)) })
			n = max(n, len(s[i]))
		}
		for k := 2; k <= n; k++ {
			var best *placed
			for i := range s {
				if len(s[i]) >= k && (best == nil || s[i][k-1].at < best.at) {
					best = &s[i][k-1]
				}
			}
			if p.in(best.at) && p.match(best.d, true) {
				at(best.at, best.d).dups++
			}
		}
	}
}

func economyRows(p *plan, m map[gkey]*econAcc) []*pb.EconomyRow {
	out := make([]*pb.EconomyRow, 0, len(m))
	for _, k := range sortedKeys(m) {
		a := m[k]
		if a.wager == 0 && a.payout == 0 && a.settlements == 0 && a.refund == 0 {
			continue
		}
		v := &pb.EconomyValues{
			WagerTotal: a.wager, PayoutTotal: a.payout, Settlements: a.settlements, RefundTotal: a.refund, DistinctPlayers: uint64(len(a.players)),
		}
		if p.single {
			var sq, w big.Int
			for _, x := range a.hands {
				w.SetInt64(x)
				sq.Add(&sq, w.Mul(&w, &w))
			}
			f, _ := new(big.Float).SetInt(&sq).Float64()
			v.EventWagerSqSum = &f
		}
		out = append(out, &pb.EconomyRow{BucketStartUnixMs: k.bucket, Dimensions: k.d.proto(), Values: v})
	}
	return out
}

func operationsRows(m map[gkey]*opsAcc) []*pb.OperationsRow {
	out := make([]*pb.OperationsRow, 0, len(m))
	for _, k := range sortedKeys(m) {
		a := m[k]
		if len(a.rounds) == 0 && a.dups == 0 && a.wager == 0 && a.payout == 0 && a.refund == 0 {
			continue
		}
		out = append(out, &pb.OperationsRow{BucketStartUnixMs: k.bucket, Dimensions: k.d.proto(), Values: &pb.OperationsValues{
			Rounds: uint64(len(a.rounds)), DuplicateSettlements: proto.Uint64(a.dups),
			LedgerWagerTotal: proto.Int64(a.wager), LedgerPayoutTotal: proto.Int64(a.payout), LedgerRefundTotal: proto.Int64(a.refund),
		}})
	}
	return out
}

func sortedKeys[V any](m map[gkey]V) []gkey {
	keys := make([]gkey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b gkey) int { return cmp.Or(cmp.Compare(a.bucket, b.bucket), compareDims(a.d, b.d)) })
	return keys
}
