package opsmetrics

import (
	"errors"
	"fmt"
	"slices"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// ErrOutOfScope 是請求形狀不在監聽的資料範圍內（SPEC §2，對外回 403）。
var ErrOutOfScope = errors.New("查詢形狀不在監聽的資料範圍內")

// CheckScope 檢查 req 合不合 scope 允許的請求形狀（SPEC §2 backoffice 範圍的第 1 步）。
// internal 範圍不限；backoffice 要 player_kind 是 BOT，而且 drill_id 要嘛在 filter 裡有值且不為空、要嘛在 group_by 裡；
// 其他範圍（零值、控制）一律不合。營運後台的白名單測試直接呼叫它（SPEC §11）。
func CheckScope(scope svclink.Scope, req *pb.QueryStatsRequest) error {
	switch scope {
	case svclink.ScopeInternal():
		return nil
	case svclink.ScopeBackoffice():
	default:
		return fmt.Errorf("%w：%s 範圍沒有統計端點", ErrOutOfScope, scope)
	}
	f := req.GetFilter()
	if f.GetPlayerKind() != pb.PlayerKind_PLAYER_KIND_BOT {
		return fmt.Errorf("%w：filter.player_kind 要是 PLAYER_KIND_BOT", ErrOutOfScope)
	}
	if f.DrillId != nil {
		if f.GetDrillId() == "" {
			return fmt.Errorf("%w：filter.drill_id 不能是空字串", ErrOutOfScope)
		}
		return nil
	}
	if !slices.Contains(req.GetGroupBy(), pb.Dimension_DIMENSION_DRILL_ID) {
		return fmt.Errorf("%w：沒有指定 filter.drill_id 時，group_by 要含 DIMENSION_DRILL_ID", ErrOutOfScope)
	}
	return nil
}

// dropEmptyDrill 是回應的第二次核對：依 drill_id 分組時丟掉 drill_id 為空的列（兩組列都是），buckets 原樣。
// 沒分組時維度在回應裡一律是零值，分不出「真的空」與「沒分組」，所以不動。
func dropEmptyDrill(req *pb.QueryStatsRequest, res *pb.QueryStatsResponse) {
	if !slices.Contains(req.GetGroupBy(), pb.Dimension_DIMENSION_DRILL_ID) {
		return
	}
	res.EconomyRows = slices.DeleteFunc(res.EconomyRows, func(r *pb.EconomyRow) bool { return r.GetDimensions().GetDrillId() == "" })
	res.OperationsRows = slices.DeleteFunc(res.OperationsRows, func(r *pb.OperationsRow) bool { return r.GetDimensions().GetDrillId() == "" })
}
