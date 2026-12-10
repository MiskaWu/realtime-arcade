package gm_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

func chain(n int) []gm.Record {
	out := make([]gm.Record, 0, n)
	prev := ""
	for i := range n {
		r := gm.Chain(prev, gm.Record{
			Seq: uint64(i) + 1, At: time.Unix(1_700_000_000+int64(i), 0).UTC(), Actor: "op", Roles: []gm.Role{gm.RoleOperator},
			Command: gm.CommandID(string(rune('a' + i))), Action: gm.ActionAdjust,
			Input: gm.Input{Game: game, Player: "p1", Amount: int64(i + 1), Reason: "r"}, Outcome: gm.OutcomeDone,
		})
		out = append(out, r)
		prev = r.Hash
	}
	return out
}

// 驗收 G3（只增不改）：改、刪、插、換順序，VerifyChain 都抓得到。
func TestVerifyChainDetectsTampering(t *testing.T) {
	t.Parallel()
	if err := gm.VerifyChain(chain(4)); err != nil {
		t.Fatalf("沒動過的紀錄：%v", err)
	}
	tamper := map[string]func([]gm.Record) []gm.Record{
		"改金額": func(rs []gm.Record) []gm.Record { rs[1].Input.Amount = 999; return rs },
		"改原因": func(rs []gm.Record) []gm.Record { rs[2].Input.Reason = "x"; return rs },
		"改結果": func(rs []gm.Record) []gm.Record { rs[0].Outcome = gm.OutcomeRefused; return rs },
		"改角色": func(rs []gm.Record) []gm.Record { rs[3].Roles[0] = gm.RoleApprover; return rs },
		"改了又重算": func(rs []gm.Record) []gm.Record {
			rs[1].Input.Amount = 999
			rs[1] = gm.Chain(rs[1].Prev, rs[1])
			return rs
		},
		"刪一筆":  func(rs []gm.Record) []gm.Record { return slices.Delete(rs, 1, 2) },
		"刪最前面": func(rs []gm.Record) []gm.Record { return rs[1:] },
		"換順序":  func(rs []gm.Record) []gm.Record { rs[1], rs[2] = rs[2], rs[1]; return rs },
	}
	for name, f := range tamper {
		if err := gm.VerifyChain(f(chain(4))); !errors.Is(err, gm.ErrCorrupt) {
			t.Errorf("%s：VerifyChain = %v，要 ErrCorrupt", name, err)
		}
	}
}

// 雜湊涵蓋紀錄的每一個欄位：新增欄位卻忘了算進雜湊，這裡會失敗。
func TestDigestCoversEveryField(t *testing.T) {
	t.Parallel()
	base := chain(1)[0]
	var walk func(v reflect.Value, path string)
	walk = func(v reflect.Value, path string) {
		for i := range v.NumField() {
			f, name := v.Field(i), path+v.Type().Field(i).Name
			if name == "Hash" {
				continue
			}
			if f.Kind() == reflect.Struct && f.Type() != reflect.TypeFor[time.Time]() {
				walk(f, name+".")
				continue
			}
			saved := reflect.New(f.Type()).Elem()
			saved.Set(f)
			setOther(t, f, name)
			if gm.Chain(base.Prev, base).Hash == chain(1)[0].Hash {
				t.Errorf("改了 %s，雜湊沒變", name)
			}
			f.Set(saved)
		}
	}
	walk(reflect.ValueOf(&base).Elem(), "")
}

func setOther(t *testing.T, f reflect.Value, name string) {
	t.Helper()
	change, ok := changers[f.Kind()]
	if !ok {
		t.Fatalf("%s 的型別 %s 還沒有處理；雜湊有涵蓋它嗎？", name, f.Kind())
	}
	change(f)
}

// changers 把一個欄位改成另一個值，依型別。
var changers = map[reflect.Kind]func(reflect.Value){
	reflect.String: func(f reflect.Value) { f.SetString(f.String() + "x") },
	reflect.Int64:  func(f reflect.Value) { f.SetInt(f.Int() + 1) },
	reflect.Uint64: func(f reflect.Value) { f.SetUint(f.Uint() + 1) },
	reflect.Bool:   func(f reflect.Value) { f.SetBool(!f.Bool()) },
	reflect.Slice: func(f reflect.Value) {
		f.Set(reflect.Append(reflect.MakeSlice(f.Type(), 0, f.Len()+1), reflect.Zero(f.Type().Elem())))
	},
	reflect.Struct: func(f reflect.Value) { // time.Time
		f.Set(reflect.ValueOf(f.Interface().(time.Time).Add(time.Microsecond)))
	},
}

// 稽核紀錄的連接埠只有附加與讀取：有人加上修改或刪除的方法，這裡會失敗。
func TestAuditPortOnlyAppendsAndReads(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[gm.Audit]()
	names := make([]string, 0, typ.NumMethod())
	for i := range typ.NumMethod() {
		names = append(names, typ.Method(i).Name)
	}
	if !slices.Equal(names, []string{"Append", "List"}) {
		t.Fatalf("gm.Audit 的方法是 %v，只能有 Append 與 List", names)
	}
}

// 稽核紀錄裡出現狀態機不允許的事件（例如核准一筆從沒提出的申請）：列申請時報紀錄壞了，不猜。
func TestCorruptRequestEventsAreReported(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bogus := gm.Record{Command: "x", Action: gm.ActionApprove, Actor: "approver-1", Outcome: gm.OutcomeDone, Request: "never", Event: gm.EventApproved}
	if _, err := e.audit.Append(t.Context(), bogus); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Requests(t.Context(), approver); !errors.Is(err, gm.ErrCorrupt) {
		t.Fatalf("Requests = %v，要 ErrCorrupt", err)
	}
	e.wantErr(t, approver, gm.Approve{ID: "y", Request: "never"}, gm.ErrCorrupt)
}

// 列申請也要經過權限表。
func TestRequestsNeedPermission(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, a := range actors {
		if gm.CheckRoles(a.Roles) != nil {
			continue // 角色組合不合規定的另有測試
		}
		_, err := e.svc.Requests(t.Context(), a)
		if allowed := gm.Allowed(a.Roles, gm.ActionViewRequests); allowed != (err == nil) {
			t.Errorf("%s 列申請：%v（權限表說 %v）", a.ID, err, allowed)
		}
		if err != nil && !errors.Is(err, gm.ErrForbidden) {
			t.Errorf("%s 列申請：%v，要 ErrForbidden", a.ID, err)
		}
	}
}

var _ gm.Audit = (*memstore.Audit)(nil)
