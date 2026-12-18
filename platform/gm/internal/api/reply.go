package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 回應一律是 JSON，不快取。錯誤只回代碼（與要不要用同一個編號重送），不回錯誤字串：
// 服務層的錯誤字串帶玩家識別碼與內部原因，只寫進日誌（ADR-0005 待決：第五段 API 只回代碼）。

type errorBody struct {
	Code  string `json:"code"`
	Retry *bool  `json:"retry_same_id,omitempty"` // 有值時：true 是用同一個編號重送會完成，false 是重送沒有用
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // 寫回應失敗代表連線已斷，沒有別的能做
}

func fail(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, errorBody{Code: code})
}

func failRetry(w http.ResponseWriter, status int, code string, retry bool) {
	writeJSON(w, status, errorBody{Code: code, Retry: &retry})
}

// readErrors 是讀取方法的錯誤對照；不在表上的是後端不通（例如遊戲的帳本連不上），回 503。
var readErrors = [...]struct {
	err    error
	status int
	code   string
}{
	{gm.ErrInvalid, http.StatusBadRequest, "invalid"},
	{gm.ErrForbidden, http.StatusForbidden, "forbidden"},
	{gm.ErrDemoGame, http.StatusForbidden, "demo_game"},
	{gm.ErrNoPlayer, http.StatusNotFound, "no_player"},
	{gm.ErrNoLookup, http.StatusNotFound, "no_lookup"},
	{gm.ErrMatchNotFound, http.StatusNotFound, "no_match"},
	{gm.ErrMatchesBusy, http.StatusServiceUnavailable, "busy"},
	{gm.ErrStoreFull, http.StatusServiceUnavailable, "store_full"}, // 稽核紀錄滿了：查詢寫不進紀錄就不查
	{gm.ErrCorrupt, http.StatusInternalServerError, "internal"},
}

func readStatus(err error) (int, string) {
	for _, e := range readErrors {
		if errors.Is(err, e.err) {
			return e.status, e.code
		}
	}
	return http.StatusServiceUnavailable, "unavailable"
}

// resultBody 是一道指令處理過的結果：生效、成為申請，或確定的拒絕（寫了稽核紀錄，同一個編號重送回同一個結果）。
type resultBody struct {
	Command string `json:"command"`
	Outcome string `json:"outcome"`
	Code    string `json:"code,omitempty"`
	Request string `json:"request,omitempty"`
	Replay  bool   `json:"replay"`
	Seq     uint64 `json:"seq"`
}

type gameBody struct {
	ID        gm.GameID         `json:"id"`
	Name      string            `json:"name"`
	Connected bool              `json:"connected"` // 調整直接記進遊戲的帳；false 是只記在後台（替身）
	Demo      bool              `json:"demo"`      // 示範身分能動這一款
	Features  []string          `json:"features"`
	Note      string            `json:"note,omitempty"`
	Targets   map[string]string `json:"targets,omitempty"`
}

type adjustmentBody struct {
	At             time.Time `json:"at"`
	Command        string    `json:"command"`
	Request        string    `json:"request,omitempty"`
	Amount         int64     `json:"amount"`
	Reason         string    `json:"reason"`
	By             string    `json:"by"`
	ByName         string    `json:"by_name,omitempty"`
	ApprovedBy     string    `json:"approved_by,omitempty"`
	ApprovedByName string    `json:"approved_by_name,omitempty"`
	TakenBy        string    `json:"taken_by,omitempty"` // 原帳號沒有完成、由別人接手時
	TakenByName    string    `json:"taken_by_name,omitempty"`
	Demo           bool      `json:"demo"`
}

type playerBody struct {
	Game        gm.GameID        `json:"game"`
	GameName    string           `json:"game_name"`
	Connected   bool             `json:"connected"`
	Player      gm.PlayerID      `json:"player"`
	Points      bool             `json:"points"` // false：這款沒有跨局的積分，沒有餘額、不能調整
	Balance     int64            `json:"balance"`
	Adjustments []adjustmentBody `json:"adjustments"`
}

func (a *API) playerOf(v gm.PlayerView, g Game) playerBody {
	out := playerBody{Game: v.Game, GameName: g.Name, Connected: g.Connected, Player: v.Player, Points: !v.NoPoints, Balance: v.Balance, Adjustments: []adjustmentBody{}}
	for _, adj := range v.Adjustments {
		out.Adjustments = append(out.Adjustments, adjustmentBody{
			At: adj.At, Command: string(adj.Command), Request: string(adj.Request), Amount: adj.Amount, Reason: adj.Reason,
			By: string(adj.By), ByName: a.nameOf(adj.By), ApprovedBy: string(adj.ApprovedBy), ApprovedByName: a.nameOf(adj.ApprovedBy),
			TakenBy: string(adj.TakenBy), TakenByName: a.nameOf(adj.TakenBy), Demo: adj.Demo,
		})
	}
	return out
}

type requestBody struct {
	ID            string    `json:"id"`
	Action        string    `json:"action"`
	Game          gm.GameID `json:"game"`
	Player        string    `json:"player"`
	Amount        int64     `json:"amount"`
	Reason        string    `json:"reason"`
	Requester     string    `json:"requester"`
	RequesterName string    `json:"requester_name,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	State         string    `json:"state"`
	DecidedBy     string    `json:"decided_by,omitempty"`
	DecidedByName string    `json:"decided_by_name,omitempty"`
	DecidedAt     time.Time `json:"decided_at,omitzero"`
	Note          string    `json:"note,omitempty"`
	TakenBy       string    `json:"taken_by,omitempty"`
	TakenByName   string    `json:"taken_by_name,omitempty"`
}

func (a *API) requestOf(r gm.Request) requestBody {
	return requestBody{
		ID: string(r.ID), Action: string(r.Action), Game: r.Input.Game, Player: string(r.Input.Player), Amount: r.Input.Amount, Reason: r.Input.Reason,
		Requester: string(r.Requester), RequesterName: a.nameOf(r.Requester), CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, State: string(r.State),
		DecidedBy: string(r.DecidedBy), DecidedByName: a.nameOf(r.DecidedBy), DecidedAt: r.DecidedAt, Note: r.Note,
		TakenBy: string(r.TakenBy), TakenByName: a.nameOf(r.TakenBy),
	}
}

type recordBody struct {
	Seq       uint64    `json:"seq"`
	At        time.Time `json:"at"`
	Actor     string    `json:"actor"`
	ActorName string    `json:"actor_name,omitempty"`
	Roles     []gm.Role `json:"roles"`
	Demo      bool      `json:"demo"`
	Command   string    `json:"command"`
	Action    string    `json:"action"`
	Game      gm.GameID `json:"game,omitempty"`
	Player    string    `json:"player,omitempty"`
	Amount    int64     `json:"amount,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	From      string    `json:"from,omitempty"` // 查局紀錄的範圍、游標或局號
	To        string    `json:"to,omitempty"`
	Before    string    `json:"before,omitempty"`
	Match     string    `json:"match,omitempty"`
	Outcome   string    `json:"outcome"`
	Code      string    `json:"code,omitempty"`
	Request   string    `json:"request,omitempty"`
	Event     string    `json:"event,omitempty"`
	Note      string    `json:"note,omitempty"` // 查帳結案寫下的結果才有
}

func (a *API) recordsOf(rs []gm.Record) []recordBody {
	out := make([]recordBody, 0, len(rs))
	for _, r := range rs {
		req := r.Request
		if req == "" {
			req = r.Input.Request
		}
		out = append(out, recordBody{
			Seq: r.Seq, At: r.At, Actor: string(r.Actor), ActorName: a.nameOf(r.Actor), Roles: r.Roles, Demo: r.Demo,
			Command: string(r.Command), Action: string(r.Action), Game: r.Input.Game, Player: string(r.Input.Player),
			Amount: r.Input.Amount, Reason: r.Input.Reason, From: r.Input.From, To: r.Input.To, Before: r.Input.Before, Match: string(r.Input.Match),
			Outcome: string(r.Outcome), Code: string(r.Code),
			Request: string(req), Event: string(r.Event), Note: r.Note,
		})
	}
	return out
}
