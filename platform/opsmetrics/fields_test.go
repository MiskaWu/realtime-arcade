package opsmetrics

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
)

// SPEC §9 第 2 項：metric_sources 要涵蓋三個值訊息的每一個欄位，有預設值的欄位除外（§6）。
// 新欄位用反射列，不手抄：協定加了欄位、沒決定它要不要列來源，這條就紅。
func TestSourceFields(t *testing.T) {
	all := map[string]protoreflect.FieldDescriptor{}
	for _, m := range []proto.Message{&pb.EconomyValues{}, &pb.OperationsValues{}, &pb.ClientValues{}} {
		d := m.ProtoReflect().Descriptor()
		for i := range d.Fields().Len() {
			f := d.Fields().Get(i)
			all[string(d.Name())+"."+string(f.Name())] = f
		}
	}
	need := SourceFields()
	if !slices.IsSorted(need) {
		t.Errorf("SourceFields 要排序，各款測試的錯誤訊息才穩定：%v", need)
	}
	for name := range all {
		_, defaulted := DefaultOf(name)
		if slices.Contains(need, name) == defaulted {
			t.Errorf("%s 要恰好是兩種之一：列來源（SourceFields）或有預設值（DefaultOf）", name)
		}
	}
	for _, name := range need {
		if all[name] == nil {
			t.Errorf("SourceFields 列了不存在的欄位 %s", name)
		}
	}
	// 有預設值的欄位：一定要是 optional（才分得出「沒帶」與 0），預設的來源欄位要存在、型別相同、而且自己要列來源。
	for _, name := range []string{"EconomyValues.return_total"} {
		to, ok := DefaultOf(name)
		if !ok {
			t.Fatalf("%s 沒帶時要等於 payout_total（SPEC §6.1），DefaultOf 卻沒有它", name)
		}
		if to != "EconomyValues.payout_total" {
			t.Errorf("%s 沒帶時要等於 EconomyValues.payout_total，得到 %s", name, to)
		}
	}
	for name, f := range all {
		to, ok := DefaultOf(name)
		if !ok {
			continue
		}
		if !f.HasPresence() {
			t.Errorf("%s 有預設值，要宣告成 optional 才分得出沒帶", name)
		}
		if all[to] == nil || all[to].Kind() != f.Kind() || !slices.Contains(need, to) {
			t.Errorf("%s 的預設來源 %s 要存在、型別相同、而且自己列來源", name, to)
		}
	}
}

// SPEC §6.1：回報沒帶等於這一列的派彩，帶了就用帶的值（含 0：全部押注都沒有回報）。
func TestReturnOf(t *testing.T) {
	tests := []struct {
		name string
		v    *pb.EconomyValues
		want int64
	}{
		{"沒帶：等於派彩", &pb.EconomyValues{PayoutTotal: 900}, 900},
		{"帶了：用帶的值", &pb.EconomyValues{PayoutTotal: 900, ReturnTotal: proto.Int64(960)}, 960},
		{"帶了 0：是 0，不退回派彩", &pb.EconomyValues{PayoutTotal: 900, ReturnTotal: proto.Int64(0)}, 0},
		{"空值", nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReturnOf(tt.v); got != tt.want {
				t.Errorf("ReturnOf = %d，要 %d", got, tt.want)
			}
		})
	}
}

// Key 給的名字和 SPEC §9 的寫法逐字相同，而且就是 SourceFields 或有預設值的那幾個；不是值訊息的欄位就 panic。
func TestKey(t *testing.T) {
	cases := map[string]string{
		Key(&pb.EconomyValues{}, "wager_total"):         "EconomyValues.wager_total",
		Key(&pb.EconomyValues{}, "return_total"):        "EconomyValues.return_total",
		Key(&pb.OperationsValues{}, "distinct_players"): "OperationsValues.distinct_players",
		Key(&pb.ClientValues{}, "freezes"):              "ClientValues.freezes",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("Key 得到 %q，應該是 %q", got, want)
		}
		if _, def := DefaultOf(got); !def && !slices.Contains(SourceFields(), got) {
			t.Errorf("%q 既不在 SourceFields、也不是有預設值的欄位", got)
		}
	}
	for name, call := range map[string]func(){
		"拼錯的欄位":   func() { Key(&pb.EconomyValues{}, "wager") },
		"別的訊息的欄位": func() { Key(&pb.EconomyValues{}, "rounds") },
		"不是值訊息":   func() { Key(&pb.Dimensions{}, "game_id") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s：應該 panic", name)
				}
			}()
			call()
		}()
	}
}
