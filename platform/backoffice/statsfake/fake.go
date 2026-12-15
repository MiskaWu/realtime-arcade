// Package statsfake 是 GameStatsService 的契約替身：各遊戲的統計端點實作之前，營運後台用它做頁面、測試與展示。
//
// 它照統計介面規格（platform/opsmetrics/SPEC.md）回答，但只支援後台會送的形狀：
// `BUCKET_ALL`、任意 group_by、任意 filter。資料是逐筆的「已歸屬」紀錄（時刻、維度、數值），
// 回答時依範圍、過濾與分組加總。它不模擬完整界線的產生機制：CompleteUntil 由測試直接設定。
//
// 不是真的遊戲：distinct_players 直接相加（真的遊戲要重查），只供畫面與測試用。
package statsfake

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

const (
	minuteMs = int64(60_000)
	dayMs    = 24 * 60 * minuteMs
	// AllRangeLimitMs 是 BUCKET_ALL 一次查詢的範圍上限（SPEC §4）。
	AllRangeLimitMs = 366 * dayMs
)

// Record 是一筆已歸屬時刻的資料。Econ 與 Ops 可以只有一個。
type Record struct {
	AtUnixMs int64
	Dims     *opsv1.Dimensions
	Econ     *opsv1.EconomyValues
	Ops      *opsv1.OperationsValues
}

// Fake 是一款遊戲的統計端點替身。零值不可用，用 New 建立。
type Fake struct {
	mu            sync.Mutex
	describe      *opsv1.DescribeResponse
	records       []Record
	completeUntil int64
	samplesPerMin uint64
	fail          func(n int, req *opsv1.QueryStatsRequest) error
	before        func(n int, req *opsv1.QueryStatsRequest)
	requests      []*opsv1.QueryStatsRequest
	describes     int
}

// Synthetic 回 true：替身的數字是寫進去的，不是實際營運數字（statsapi.Synthetic）。
func (*Fake) Synthetic() bool { return true }

var _ statsapi.Synthetic = (*Fake)(nil)

// New 建立一款遊戲的替身。
func New(describe *opsv1.DescribeResponse) *Fake {
	return &Fake{describe: describe, samplesPerMin: 6}
}

// Add 加入資料。
func (f *Fake) Add(rs ...Record) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, rs...)
}

// SetCompleteUntil 設定之後回應的完整界線（0 表示不提供界線）。
func (f *Fake) SetCompleteUntil(ms int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completeUntil = ms
}

// SetDescribe 換掉 Describe 的回應。
func (f *Fake) SetDescribe(d *opsv1.DescribeResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.describe = d
}

// FailWhen 讓第 n 個（從 0 起算）QueryStats 依回傳值失敗；回 nil 表示照常回答。
func (f *Fake) FailWhen(fn func(n int, req *opsv1.QueryStatsRequest) error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = fn
}

// BeforeQuery 在第 n 個 QueryStats 回答之前呼叫，用來模擬兩個查詢之間的補寫。
func (f *Fake) BeforeQuery(fn func(n int, req *opsv1.QueryStatsRequest)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = fn
}

// Requests 回傳收到過的 QueryStats 請求（複本）。
func (f *Fake) Requests() []*opsv1.QueryStatsRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*opsv1.QueryStatsRequest, len(f.requests))
	for i, r := range f.requests {
		out[i] = proto.Clone(r).(*opsv1.QueryStatsRequest)
	}
	return out
}

// Calls 回傳 Describe 與 QueryStats 各被呼叫幾次。
func (f *Fake) Calls() (describes, queries int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.describes, len(f.requests)
}

// Describe 實作 statsapi.Client。
func (f *Fake) Describe(_ context.Context, _ *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.describes++
	return proto.Clone(f.describe).(*opsv1.DescribeResponse), nil
}

// QueryStats 實作 statsapi.Client，照營運後台的身分會碰到的樣子回答：遊戲的統計監聽掛在 backoffice 範圍
// （SPEC §2；ADR-0006 決策 3），範圍外的請求形狀回 403 FORBIDDEN，合的請求在累加之前排除 drill_id 為空的紀錄
// （補位 bot 與真人）。後台送出不合範圍的查詢，在替身上就會失敗，不會等接上真的遊戲才發現。
func (f *Fake) QueryStats(_ context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	f.mu.Lock()
	n := len(f.requests)
	f.requests = append(f.requests, proto.Clone(req).(*opsv1.QueryStatsRequest))
	before, fail := f.before, f.fail
	f.mu.Unlock()
	if before != nil {
		before(n, req)
	}
	if fail != nil {
		if err := fail(n, req); err != nil {
			return nil, err
		}
	}
	if err := opsmetrics.CheckScope(svclink.ScopeBackoffice(), req); err != nil {
		return nil, &statsapi.Error{HTTPStatus: http.StatusForbidden, Code: opsv1.ErrorCode_ERROR_CODE_FORBIDDEN, Message: err.Error()}
	}
	return f.query(req, true)
}

// query 驗請求並回答；excludeEmptyDrill 是外殼交來的排除條件（opsmetrics.Exclusion.EmptyDrill）。
func (f *Fake) query(req *opsv1.QueryStatsRequest, excludeEmptyDrill bool) (*opsv1.QueryStatsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := validate(req); err != nil {
		return nil, err
	}
	return f.answer(req, excludeEmptyDrill), nil
}

func badRequest(code opsv1.ErrorCode, msg string) error {
	return &statsapi.Error{HTTPStatus: http.StatusBadRequest, Code: code, Message: msg}
}

func validate(req *opsv1.QueryStatsRequest) error {
	if req.GetInterfaceVersion() != statsapi.InterfaceVersion {
		return badRequest(opsv1.ErrorCode_ERROR_CODE_UNSUPPORTED_VERSION, "interface_version")
	}
	if req.GetBucket() != opsv1.Bucket_BUCKET_ALL {
		return badRequest(opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "bucket：替身只支援 BUCKET_ALL")
	}
	from, to := req.GetFromUnixMs(), req.GetToUnixMs()
	if from%minuteMs != 0 || to%minuteMs != 0 || from >= to {
		return badRequest(opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "from_unix_ms、to_unix_ms：要對齊分鐘且 from < to")
	}
	if to-from > AllRangeLimitMs {
		return badRequest(opsv1.ErrorCode_ERROR_CODE_RANGE_TOO_LARGE, "範圍超過 366 天")
	}
	seen := map[opsv1.Dimension]bool{}
	for _, d := range req.GetGroupBy() {
		if d == opsv1.Dimension_DIMENSION_UNSPECIFIED || seen[d] || opsv1.Dimension_name[int32(d)] == "" {
			return badRequest(opsv1.ErrorCode_ERROR_CODE_INVALID_ARGUMENT, "group_by")
		}
		seen[d] = true
	}
	return nil
}

func matches(f *opsv1.DimensionFilter, d *opsv1.Dimensions) bool {
	if f == nil {
		return true
	}
	if f.PlayerKind != opsv1.PlayerKind_PLAYER_KIND_UNSPECIFIED && f.PlayerKind != d.GetPlayerKind() {
		return false
	}
	eq := func(want *string, got string) bool { return want == nil || *want == got }
	return eq(f.GameId, d.GetGameId()) && eq(f.DrillId, d.GetDrillId()) && eq(f.BotCohort, d.GetBotCohort()) &&
		eq(f.RtpVersion, d.GetRtpVersion()) && eq(f.BuildVersion, d.GetBuildVersion()) && eq(f.BetType, d.GetBetType())
}

// project 只留 group_by 裡的維度，其他是零值（SPEC §3）。
func project(d *opsv1.Dimensions, groupBy []opsv1.Dimension, econ bool) *opsv1.Dimensions {
	out := &opsv1.Dimensions{}
	for _, g := range groupBy {
		switch g {
		case opsv1.Dimension_DIMENSION_UNSPECIFIED:
		case opsv1.Dimension_DIMENSION_GAME_ID:
			out.GameId = d.GetGameId()
		case opsv1.Dimension_DIMENSION_PLAYER_KIND:
			out.PlayerKind = d.GetPlayerKind()
		case opsv1.Dimension_DIMENSION_DRILL_ID:
			out.DrillId = d.GetDrillId()
		case opsv1.Dimension_DIMENSION_BOT_COHORT:
			out.BotCohort = d.GetBotCohort()
		case opsv1.Dimension_DIMENSION_BUILD_VERSION:
			out.BuildVersion = d.GetBuildVersion()
		case opsv1.Dimension_DIMENSION_RTP_VERSION:
			if econ {
				out.RtpVersion = d.GetRtpVersion()
			}
		case opsv1.Dimension_DIMENSION_BET_TYPE:
			if econ {
				out.BetType = d.GetBetType()
			}
		}
	}
	return out
}

func dimKey(d *opsv1.Dimensions) string {
	return fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s", d.GetGameId(), d.GetPlayerKind(), d.GetDrillId(),
		d.GetBotCohort(), d.GetRtpVersion(), d.GetBuildVersion(), d.GetBetType())
}

func compareDims(a, b *opsv1.Dimensions) int {
	return cmp.Or(
		cmp.Compare(a.GetGameId(), b.GetGameId()),
		cmp.Compare(a.GetPlayerKind(), b.GetPlayerKind()),
		cmp.Compare(a.GetDrillId(), b.GetDrillId()),
		cmp.Compare(a.GetBotCohort(), b.GetBotCohort()),
		cmp.Compare(a.GetRtpVersion(), b.GetRtpVersion()),
		cmp.Compare(a.GetBuildVersion(), b.GetBuildVersion()),
		cmp.Compare(a.GetBetType(), b.GetBetType()),
	)
}

func (f *Fake) answer(req *opsv1.QueryStatsRequest, excludeEmptyDrill bool) *opsv1.QueryStatsResponse {
	from, to := req.GetFromUnixMs(), req.GetToUnixMs()
	flt := req.GetFilter()
	single := f.singleCombo(req)
	opsAllowed := flt == nil || (flt.RtpVersion == nil && flt.BetType == nil) // SPEC §4「過濾」

	econ := map[string]*opsv1.EconomyRow{}
	ops := map[string]*opsv1.OperationsRow{}
	for _, r := range f.records {
		if r.AtUnixMs < from || r.AtUnixMs >= to || !matches(flt, r.Dims) {
			continue
		}
		if excludeEmptyDrill && r.Dims.GetDrillId() == "" {
			continue
		}
		if r.Econ != nil {
			d := project(r.Dims, req.GetGroupBy(), true)
			k := dimKey(d)
			row := econ[k]
			if row == nil {
				row = &opsv1.EconomyRow{BucketStartUnixMs: from, Dimensions: d, Values: &opsv1.EconomyValues{}}
				econ[k] = row
			}
			v := row.Values
			if v.ReturnTotal != nil || r.Econ.ReturnTotal != nil { // 合併規則（SPEC §6）：沒帶的一方當成它的派彩再加；都沒帶就不帶
				v.ReturnTotal = proto.Int64(opsmetrics.ReturnOf(v) + opsmetrics.ReturnOf(r.Econ))
			}
			v.WagerTotal += r.Econ.GetWagerTotal()
			v.PayoutTotal += r.Econ.GetPayoutTotal()
			v.RefundTotal += r.Econ.GetRefundTotal()
			v.Settlements += r.Econ.GetSettlements()
			v.DistinctPlayers += r.Econ.GetDistinctPlayers()
			if single && r.Econ.EventWagerSqSum != nil {
				v.EventWagerSqSum = proto.Float64(v.GetEventWagerSqSum() + r.Econ.GetEventWagerSqSum())
			}
		}
		if r.Ops != nil && opsAllowed {
			d := project(r.Dims, req.GetGroupBy(), false)
			k := dimKey(d)
			row := ops[k]
			if row == nil {
				row = &opsv1.OperationsRow{BucketStartUnixMs: from, Dimensions: d, Values: &opsv1.OperationsValues{}}
				ops[k] = row
			}
			v := row.Values
			v.Rounds += r.Ops.GetRounds()
			v.DistinctPlayers += r.Ops.GetDistinctPlayers()
			v.OnlineSampleSum += r.Ops.GetOnlineSampleSum()
			v.OnlinePeak = max(v.OnlinePeak, r.Ops.GetOnlinePeak())
		}
	}
	resp := &opsv1.QueryStatsResponse{
		CompleteUntilUnixMs: f.completeUntil,
		Buckets: []*opsv1.BucketInfo{{
			BucketStartUnixMs: from,
			OnlineSampleCount: uint64((to-from)/minuteMs) * f.samplesPerMin,
		}},
	}
	for _, row := range econ {
		resp.EconomyRows = append(resp.EconomyRows, row)
	}
	for _, row := range ops {
		resp.OperationsRows = append(resp.OperationsRows, row)
	}
	slices.SortFunc(resp.EconomyRows, func(a, b *opsv1.EconomyRow) int { return compareDims(a.Dimensions, b.Dimensions) })
	slices.SortFunc(resp.OperationsRows, func(a, b *opsv1.OperationsRow) int { return compareDims(a.Dimensions, b.Dimensions) })
	return resp
}

// singleCombo：這個請求的每一列是不是單一（RTP 版本, 下注種類）（SPEC §6.1.1「何時有值」）。
func (f *Fake) singleCombo(req *opsv1.QueryStatsRequest) bool {
	has := func(d opsv1.Dimension) bool { return slices.Contains(req.GetGroupBy(), d) }
	flt := req.GetFilter()
	rtp := has(opsv1.Dimension_DIMENSION_RTP_VERSION) || (flt != nil && flt.RtpVersion != nil)
	bet := has(opsv1.Dimension_DIMENSION_BET_TYPE) || (flt != nil && flt.BetType != nil)
	return rtp && bet
}
