package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

//go:embed templates/page.html
var pageHTML string

//go:embed static/style.css
var styleCSS []byte

// headerWebp 是頁首插圖：平台 ui-kit 的 office-header.webp 的複本（嵌入讀不到套件目錄外；art_test.go 比對兩份一致）。
//
//go:embed static/office-header.webp
var headerWebp []byte

// consoleJS 是主控台腳本：只有本機與預備環境的頁面載入它（正式環境的處理者沒有這條路徑）。
//
//go:embed static/console.js
var consoleJS []byte

// page 是啟動時就產生好的頁面：內容不會變，每個請求直接回同一份。console 是有登入區塊與主控台腳本的版本。
type page struct {
	html    []byte
	console bool
}

// label 是一個動作在頁面上的名稱與說明（說明照 platform/gm/README.md 的權限表）。允許與拒絕一律由 gm.Allowed 決定，這裡不抄。
type label struct{ name, desc string }

var actionLabels = map[gm.Action]label{
	gm.ActionViewGames:    {"看遊戲狀態", "看各款遊戲的維護狀態與 RTP 版本"},
	gm.ActionViewPlayer:   {"玩家查詢", "某款遊戲的帳本與局紀錄"},
	gm.ActionViewRequests: {"看申請", "看待核准與已決定的申請"},
	gm.ActionViewAudit:    {"看稽核紀錄", "所有帳號的所有動作，含被拒的嘗試"},
	gm.ActionAdjust:       {"積分調整", "門檻以內直接生效，超過門檻成為申請"},
	gm.ActionMaintenance:  {"維護開關", "單款遊戲停收新局、排空進行中的局"},
	gm.ActionRTPSwitch:    {"RTP 版本切換", "提出切換的申請，要另一個人核准"},
	gm.ActionApprove:      {"核准申請", "核准別人的申請，不能核准自己的"},
	gm.ActionReject:       {"駁回申請", "駁回別人的申請"},
}

var roleLabels = map[gm.Role]string{
	gm.RoleViewer:   "檢視",
	gm.RoleSupport:  "客服",
	gm.RoleOperator: "營運",
	gm.RoleApprover: "核准",
}

var outcomeLabels = map[gm.Outcome]string{
	gm.OutcomeDone:     "生效",
	gm.OutcomePending:  "成為申請",
	gm.OutcomeRefused:  "被拒",
	gm.OutcomeApplying: "記帳中",
}

// eventLabels 是決定申請的紀錄要顯示的結果：駁回「生效」讀起來像調整生效了，所以照申請的事件寫。
var eventLabels = map[gm.Event]string{
	gm.EventApproving: "核准，記帳中",
	gm.EventApproved:  "核准，已記帳",
	gm.EventRejected:  "已駁回",
	gm.EventFailed:    "核准了但記帳被拒",
	gm.EventExpired:   "申請已過期",
}

// codeLabels 是拒絕原因的名稱：唯讀頁的稽核紀錄與主控台（data-codes）共用，gm.Codes 的每一個都要有（TestEveryCodeAndStateHasLabel）。
var codeLabels = map[gm.Code]string{
	"forbidden":        "沒有權限",
	"writes_disabled":  "這個環境關閉了寫入",
	"self_approval":    "不能決定自己提出的申請",
	"insufficient":     "玩家積分不夠扣",
	"no_request":       "沒有這筆申請",
	"not_pending":      "這筆申請已經有人決定了",
	"expired":          "申請已經過期",
	"balance_limit":    "調整後的餘額會超過帳本的上限",
	"game_unavailable": "這款遊戲不在設定裡",
	"no_player":        "遊戲裡沒有這位玩家",
	"game_cap":         "超過遊戲自己的調整上限",
	"demo_game":        "示範身分不能動接上遊戲的帳",
	"demo_request":     "正式帳號不能決定示範身分提出的申請",
}

// stateLabels 是申請狀態的名稱（主控台的 data-states）。
var stateLabels = map[gm.RequestState]string{
	gm.StatePending:   "待決",
	gm.StateApproving: "核准了，記帳中",
	gm.StateApproved:  "已核准",
	gm.StateRejected:  "已駁回",
	gm.StateFailed:    "核准了但記帳被拒",
	gm.StateExpired:   "已過期",
}

type cellView struct {
	Key     string // 角色/動作，測試用來對格子
	Allowed bool
}

type actionRow struct {
	Name, Desc, Code string
	Write            bool
	Cells            []cellView
}

type recordRow struct {
	Seq, At, Actor, Roles, Action, Target, Amount, Note, Outcome, OutcomeKey, Hash string
}

type pageData struct {
	Base       string
	Roles      []string
	Actions    []actionRow
	Records    []recordRow
	ChainOK    bool
	ChainError string
	// Console 是本機與預備環境的頁面：登入區塊與登入後的工作台，加上主控台腳本；不放示範的權限表與稽核紀錄。
	// *Names 是給腳本的名稱對照（JSON，放在 data-* 屬性），和唯讀頁用同一份對照表，腳本裡不另抄。
	Console      bool
	RoleNames    string
	ActionNames  string
	OutcomeNames string
	EventNames   string
	CodeNames    string
	StateNames   string
}

var tmpl = template.Must(template.New("page").Parse(pageHTML))

// renderPage 把示範資料畫成頁面。權限表逐格問 gm.Allowed；鏈由 gm.VerifyChain 驗，驗不過時頁面照實寫失敗。
// console 為真時多畫登入區塊（本機與預備環境）。
func renderPage(v *demoView, console bool) (*page, error) {
	d := pageData{Base: base, Console: console}
	if console {
		roles, actions := map[gm.Role]string{}, map[gm.Action]string{}
		for _, r := range gm.Roles() {
			roles[r] = roleLabels[r]
		}
		for _, a := range gm.Actions() {
			actions[a] = actionLabels[a].name
		}
		for _, n := range []struct {
			dst  *string
			what string
			v    any
		}{
			{&d.RoleNames, "角色名稱", roles},
			{&d.ActionNames, "動作名稱", actions},
			{&d.OutcomeNames, "結果名稱", outcomeLabels},
			{&d.EventNames, "申請事件名稱", eventLabels},
			{&d.CodeNames, "拒絕原因名稱", codeLabels},
			{&d.StateNames, "申請狀態名稱", stateLabels},
		} {
			b, err := json.Marshal(n.v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", n.what, err)
			}
			*n.dst = string(b)
		}
	}
	for _, r := range gm.Roles() {
		d.Roles = append(d.Roles, roleLabels[r])
	}
	for _, a := range gm.Actions() {
		row := actionRow{Name: actionLabels[a].name, Desc: actionLabels[a].desc, Code: string(a), Write: gm.IsWrite(a)}
		for _, r := range gm.Roles() {
			row.Cells = append(row.Cells, cellView{Key: string(r) + "/" + string(a), Allowed: gm.Allowed([]gm.Role{r}, a)})
		}
		d.Actions = append(d.Actions, row)
	}
	if err := gm.VerifyChain(v.records); err != nil {
		d.ChainError = err.Error()
	} else {
		d.ChainOK = true
	}
	seqs := map[gm.CommandID][]uint64{} // 同一道指令的紀錄：要記帳的有意圖與結果兩筆
	for _, r := range v.records {
		seqs[r.Command] = append(seqs[r.Command], r.Seq)
	}
	for _, r := range v.records {
		row := recordRowOf(r, v.names)
		row.Outcome += pairNote(r, seqs[r.Command])
		d.Records = append(d.Records, row)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("產生頁面: %w", err)
	}
	return &page{html: b.Bytes(), console: console}, nil
}

func recordRowOf(r gm.Record, names map[gm.OperatorID]string) recordRow {
	roles := make([]string, 0, len(r.Roles))
	for _, role := range r.Roles {
		roles = append(roles, roleLabels[role])
	}
	row := recordRow{
		Seq:        strconv.FormatUint(r.Seq, 10),
		At:         r.At.In(taipei).Format("01/02 15:04"),
		Actor:      names[r.Actor],
		Roles:      strings.Join(roles, "、"),
		Action:     actionLabels[r.Action].name,
		Note:       r.Input.Reason,
		Outcome:    outcomeLabels[r.Outcome],
		OutcomeKey: string(r.Outcome),
		Hash:       r.Hash[:12],
	}
	if row.Actor == "" {
		row.Actor = string(r.Actor)
	}
	switch {
	case r.Input.Player != "":
		row.Target = string(r.Input.Player)
	case r.Input.Request != "":
		row.Target = "申請 " + string(r.Input.Request)
	}
	if r.Input.Amount != 0 {
		row.Amount = signed(r.Input.Amount)
	}
	if s, ok := eventLabels[r.Event]; ok {
		row.Outcome = s
	}
	if r.Outcome == gm.OutcomeRefused {
		row.Outcome += "：" + codeLabel(r.Code)
	}
	return row
}

// pairNote 把同一道指令的意圖與結果互相標出來：只看一筆時，「記帳中」與結果的金額、原因相同，讀起來像記了兩次。
func pairNote(r gm.Record, seqs []uint64) string {
	if r.Outcome == gm.OutcomeApplying {
		if len(seqs) < 2 {
			return "，還沒有結果"
		}
		return fmt.Sprintf("，結果在第 %d 筆", seqs[1])
	}
	if len(seqs) == 2 && seqs[0] != r.Seq {
		return fmt.Sprintf("（接續第 %d 筆）", seqs[0])
	}
	return ""
}

func codeLabel(c gm.Code) string {
	if s, ok := codeLabels[c]; ok {
		return s
	}
	return string(c)
}

// signed 把積分寫成帶正負號、每三位一個逗號的字。
func signed(n int64) string {
	sign := "+"
	if n < 0 {
		sign, n = "−", -n
	}
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}
