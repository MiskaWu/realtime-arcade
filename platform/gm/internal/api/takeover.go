package api

import (
	"net/http"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// danglingBody 是一筆懸著的意圖；Stuck 為真時原帳號已經停用，自己重送不了，要由核准人接手。
// Applies 是完成時會記的帳，畫面只讀這一份就知道給誰多少（lessons L-1320）。
type danglingBody struct {
	recordBody
	Stuck   bool        `json:"stuck"`
	Applies appliesBody `json:"applies"`
}

// appliesBody 是完成一筆懸著的意圖會記的帳：直接調整是它自己的內容，核准是它核准的那筆申請提出時的內容與提出的人。
type appliesBody struct {
	Game          gm.GameID `json:"game"`
	Player        string    `json:"player"`
	Amount        int64     `json:"amount"`
	Reason        string    `json:"reason"`
	Requester     string    `json:"requester,omitempty"`
	RequesterName string    `json:"requester_name,omitempty"`
}

func (a *API) dangling(w http.ResponseWriter, r *http.Request, c caller) {
	ds, err := a.cfg.Service.Dangling(r.Context(), c.sess.actor)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	rs := make([]gm.Record, 0, len(ds))
	for _, d := range ds {
		rs = append(rs, d.Record)
	}
	out := make([]danglingBody, 0, len(ds))
	for i, b := range a.recordsOf(rs) {
		d, in := ds[i], ds[i].Applies
		out = append(out, danglingBody{recordBody: b, Stuck: a.gone(d.Record), Applies: appliesBody{
			Game: in.Game, Player: string(in.Player), Amount: in.Amount, Reason: in.Reason,
			Requester: string(d.Requester), RequesterName: a.nameOf(d.Requester),
		}})
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": out})
}

// gone 回答寫這筆紀錄的正式帳號是不是已經停用，或從設定裡拿掉了。示範身分不會停用。
func (a *API) gone(r gm.Record) bool {
	acc, ok := a.accounts[r.Actor]
	return !r.Demo && (!ok || acc.Disabled)
}

// takeOver 由核准人完成停用帳號懸著的意圖（ADR-0005 決策 10）：command 是原本的指令編號，GET /v1/audit/dangling 列出來的。
// 原帳號還能用的不給接手：他用同一個編號重送就會完成，結果紀錄才會是做決定的那個人。
func (a *API) takeOver(w http.ResponseWriter, r *http.Request, c caller) {
	var body struct {
		Command gm.CommandID `json:"command"`
	}
	if !a.decode(w, r, &body) {
		return
	}
	if !gm.Allowed(c.sess.actor.Roles, gm.ActionTakeOver) {
		a.refuseTakeOver(w, r, c, body.Command, http.StatusForbidden, "forbidden", "這個角色不能接手")
		return
	}
	rs, err := a.cfg.Service.Dangling(r.Context(), c.sess.actor)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	for _, rec := range rs {
		if rec.Command == body.Command && !a.gone(rec.Record) {
			a.refuseTakeOver(w, r, c, body.Command, http.StatusConflict, "account_active", "原帳號還能用，由他用同一個編號重送")
			return
		}
	}
	res, err := a.cfg.Service.TakeOver(r.Context(), c.sess.actor, body.Command)
	a.reply(w, r, c, res, err)
}

// refuseTakeOver 回一個沒有留下結果的接手拒絕，照 reply 的寫法記一行日誌：被擋的接手不寫稽核紀錄
// （編號是原本那道指令的，不能多寫一筆），日誌是唯一查得到誰、哪一道、為什麼的地方。
func (a *API) refuseTakeOver(w http.ResponseWriter, r *http.Request, c caller, cmd gm.CommandID, status int, code, why string) {
	a.log.WarnContext(r.Context(), "指令沒有留下結果", "actor", string(c.sess.actor.ID), "path", r.URL.Path, "command", string(cmd), "code", code, "err", why)
	fail(w, status, code)
}
