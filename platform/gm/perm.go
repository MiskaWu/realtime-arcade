// Package gm 是跨遊戲的 GM 後台：角色與權限表、指令、服務。
// 位置與介面見 docs/adr/0005-gm-backoffice.md；權限表的文字版在 README.md，是測試的依據。
package gm

import (
	"errors"
	"fmt"
	"slices"
)

// Role 是 GM 帳號的角色。一個帳號可以有好幾個角色，權限取聯集。
type Role string

// 四種角色。
const (
	RoleViewer   Role = "viewer"   // 檢視：只看遊戲狀態與玩家
	RoleSupport  Role = "support"  // 客服：查玩家、看申請、提出積分調整
	RoleOperator Role = "operator" // 營運：客服能做的，加稽核紀錄、維護開關、提出 RTP 版本切換
	RoleApprover Role = "approver" // 核准：核准或駁回別人的申請，不自己提出
)

// Action 是 GM 能做的一件事。讀取與寫入都要經過權限表。
type Action string

// 權限表上的動作；說明見 README.md 的權限表。
const (
	ActionViewGames    Action = "game.view"
	ActionViewPlayer   Action = "player.view"
	ActionViewMatches  Action = "match.view"
	ActionViewRequests Action = "request.view"
	ActionViewAudit    Action = "audit.view"
	ActionAdjust       Action = "points.adjust"
	ActionMaintenance  Action = "game.maintenance"
	ActionRTPSwitch    Action = "game.rtp"
	ActionApprove      Action = "request.approve"
	ActionReject       Action = "request.reject"
	ActionTakeOver     Action = "command.takeover"
	ActionCloseOut     Action = "command.closeout"
)

// 角色設定的錯。
var (
	ErrUnknownRole      = errors.New("沒有這個角色")
	ErrConflictingRoles = errors.New("同一個帳號不能同時有能提出申請與能決定申請的角色")
)

// roles 是權限表的欄，順序和 README.md 的表頭一樣。
var roles = [...]Role{RoleViewer, RoleSupport, RoleOperator, RoleApprover}

// part 是一個動作在申請流程裡的位置：提出申請、決定申請，或都不是。
type part uint8

const (
	none    part = iota
	propose      // 可能成為申請（超過門檻的調整、RTP 切換）
	decide       // 核准或駁回申請，或接手完成別人的決定
)

// grant 是權限表的一列：一個動作、它會不會改變狀態、它在申請流程裡的位置、每個角色允不允許（和 roles 同順序）。
type grant struct {
	action Action
	write  bool
	part   part
	allow  [len(roles)]bool
}

const (
	allow = true
	deny  = false
	write = true
	read  = false
)

// table 是權限表本身：一個動作一列。不在表上的動作與角色一律拒絕，不在表上的動作一律當成寫入。
// 改這張表要同時改 README.md 的文字版，TestMatrixMatchesSpec 逐格核對兩邊。
var table = [...]grant{
	//                                         檢視   客服   營運   核准
	{ActionViewGames, read, none, [...]bool{allow, allow, allow, allow}},
	{ActionViewPlayer, read, none, [...]bool{allow, allow, allow, allow}},
	{ActionViewMatches, read, none, [...]bool{deny, allow, allow, deny}},
	{ActionViewRequests, read, none, [...]bool{deny, allow, allow, allow}},
	{ActionViewAudit, read, none, [...]bool{deny, deny, allow, allow}},
	{ActionAdjust, write, propose, [...]bool{deny, allow, allow, deny}},
	{ActionMaintenance, write, none, [...]bool{deny, deny, allow, deny}},
	{ActionRTPSwitch, write, propose, [...]bool{deny, deny, allow, deny}},
	{ActionApprove, write, decide, [...]bool{deny, deny, deny, allow}},
	{ActionReject, write, decide, [...]bool{deny, deny, deny, allow}},
	{ActionTakeOver, write, decide, [...]bool{deny, deny, deny, allow}},
	{ActionCloseOut, write, decide, [...]bool{deny, deny, deny, allow}},
}

// Roles 列出全部角色，順序同權限表的欄。回的是副本。
func Roles() []Role { return slices.Clone(roles[:]) }

// Actions 列出權限表上的全部動作，順序同權限表的列。
func Actions() []Action {
	out := make([]Action, 0, len(table))
	for _, g := range table {
		out = append(out, g.action)
	}
	return out
}

// ParseRole 把設定裡的角色名稱轉成 Role；大小寫與空白都要完全相同。
func ParseRole(s string) (Role, error) {
	if i := slices.Index(roles[:], Role(s)); i >= 0 {
		return roles[i], nil
	}
	return "", fmt.Errorf("角色 %q：%w", s, ErrUnknownRole)
}

// Allowed 回答帶著這些角色的帳號能不能做這個動作：任一個角色在權限表上允許就允許。
func Allowed(rs []Role, a Action) bool {
	g, ok := lookup(a)
	if !ok {
		return false
	}
	for _, r := range rs {
		if i := slices.Index(roles[:], r); i >= 0 && g.allow[i] {
			return true
		}
	}
	return false
}

// IsWrite 回答這個動作會不會改變狀態；不在權限表上的動作當成會。
func IsWrite(a Action) bool {
	g, ok := lookup(a)
	return !ok || g.write
}

func lookup(a Action) (grant, bool) {
	i := slices.IndexFunc(table[:], func(g grant) bool { return g.action == a })
	if i < 0 {
		return grant{}, false
	}
	return table[i], true
}

// Proposes 回答這個動作會不會成為申請（要另一個人決定）。
func Proposes(a Action) bool { return partOf(a) == propose }

// Decides 回答這個動作是不是只有核准的人能做的：核准、駁回、接手。
func Decides(a Action) bool { return partOf(a) == decide }

// CheckRoles 檢查一個帳號的角色組合：不認得的角色回 ErrUnknownRole；
// 權限取聯集之後同時能做「提出」與「決定」的動作，回 ErrConflictingRoles。職責分離因此是角色設定本身的性質，不靠事後比對帳號。
func CheckRoles(rs []Role) error {
	for _, r := range rs {
		if !slices.Contains(roles[:], r) {
			return fmt.Errorf("角色 %q：%w", r, ErrUnknownRole)
		}
	}
	var can [decide + 1]bool
	for _, g := range table {
		if Allowed(rs, g.action) {
			can[g.part] = true
		}
	}
	if can[propose] && can[decide] {
		return fmt.Errorf("角色 %v：%w", rs, ErrConflictingRoles)
	}
	return nil
}

func partOf(a Action) part {
	g, ok := lookup(a)
	if !ok {
		return none
	}
	return g.part
}
