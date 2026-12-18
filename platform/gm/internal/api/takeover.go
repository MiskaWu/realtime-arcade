package api

import (
	"net/http"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// danglingBody 是一筆懸著的意圖；Stuck 為真時原帳號已經停用，自己重送不了，要由核准人接手。
type danglingBody struct {
	recordBody
	Stuck bool `json:"stuck"`
}

func (a *API) dangling(w http.ResponseWriter, r *http.Request, c caller) {
	rs, err := a.cfg.Service.Dangling(r.Context(), c.sess.actor)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	out := make([]danglingBody, 0, len(rs))
	for i, b := range a.recordsOf(rs) {
		out = append(out, danglingBody{recordBody: b, Stuck: a.gone(rs[i])})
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
		fail(w, http.StatusForbidden, "forbidden")
		return
	}
	rs, err := a.cfg.Service.Dangling(r.Context(), c.sess.actor)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	for _, rec := range rs {
		if rec.Command == body.Command && !a.gone(rec) {
			fail(w, http.StatusConflict, "account_active")
			return
		}
	}
	res, err := a.cfg.Service.TakeOver(r.Context(), c.sess.actor, body.Command)
	a.reply(w, r, c, res, err)
}
