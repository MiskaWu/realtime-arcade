package backoffice

import (
	"context"
	"errors"
	"fmt"
	"slices"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

// 公開判斷（SPEC §11「判斷怎麼查」）。判斷只用 C 之前的資料，每次刷新都重算，不留存「可以公開」的結果。

var (
	errConfigState = errors.New("設定錯誤")
	errNotYet      = errors.New("完整界線不晚於開放時刻")
	errRecheck     = errors.New("第二次判斷的界線早於這次刷新的 C")
)

// judgment 是一次開放判斷的結果。
type judgment struct {
	openAlign int64           // 開放時刻往後對齊到分鐘
	c         int64           // 完整界線 C
	public    map[string]bool // 可以公開的演練編號
}

func botFilter() *opsv1.DimensionFilter {
	return &opsv1.DimensionFilter{PlayerKind: opsv1.PlayerKind_PLAYER_KIND_BOT}
}

func allQuery(from, to int64, groupBy ...opsv1.Dimension) *opsv1.QueryStatsRequest {
	return &opsv1.QueryStatsRequest{
		InterfaceVersion: statsapi.InterfaceVersion,
		FromUnixMs:       from,
		ToUnixMs:         to,
		Bucket:           opsv1.Bucket_BUCKET_ALL,
		GroupBy:          groupBy,
		Filter:           botFilter(),
	}
}

// rowDims 回傳兩組列（經濟與營運）的維度：兩組裡出現的列都算有資料。
func rowDims(resp *opsv1.QueryStatsResponse) []*opsv1.Dimensions {
	out := make([]*opsv1.Dimensions, 0, len(resp.GetEconomyRows())+len(resp.GetOperationsRows()))
	for _, r := range resp.GetEconomyRows() {
		out = append(out, r.GetDimensions())
	}
	for _, r := range resp.GetOperationsRows() {
		out = append(out, r.GetDimensions())
	}
	return out
}

// queryChunks 把 [from, to) 切成不超過 366 天的段查詢，回傳各段的回應與最小的界線。
func queryChunks(ctx context.Context, cl statsapi.Client, from, to int64, groupBy ...opsv1.Dimension) ([]*opsv1.QueryStatsResponse, int64, error) {
	var out []*opsv1.QueryStatsResponse
	minCU := int64(-1)
	for _, ch := range chunks(from, to, allRangeLimitMs) {
		resp, err := cl.QueryStats(ctx, allQuery(ch[0], ch[1], groupBy...))
		if err != nil {
			return nil, 0, fmt.Errorf("判斷查詢 %d～%d: %w", ch[0], ch[1], err)
		}
		out = append(out, resp)
		cu := resp.GetCompleteUntilUnixMs()
		if minCU < 0 || cu < minCU {
			minCU = cu
		}
	}
	return out, minCU, nil
}

// judge 做一次開放判斷。fixedC 不為 0 時是同一次刷新的第二次判斷：版本查詢跑到同一個 C，
// 而且這次各查詢的界線都不能早於它（否則就是倒退，不公開）。
func judge(ctx context.Context, cl statsapi.Client, g GameConfig, fixedC int64) (judgment, error) {
	open := g.Public.OpenedAt.UnixMilli()
	j := judgment{openAlign: ceilMinute(open), public: map[string]bool{}}
	launch, err := dayStart(g.LaunchDay)
	if err != nil {
		return j, fmt.Errorf("%w: %w", errConfigState, err)
	}
	if launch > open {
		return j, fmt.Errorf("%w: 上線日 %s 晚於開放時刻", errConfigState, g.LaunchDay)
	}

	// 上線日自檢：上線日之前 366 天有任何列，表示上線日設得太晚。
	self, selfCU, err := queryChunks(ctx, cl, launch-allRangeLimitMs, launch)
	if err != nil {
		return j, err
	}
	for _, resp := range self {
		if len(rowDims(resp)) > 0 {
			return j, fmt.Errorf("%w: 上線日 %s 之前有資料", errConfigState, g.LaunchDay)
		}
	}

	// 開放前有沒有資料：出現的每個演練編號都不公開。
	excluded := map[string]bool{}
	c0 := selfCU
	if launch < j.openAlign {
		pre, preCU, perr := queryChunks(ctx, cl, launch, j.openAlign, opsv1.Dimension_DIMENSION_DRILL_ID)
		if perr != nil {
			return j, perr
		}
		for _, resp := range pre {
			for _, d := range rowDims(resp) {
				excluded[d.GetDrillId()] = true
			}
		}
		c0 = min(c0, preCU)
	}
	if fixedC != 0 {
		if c0 < fixedC {
			return j, fmt.Errorf("%w: 開放前查詢 %d < %d", errRecheck, c0, fixedC)
		}
		c0 = fixedC
	}

	// 用過哪些版本：一次演練只要有任何資料來自清單以外的版本，整次不公開。
	end := floorMinute(c0)
	if end <= j.openAlign {
		return j, errNotYet
	}
	ver, verCU, err := queryChunks(ctx, cl, j.openAlign, end, opsv1.Dimension_DIMENSION_DRILL_ID, opsv1.Dimension_DIMENSION_BUILD_VERSION)
	if err != nil {
		return j, err
	}
	j.c = min(c0, verCU)
	if fixedC != 0 {
		if verCU < fixedC {
			return j, fmt.Errorf("%w: 版本查詢 %d < %d", errRecheck, verCU, fixedC)
		}
		j.c = fixedC
	}
	if floorMinute(j.c) <= j.openAlign {
		return j, errNotYet
	}
	seen := map[string]bool{}
	for _, resp := range ver {
		for _, d := range rowDims(resp) {
			id := d.GetDrillId()
			if id == "" { // 補位 bot 等沒有演練編號的列一律不放
				continue
			}
			seen[id] = true
			if !slices.Contains(g.Public.AllowedBuilds, d.GetBuildVersion()) {
				excluded[id] = true
			}
		}
	}
	for id := range seen {
		if !excluded[id] {
			j.public[id] = true
		}
	}
	return j, nil
}
