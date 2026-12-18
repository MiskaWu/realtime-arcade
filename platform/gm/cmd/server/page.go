package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
)

//go:embed templates/page.html
var pageHTML string

//go:embed static/style.css
var styleCSS []byte

// headerWebp 是頁首插圖：平台 ui-kit 的 office-header.webp 的複本（嵌入讀不到套件目錄外；art_test.go 比對兩份一致）。
//
//go:embed static/office-header.webp
var headerWebp []byte

// consoleJS 是主控台腳本：登入（示範身分、帳號＋金鑰）與登入後的工作台都由它打 API。
//
//go:embed static/console.js
var consoleJS []byte

// page 是啟動時就產生好的頁面：內容不會變，每個請求直接回同一份。
type page struct {
	html []byte
}

// actionLabels 是動作的名稱（主控台的 data-actions）。允許與拒絕一律由 gm.Allowed 與服務決定，這裡不抄。
var actionLabels = map[gm.Action]string{
	gm.ActionViewGames:    "看遊戲狀態",
	gm.ActionViewPlayer:   "玩家查詢",
	gm.ActionViewMatches:  "查局紀錄",
	gm.ActionViewRequests: "看申請",
	gm.ActionViewAudit:    "看稽核紀錄",
	gm.ActionAdjust:       "積分調整",
	gm.ActionMaintenance:  "維護開關",
	gm.ActionRTPSwitch:    "RTP 版本切換",
	gm.ActionApprove:      "核准申請",
	gm.ActionReject:       "駁回申請",
	gm.ActionTakeOver:     "接手",
	gm.ActionCloseOut:     "查帳結案",
	gm.ActionSignIn:       "登入", // 不在權限表上，只出現在稽核紀錄
}

var roleLabels = map[gm.Role]string{
	gm.RoleViewer:   "檢視",
	gm.RoleSupport:  "客服",
	gm.RoleOperator: "營運",
	gm.RoleApprover: "核准",
}

// roleNotes 是一個角色在這一頁能做什麼的一句（主控台的 data-role-notes）：示範身分入口每位一顆按鈕，各寫這一句。
// 照 platform/gm/README.md 的權限表寫，只寫這一頁做得到的事（維護開關與 RTP 切換還沒有畫面）。
var roleNotes = map[gm.Role]string{
	gm.RoleViewer:   "只能查玩家，不能改任何東西",
	gm.RoleSupport:  "查玩家、調整積分；超過門檻的調整變成申請",
	gm.RoleOperator: "調整積分、看稽核紀錄；超過門檻的調整變成申請",
	gm.RoleApprover: "核准或駁回別人的申請；不能自己提出調整",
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

// codeLabels 是拒絕原因的名稱（主控台的 data-codes），gm.Codes 的每一個都要有（TestEveryCodeAndStateHasLabel）。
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
	"not_adjustable":   "這款沒有跨局的積分可以調整",
	"not_applied":      "查過遊戲那邊的帳，這筆沒有生效",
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

// demoURL 是示範那一份的網址（ADR-0007 第 4 題：正式那一份的登入頁最上面一顆「用示範身分進入」帶過去）。
// 示範那一份的部署（單元、網址前綴、大廳那一格）是 ADR-0007 B5。
const demoURL = "/gm-demo/"

// entry 是這一份頁面的種類：環境加上收哪一種身分。
type entry struct {
	env  api.Env
	mode api.Mode
}

// envLabels 是頁首的環境標示（驗收 D9、g-gm-split-modes SM6）：收示範身分的正式站寫明資料是示範用、不會動到玩家帳。
// 每一種環境與模式都要有（TestConsoleEnvBanner、TestEveryModeHasBanner）。
var envLabels = map[entry]string{
	{api.EnvProd, api.ModeBoth}:     "示範站：資料是示範用，不會動到玩家帳",
	{api.EnvProd, api.ModeDemo}:     "示範站：資料是示範用，不會動到玩家帳",
	{api.EnvProd, api.ModeOfficial}: "正式站",
	{api.EnvNext, api.ModeBoth}:     "預備環境",
	{api.EnvNext, api.ModeDemo}:     "預備環境・示範：資料是示範用，不會動到玩家帳",
	{api.EnvNext, api.ModeOfficial}: "預備環境",
}

// demoNotes 是示範身分入口的說明：兩種並存時提醒示範身分不能動接上的遊戲；只示範的一份不接遊戲，不提。
var demoNotes = map[api.Mode]string{
	api.ModeBoth: "不用帳號，點一位就進去；四位各是一個角色，登入後頂列可以直接換人，自己走完「提出申請、另一個人核准」。" +
		"示範身分做的事都標成示範，不能動已接上遊戲的真帳。這是共用示範資料，請不要填真實個資。",
	api.ModeDemo: "不用帳號，點一位就進去；四位各是一個角色，登入後頂列可以直接換人，自己走完「提出申請、另一個人核准」。" +
		"這一份只有示範資料、不連任何遊戲，更新版本時清空。這是共用示範資料，請不要填真實個資。",
}

// errNoEnvLabel 是環境沒有頁首的標示：新增環境或模式時要在 envLabels 補一句，否則服務起不來。
var errNoEnvLabel = errors.New("這個環境沒有頁首的標示")

// pageData 是頁面的資料：*Names 與 RoleNotes 是給腳本的名稱對照（JSON，放在 data-* 屬性），腳本裡不另抄。
// Demo、Official 是這一份收的登入：伺服器只放收的那幾段，腳本照頁面上有哪幾段接線（驗收 g-gm-split-modes SM6）。
type pageData struct {
	Base         string
	EnvLabel     string
	Demo         bool   // 示範人物那一段（沒有時最上面是連到示範那一份的一顆）
	Official     bool   // 帳號＋金鑰那一段（兩種並存時收在示範身分下面）
	DemoNote     string // 示範身分入口的說明
	DemoURL      string
	Headline     string // 登入頁的標題
	RoleNames    string
	RoleNotes    string
	ActionNames  string
	OutcomeNames string
	EventNames   string
	CodeNames    string
	StateNames   string
}

var tmpl = template.Must(template.New("page").Parse(pageHTML))

// renderPage 產生頁面：工作台每一份都一樣，登入頁只放這一份收的登入（驗收 g-gm-split-modes SM6），頁首的環境標示照環境與模式；
// 名稱對照由上面的表轉成 JSON。
func renderPage(env api.Env, mode api.Mode) (*page, error) {
	label, ok := envLabels[entry{env, mode}]
	if !ok {
		return nil, fmt.Errorf("環境 %q、模式 %q：%w", env, mode, errNoEnvLabel)
	}
	d := pageData{
		Base: base, EnvLabel: label, Demo: mode.Demo(), Official: mode.Official(),
		DemoNote: demoNotes[mode], DemoURL: demoURL, Headline: "選一位示範身分進入",
	}
	if !mode.Demo() {
		d.Headline = "用帳號與金鑰登入"
	}
	roles, actions := map[gm.Role]string{}, map[gm.Action]string{}
	for _, r := range gm.Roles() {
		roles[r] = roleLabels[r]
	}
	for _, a := range append(gm.Actions(), gm.ActionSignIn) {
		actions[a] = actionLabels[a]
	}
	for _, n := range []struct {
		dst  *string
		what string
		v    any
	}{
		{&d.RoleNames, "角色名稱", roles},
		{&d.RoleNotes, "角色能做什麼", roleNotes},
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
	var b bytes.Buffer
	if err := tmpl.Execute(&b, d); err != nil {
		return nil, fmt.Errorf("產生頁面: %w", err)
	}
	return &page{html: b.Bytes()}, nil
}
