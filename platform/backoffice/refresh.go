package backoffice

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// 公開頁顯示的欄位；只把這些欄位的來源放進頁面（F1）。
var shownFields = []string{"wager_total", "payout_total", "return_total", "refund_total", "settlements", "event_wager_sq_sum", "rounds", "online_peak", "online_sample_sum"}

// rangeSpan 是每個時間範圍往回看多久；全部是 BUCKET_ALL 一次的上限 366 天。
var rangeSpan = map[RangeKey]int64{Range24h: dayMs, Range7d: 7 * dayMs, RangeAll: allRangeLimitMs}

// Refresher 每次刷新向各遊戲查詢、照 SPEC §11 判斷，產生 View。
type Refresher struct {
	games   []GameConfig
	clients map[string]statsapi.Client
	tracker *Tracker
	// Logger 預設丟掉所有紀錄；進入點換成真正的 logger。
	Logger *slog.Logger
}

// NewRefresher 建立刷新者。clients 以遊戲代號為鍵；tracker 包住每個 client 做倒退判斷。
func NewRefresher(games []GameConfig, clients map[string]statsapi.Client, tracker *Tracker) *Refresher {
	return &Refresher{games: games, clients: clients, tracker: tracker, Logger: slog.New(slog.DiscardHandler)}
}

// Build 做一次刷新。每款遊戲各自判斷，一款出錯不影響別款。
func (r *Refresher) Build(ctx context.Context, now time.Time) *View {
	v := &View{GeneratedAt: now}
	for _, g := range r.games {
		if s, ok := r.clients[g.ID].(statsapi.Synthetic); ok && s.Synthetic() {
			v.Demo = true
		}
		if g.Public.AllowDeployedBuild && len(g.Public.AllowedBuilds) == 1 {
			v.DeployedBuild = g.Public.AllowedBuilds[0]
		}
		gv := r.buildGame(ctx, g)
		if gv.Status != StatusOK {
			gv.Ranges, gv.CompleteUntil = nil, 0 // 不是 OK 的遊戲沒有任何數字
		}
		v.Games = append(v.Games, gv)
	}
	return v
}

func (r *Refresher) buildGame(ctx context.Context, g GameConfig) GameView {
	gv := GameView{ID: g.ID, Name: cmp.Or(g.Name, g.ID)}
	if !g.Public.Enabled {
		gv.Status = StatusClosed
		return gv
	}
	raw := r.clients[g.ID]
	if raw == nil {
		gv.Status = StatusUnavailable
		return gv
	}
	cl := r.tracker.Track(g.ID, g.MemoryStore, raw)
	fail := func(err error) GameView {
		gv.Status = r.classify(g.ID, err)
		if gv.Status == StatusUnavailable {
			r.Logger.WarnContext(ctx, "公開判斷失敗，這次不顯示", "game", g.ID, "err", err)
		}
		return gv
	}
	if r.tracker.Regressed(g.ID) {
		gv.Status = StatusRegressed
		return gv
	}

	desc, err := cl.Describe(ctx, &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion})
	if err != nil {
		return fail(err)
	}
	if desc == nil {
		return fail(errEmptyDescribe)
	}
	// 記憶體儲存的遊戲：Describe 之後、最後一個查詢之前開機編號換了，這次的回應來自不同的啟動（SPEC §4）。
	epoch := r.tracker.Epoch(g.ID)
	desc = clipDescribe(desc)
	if desc.GetDisplayName() != "" {
		gv.Name = desc.GetDisplayName()
	}
	if desc.GetInterfaceVersion() != statsapi.InterfaceVersion {
		gv.Status = StatusVersionMismatch
		return gv
	}

	j, err := judge(ctx, cl, g, 0)
	if err != nil {
		return fail(err)
	}

	gv.Ranges = map[RangeKey]*RangeView{}
	for _, rk := range Ranges {
		rv, rerr := r.buildRange(ctx, cl, j, rk, desc)
		if rerr != nil {
			return fail(rerr)
		}
		gv.Ranges[rk] = rv
	}

	// 顯示查詢跑完之後，用同一個 C 再判斷一次；兩次都通過的演練才公開（SPEC §11）。
	j2, err := judge(ctx, cl, g, j.c)
	if err != nil {
		return fail(err)
	}
	for _, rv := range gv.Ranges {
		rv.Drills = slices.DeleteFunc(rv.Drills, func(d DrillView) bool { return !j.public[d.DrillID] || !j2.public[d.DrillID] })
	}
	if r.tracker.Regressed(g.ID) {
		gv.Status = StatusRegressed
		return gv
	}
	if r.tracker.Epoch(g.ID) != epoch {
		r.Logger.WarnContext(ctx, "這次刷新的回應來自不同的啟動，這次不顯示", "game", g.ID)
		gv.Status = StatusUnavailable
		return gv
	}
	gv.Status = StatusOK
	gv.MemoryStore = g.MemoryStore
	gv.CompleteUntil = j.c
	gv.Sources = map[string]*opsv1.MetricSource{}
	for _, s := range desc.GetMetricSources() {
		if slices.Contains(shownFields, s.GetField()) {
			gv.Sources[s.GetField()] = s
		}
	}
	return gv
}

// classify 把錯誤對到顯示狀態，照 SPEC §4 顯示狀態表的順序。
func (r *Refresher) classify(game string, err error) GameStatus {
	switch {
	case statsapi.IsVersionMismatch(err):
		return StatusVersionMismatch
	case r.tracker.Regressed(game):
		return StatusRegressed
	case errors.Is(err, errConfigState):
		return StatusConfigError
	case errors.Is(err, errNotYet):
		return StatusNotYet
	default:
		return StatusUnavailable
	}
}

var queryJSON = protojson.MarshalOptions{Multiline: true, Indent: "  ", UseProtoNames: true}

func (r *Refresher) buildRange(ctx context.Context, cl statsapi.Client, j judgment, rk RangeKey, desc *opsv1.DescribeResponse) (*RangeView, error) {
	to := floorMinute(j.c)
	from := max(j.openAlign, to-rangeSpan[rk])
	rv := &RangeView{FromUnixMs: from, ToUnixMs: to}
	if from >= to {
		return rv, nil
	}
	econReq := allQuery(from, to, groupByEconomy)
	opsReq := allQuery(from, to, groupByDrill)
	rv.EconQuery, rv.OpsQuery = queryJSON.Format(econReq), queryJSON.Format(opsReq)
	econ, err := cl.QueryStats(ctx, econReq)
	if err != nil {
		return nil, fmt.Errorf("經濟查詢 %s: %w", rk, err)
	}
	ops, err := cl.QueryStats(ctx, opsReq)
	if err != nil {
		return nil, fmt.Errorf("營運查詢 %s: %w", rk, err)
	}

	theo := map[[2]string]*opsv1.TheoreticalRtp{}
	for _, t := range desc.GetTheoreticalRtps() {
		theo[[2]string{t.GetRtpVersion(), t.GetBetType()}] = t
	}
	drills := map[string]*DrillView{}
	get := func(id string) *DrillView {
		d := drills[id]
		if d == nil {
			d = &DrillView{DrillID: id}
			drills[id] = d
		}
		return d
	}
	for _, row := range econ.GetEconomyRows() {
		dim, val := row.GetDimensions(), row.GetValues()
		if !j.public[dim.GetDrillId()] {
			continue
		}
		d := get(dim.GetDrillId())
		d.WagerTotal += val.GetWagerTotal()
		d.PayoutTotal += val.GetPayoutTotal()
		d.RefundTotal += val.GetRefundTotal()
		if val.GetSettlements() == 0 && val.GetWagerTotal() == 0 {
			continue // 只有純退款的列（bet_type 空字串）不進 RTP 表
		}
		row := RTPRow{
			RTPVersion: clip(dim.GetRtpVersion(), maxCodeRunes), BetType: clip(dim.GetBetType(), maxCodeRunes),
			WagerTotal: val.GetWagerTotal(), PayoutTotal: val.GetPayoutTotal(), Settlements: val.GetSettlements(),
			ReturnTotal: opsmetrics.ReturnOf(val), ByReturn: val.ReturnTotal != nil,
		}
		if t := theo[[2]string{row.RTPVersion, row.BetType}]; t != nil {
			row.Theoretical = proto.Clone(t).(*opsv1.TheoreticalRtp)
		}
		row.Actual, row.Band, row.Verdict = RTPBand(row.WagerTotal, row.ReturnTotal, val.EventWagerSqSum, row.Theoretical)
		d.RTP = append(d.RTP, row)
	}
	var samples uint64
	for _, b := range ops.GetBuckets() {
		samples += b.GetOnlineSampleCount()
	}
	for _, row := range ops.GetOperationsRows() {
		dim, val := row.GetDimensions(), row.GetValues()
		if !j.public[dim.GetDrillId()] {
			continue
		}
		d := get(dim.GetDrillId())
		d.HasOps = true
		d.Rounds += val.GetRounds()
		d.OnlinePeak = max(d.OnlinePeak, val.GetOnlinePeak())
		d.SampleCount = samples
		if samples > 0 {
			d.OnlineAvg += float64(val.GetOnlineSampleSum()) / float64(samples)
		}
	}
	for _, d := range drills {
		slices.SortFunc(d.RTP, func(a, b RTPRow) int {
			return cmp.Or(cmp.Compare(a.RTPVersion, b.RTPVersion), cmp.Compare(a.BetType, b.BetType))
		})
		rv.Drills = append(rv.Drills, *d)
	}
	slices.SortFunc(rv.Drills, func(a, b DrillView) int { return cmp.Compare(a.DrillID, b.DrillID) })
	return rv, nil
}
