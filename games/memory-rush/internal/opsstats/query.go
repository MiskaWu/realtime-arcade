// Package opsstats 是搶記憶體的營運統計端點（platform/opsmetrics/SPEC.md；裁決 docs/decisions/2026-12-10-M-01.md）：
// 統計監聽上 Describe 與 QueryStats 背後的 opsmetrics.Backend，數字一律從落庫的逐筆紀錄（opsrec）算；傳輸、金鑰、範圍檢查與同時查詢的名額在 platform/opsmetrics 的外殼。
// 查詢驗證、分桶、過濾與排序和 games/slots/internal/opsstats 同一份（遊戲之間不得互相 import），
// 待遷移：platform/opsmetrics 提供共用的查詢核心後兩款都改用它（SPEC §1 允許的過渡）。
package opsstats

import (
	"cmp"
	"fmt"
	"net/http"
	"regexp"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// GameID 是搶記憶體在營運統計裡的遊戲代號（等於 games/<id>）。
const GameID = "memory-rush"

// InterfaceVersion 是本遊戲實作的介面語意版本（SPEC §8）。
const InterfaceVersion = 1

// 查詢的限制（SPEC §4）。
const (
	minuteMS = int64(60_000)
	hourMS   = 60 * minuteMS
	dayMS    = 24 * hourMS
	// taipeiMS 是台北時間（UTC+8，無日光節約）相對 UTC 的位移：日桶的邊界是台北的午夜。
	taipeiMS = 8 * hourMS
	maxRows  = 10_000
)

// maxUnixMS 是範圍兩端的上限 2^53 毫秒（約西元 287396 年；前端的 number 也能精確表示）。
// 兩端先限在 [0, maxUnixMS]，之後的相減、加時區位移、分桶都不會溢位（game-rules §15）。
const maxUnixMS = int64(1) << 53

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
	// emptyDrill：backoffice 範圍，在累加與列數上限之前排除 drill_id 為空的紀錄（補位 bot 與真人；SPEC §2）。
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

// match 依 filter 判斷；ops 為真時不看 RTP 版本與下注種類（營運列沒有這兩個維度）。
func (p *plan) match(d dims, ops bool) bool {
	f := p.filter
	eq := func(want *string, got string) bool { return want == nil || *want == got }
	if k := f.GetPlayerKind(); k != pb.PlayerKind_PLAYER_KIND_UNSPECIFIED && k != d.kind {
		return false
	}
	if p.emptyDrill && d.drill == "" {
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
