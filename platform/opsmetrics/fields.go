package opsmetrics

import (
	"slices"

	"google.golang.org/protobuf/proto"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// defaults 是有預設值的欄位（SPEC §6）：沒帶時等於同一列另一個欄位的值。各款不用替它列來源（沒帶時來源就是預設的那一欄）；
// 帶的遊戲照常列。新增這類欄位只改這張表與 SPEC，各款的 Describe 測試讀 SourceFields，不用跟著改。
var defaults = map[string]string{
	"EconomyValues.return_total": "EconomyValues.payout_total",
}

// DefaultOf 回報欄位（「訊息名.欄位名」）沒帶時等於哪一個欄位；不是有預設值的欄位回 false。
func DefaultOf(field string) (string, bool) {
	to, ok := defaults[field]
	return to, ok
}

// SourceFields 是 Describe.metric_sources 一定要涵蓋的欄位（SPEC §9 第 2 項），寫成「訊息名.欄位名」並排序：
// 三個值訊息的每一個欄位，扣掉有預設值的欄位。
func SourceFields() []string {
	var out []string
	for _, m := range []proto.Message{&pb.EconomyValues{}, &pb.OperationsValues{}, &pb.ClientValues{}} {
		d := m.ProtoReflect().Descriptor()
		for i := range d.Fields().Len() {
			name := string(d.Name()) + "." + string(d.Fields().Get(i).Name())
			if _, ok := defaults[name]; !ok {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// ReturnOf 是一列的回報總額（SPEC §6.1）：帶了用帶的值，沒帶等於這一列的派彩。
func ReturnOf(v *pb.EconomyValues) int64 {
	if v != nil && v.ReturnTotal != nil {
		return v.GetReturnTotal()
	}
	return v.GetPayoutTotal()
}
