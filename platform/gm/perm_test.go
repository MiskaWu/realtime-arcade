package gm_test

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// specRow 是 README.md 權限表的一列。
type specRow struct {
	action   gm.Action
	write    bool
	proposes bool   // 「申請」欄是「提出」
	decides  bool   // 「申請」欄是「決定」
	allow    []bool // 和 spec.roles 同順序
}

type spec struct {
	roles []gm.Role
	rows  []specRow
}

var backticked = regexp.MustCompile("`([^`]+)`")

// readSpec 讀 README.md 兩個記號之間的權限表。期望值只從這裡來，不從 perm.go 抄。
func readSpec(t *testing.T) spec {
	t.Helper()
	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("讀規格：%v", err)
	}
	text := string(raw)
	begin, end := strings.Index(text, "<!-- gm-permissions:begin -->"), strings.Index(text, "<!-- gm-permissions:end -->")
	if begin < 0 || end < begin {
		t.Fatal("README.md 找不到權限表的起訖記號")
	}
	var s spec
	for i, line := range strings.Split(strings.TrimSpace(text[begin:end]), "\n")[1:] {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for j := range cells {
			cells[j] = strings.TrimSpace(cells[j])
		}
		if len(cells) != 8 {
			t.Fatalf("權限表第 %d 行要有 8 欄：%q", i+1, line)
		}
		switch i {
		case 0: // 表頭：第 5 欄起是角色，代號寫在反引號裡
			for _, c := range cells[4:] {
				m := backticked.FindStringSubmatch(c)
				if m == nil {
					t.Fatalf("表頭 %q 沒有角色代號", c)
				}
				s.roles = append(s.roles, gm.Role(m[1]))
			}
		case 1: // 分隔線
		default:
			m := backticked.FindStringSubmatch(cells[0])
			if m == nil {
				t.Fatalf("第 %d 行的動作沒有代號：%q", i+1, cells[0])
			}
			row := specRow{action: gm.Action(m[1]), write: yes(t, cells[2], "是", "否")}
			switch cells[3] {
			case "提出":
				row.proposes = true
			case "決定":
				row.decides = true
			case "—":
			default:
				t.Fatalf("第 %d 行的「申請」欄只能是提出、決定或 —：%q", i+1, cells[3])
			}
			for _, c := range cells[4:] {
				row.allow = append(row.allow, yes(t, c, "允許", "拒絕"))
			}
			s.rows = append(s.rows, row)
		}
	}
	return s
}

func yes(t *testing.T, cell, y, n string) bool {
	t.Helper()
	switch cell {
	case y:
		return true
	case n:
		return false
	}
	t.Fatalf("格子 %q 只能是「%s」或「%s」", cell, y, n)
	return false
}

// 驗收 G1：每個角色對每個動作的允許與拒絕，逐格和規格對照。
func TestMatrixMatchesSpec(t *testing.T) {
	t.Parallel()
	s := readSpec(t)
	if !slices.Equal(s.roles, gm.Roles()) {
		t.Fatalf("角色：規格 %v，程式 %v", s.roles, gm.Roles())
	}
	specActions := make([]gm.Action, 0, len(s.rows))
	for _, row := range s.rows {
		specActions = append(specActions, row.action)
	}
	if !slices.Equal(specActions, gm.Actions()) {
		t.Fatalf("動作：規格 %v，程式 %v", specActions, gm.Actions())
	}
	if n := len(s.roles) * len(s.rows); n != 36 {
		t.Fatalf("規格有 %d 格，README 寫的是 36 格；兩邊要一起改", n)
	}
	for _, row := range s.rows {
		if got := gm.IsWrite(row.action); got != row.write {
			t.Errorf("%s 是否寫入：規格 %v，程式 %v", row.action, row.write, got)
		}
		if got := gm.Proposes(row.action); got != row.proposes {
			t.Errorf("%s 是否提出申請：規格 %v，程式 %v", row.action, row.proposes, got)
		}
		if got := gm.Decides(row.action); got != row.decides {
			t.Errorf("%s 是否決定申請：規格 %v，程式 %v", row.action, row.decides, got)
		}
		for i, r := range s.roles {
			want := row.allow[i]
			verdict := map[bool]string{true: "允許", false: "拒絕"}[want]
			t.Run(string(r)+"/"+string(row.action)+"="+verdict, func(t *testing.T) {
				t.Parallel()
				if got := gm.Allowed([]gm.Role{r}, row.action); got != want {
					t.Errorf("%s 做 %s：規格%s，程式 %v", r, row.action, verdict, got)
				}
			})
		}
	}
}

// 職責分離：沒有一個角色同時能做「提出」與「決定」的動作（README「為什麼這樣分」第一點）。從表推，不寫死動作名稱。
func TestNoRoleBothProposesAndDecides(t *testing.T) {
	t.Parallel()
	for _, r := range gm.Roles() {
		var proposes, decides []gm.Action
		for _, a := range gm.Actions() {
			if !gm.Allowed([]gm.Role{r}, a) {
				continue
			}
			if gm.Proposes(a) {
				proposes = append(proposes, a)
			}
			if gm.Decides(a) {
				decides = append(decides, a)
			}
		}
		if len(proposes) > 0 && len(decides) > 0 {
			t.Errorf("%s 能提出（%v）也能決定（%v）", r, proposes, decides)
		}
	}
	if !slices.ContainsFunc(gm.Actions(), gm.Proposes) || !slices.ContainsFunc(gm.Actions(), gm.Decides) {
		t.Fatal("表上沒有提出或決定的動作；上面的檢查等於沒做")
	}
}

// 「是不是寫入」不只靠 README：不讀規格，直接從動作的性質推。
// 只有 *.view 可以是讀取；會提出或決定申請的動作一定是寫入；一個動作不能既提出又決定。
func TestWriteColumnFollowsFromActions(t *testing.T) {
	t.Parallel()
	for _, a := range gm.Actions() {
		view := strings.HasSuffix(string(a), ".view")
		if gm.IsWrite(a) == view {
			t.Errorf("%s：是否寫入 %v，但動作名稱%s .view 結尾", a, gm.IsWrite(a), map[bool]string{true: "是", false: "不是"}[view])
		}
		if (gm.Proposes(a) || gm.Decides(a)) && !gm.IsWrite(a) {
			t.Errorf("%s 會提出或決定申請，卻不是寫入", a)
		}
		if gm.Proposes(a) && gm.Decides(a) {
			t.Errorf("%s 既提出又決定申請", a)
		}
	}
}

// 檢視只讀：檢視允許的動作全部不是寫入。
func TestViewerOnlyReads(t *testing.T) {
	t.Parallel()
	n := 0
	for _, a := range gm.Actions() {
		if gm.Allowed([]gm.Role{gm.RoleViewer}, a) {
			n++
			if gm.IsWrite(a) {
				t.Errorf("檢視能做寫入的 %s", a)
			}
		}
	}
	if n == 0 {
		t.Fatal("檢視什麼都不能做；上面的檢查等於沒做")
	}
}

// 讀設定時檢查角色組合：能提出與能決定的角色不能在同一個帳號上。
func TestCheckRoles(t *testing.T) {
	t.Parallel()
	ok := [][]gm.Role{
		nil,
		{gm.RoleViewer},
		{gm.RoleSupport},
		{gm.RoleOperator},
		{gm.RoleApprover},
		{gm.RoleViewer, gm.RoleSupport, gm.RoleOperator},
		{gm.RoleViewer, gm.RoleApprover},
		{gm.RoleOperator, gm.RoleOperator},
	}
	for _, rs := range ok {
		if err := gm.CheckRoles(rs); err != nil {
			t.Errorf("CheckRoles(%v) = %v，要通過", rs, err)
		}
	}
	conflicting := [][]gm.Role{
		{gm.RoleSupport, gm.RoleApprover},
		{gm.RoleOperator, gm.RoleApprover},
		{gm.RoleApprover, gm.RoleViewer, gm.RoleSupport},
		gm.Roles(),
	}
	for _, rs := range conflicting {
		if err := gm.CheckRoles(rs); !errors.Is(err, gm.ErrConflictingRoles) {
			t.Errorf("CheckRoles(%v) = %v，要 ErrConflictingRoles", rs, err)
		}
	}
	for _, rs := range [][]gm.Role{{"admin"}, {gm.RoleViewer, ""}, {"Approver"}} {
		if err := gm.CheckRoles(rs); !errors.Is(err, gm.ErrUnknownRole) {
			t.Errorf("CheckRoles(%v) = %v，要 ErrUnknownRole", rs, err)
		}
	}
}

// 一個帳號有好幾個角色時取聯集；沒有角色什麼都不能做。
func TestRolesUnion(t *testing.T) {
	t.Parallel()
	both := []gm.Role{gm.RoleViewer, gm.RoleSupport}
	for _, a := range []gm.Action{gm.ActionViewRequests, gm.ActionAdjust, gm.ActionViewAudit} {
		want := gm.Allowed([]gm.Role{gm.RoleViewer}, a) || gm.Allowed([]gm.Role{gm.RoleSupport}, a)
		if got := gm.Allowed(both, a); got != want {
			t.Errorf("檢視＋客服做 %s：取聯集應為 %v，程式 %v", a, want, got)
		}
	}
	for _, a := range gm.Actions() {
		if gm.Allowed(nil, a) {
			t.Errorf("沒有角色卻能做 %s", a)
		}
	}
}

// 不認得的角色與動作一律拒絕；不認得的動作當成寫入。
func TestUnknownIsDenied(t *testing.T) {
	t.Parallel()
	every := gm.Roles()
	for _, a := range []gm.Action{"", "points.ADJUST", "points.adjust ", "player.delete"} {
		if gm.Allowed(every, a) {
			t.Errorf("不在表上的動作 %q 被允許", a)
		}
		if !gm.IsWrite(a) {
			t.Errorf("不在表上的動作 %q 沒有當成寫入", a)
		}
	}
	for _, r := range []gm.Role{"", "admin", "root", "Approver", "approver "} {
		for _, a := range gm.Actions() {
			if gm.Allowed([]gm.Role{r}, a) {
				t.Errorf("不認得的角色 %q 能做 %s", r, a)
			}
		}
	}
}

func TestParseRole(t *testing.T) {
	t.Parallel()
	for _, r := range gm.Roles() {
		got, err := gm.ParseRole(string(r))
		if err != nil || got != r {
			t.Errorf("ParseRole(%q) = %q, %v", r, got, err)
		}
	}
	for _, s := range []string{"", "admin", "Viewer", " viewer"} {
		if _, err := gm.ParseRole(s); err == nil {
			t.Errorf("ParseRole(%q) 應該失敗", s)
		}
	}
}

// Roles 與 Actions 回的是副本：呼叫端改了不影響權限表。
func TestListsAreCopies(t *testing.T) {
	t.Parallel()
	rs, as := gm.Roles(), gm.Actions()
	if len(rs) == 0 || len(as) == 0 {
		t.Fatalf("角色或動作清單是空的：%v、%v", rs, as)
	}
	rs[0] = "admin"
	as[0] = "player.delete"
	if !gm.Allowed([]gm.Role{gm.RoleViewer}, gm.ActionViewGames) || gm.Allowed([]gm.Role{"admin"}, gm.ActionViewGames) {
		t.Fatal("改了 Roles 或 Actions 的回傳值，權限表跟著變了")
	}
}
