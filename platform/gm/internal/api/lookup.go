package api

import (
	"net/http"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

// 查局紀錄（ADR-0005 決策 11）：POST /v1/matches（清單）與 POST /v1/match（一局的明細）。原因必填、放本文；
// 權限、示範身分、內容的規定、先寫稽核紀錄都由服務做（gm.Service.Matches、Match）。回應的欄位名稱照搶記憶體 protocol.md §9。

type matchesBody struct {
	Game   gm.GameID   `json:"game"`
	Player gm.PlayerID `json:"player"`
	Reason string      `json:"reason"`
	From   string      `json:"from"`
	To     string      `json:"to"`
	Before string      `json:"before"`
}

type matchBody struct {
	Game   gm.GameID   `json:"game"`
	Player gm.PlayerID `json:"player"`
	Reason string      `json:"reason"`
	Match  gm.MatchID  `json:"match"`
}

type matchRow struct {
	Match        gm.MatchID `json:"match"`
	EndedAt      string     `json:"ended_at"`
	RulesVersion int64      `json:"rules_version"`
	Seat         int64      `json:"seat"`
	Score        int64      `json:"score"`
	Chips        int64      `json:"chips"`
	Wagered      int64      `json:"wagered"`
	PaidOut      int64      `json:"paid_out"`
}

type settlementRow struct {
	Seq    int64  `json:"seq"`
	AtMs   int64  `json:"at_ms"`
	Bet    int64  `json:"bet"`
	Payout int64  `json:"payout"`
	Target string `json:"target"`
	Build  string `json:"build"`
}

type refundRow struct {
	Seq    int64  `json:"seq"`
	AtMs   int64  `json:"at_ms"`
	Amount int64  `json:"amount"`
	Build  string `json:"build"`
}

type detailBody struct {
	matchRow
	Settlements []settlementRow `json:"settlements"`
	Refunds     []refundRow     `json:"refunds"`
}

// utcMillis 是回應的時間格式：RFC 3339 的 UTC、到毫秒（和遊戲那邊相同）。
const utcMillis = "2006-01-02T15:04:05.000Z"

func rowOf(s gm.MatchSummary) matchRow {
	return matchRow{
		Match: s.Match, EndedAt: s.EndedAt.UTC().Format(utcMillis), RulesVersion: s.RulesVersion, Seat: s.Seat,
		Score: s.Score, Chips: s.Chips, Wagered: s.Wagered, PaidOut: s.PaidOut,
	}
}

func (a *API) matches(w http.ResponseWriter, r *http.Request, c caller) {
	var body matchesBody
	if !a.decode(w, r, &body) {
		return
	}
	page, err := a.cfg.Service.Matches(r.Context(), c.sess.actor, gm.MatchQuery{
		Game: body.Game, Player: body.Player, Reason: body.Reason, From: body.From, To: body.To, Before: body.Before,
	})
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	rows := make([]matchRow, 0, len(page.Matches))
	for _, s := range page.Matches {
		rows = append(rows, rowOf(s))
	}
	out := map[string]any{"matches": rows}
	if page.Next != "" {
		out["next"] = page.Next
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) match(w http.ResponseWriter, r *http.Request, c caller) {
	var body matchBody
	if !a.decode(w, r, &body) {
		return
	}
	d, err := a.cfg.Service.Match(r.Context(), c.sess.actor, gm.MatchQuery{Game: body.Game, Player: body.Player, Reason: body.Reason, Match: body.Match})
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	out := detailBody{matchRow: rowOf(d.MatchSummary), Settlements: make([]settlementRow, 0, len(d.Settlements)), Refunds: make([]refundRow, 0, len(d.Refunds))}
	for _, s := range d.Settlements {
		out.Settlements = append(out.Settlements, settlementRow(s))
	}
	for _, rf := range d.Refunds {
		out.Refunds = append(out.Refunds, refundRow(rf))
	}
	writeJSON(w, http.StatusOK, out)
}
