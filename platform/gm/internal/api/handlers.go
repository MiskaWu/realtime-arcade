package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
)

const (
	maxBody         = 4 << 10 // 指令的本文上限；原因最多 500 位元組，4 KiB 綽綽有餘
	bodyReadTimeout = 5 * time.Second
	auditPage       = 50  // 稽核紀錄一頁的預設筆數
	auditPageMax    = 200 // 一頁最多幾筆
)

type infoBody struct {
	Env    Env        `json:"env"`
	SignIn bool       `json:"sign_in"` // 有沒有正式帳號的登入（POST /v1/sessions）
	Demo   bool       `json:"demo"`    // 這一份收不收示範身分（GET /v1/demo/personas）
	Games  []gameBody `json:"games"`
}

// info 是登入前就能看的：環境、有沒有正式帳號登入、有哪些遊戲（接上了沒有、示範身分能不能動）。不含任何玩家或帳號資料。
// 寫入每個環境都開（ADR-0005 決策 5），不另外回開關；收不收示範身分看這一份的模式（驗收 g-gm-split-modes SM5）。
func (a *API) info(w http.ResponseWriter, _ *http.Request, _ caller) {
	games := make([]gameBody, 0, len(a.cfg.Games))
	for _, g := range a.cfg.Games {
		games = append(games, gameBody(g))
	}
	writeJSON(w, http.StatusOK, infoBody{Env: a.cfg.Env, SignIn: len(a.accounts) > 0, Demo: a.cfg.Mode.Demo(), Games: games})
}

type personaBody struct {
	Persona string        `json:"persona"`
	ID      gm.OperatorID `json:"id"`
	Name    string        `json:"name"`
	Role    gm.Role       `json:"role"`
}

func (a *API) personas(w http.ResponseWriter, _ *http.Request, _ caller) {
	out := make([]personaBody, 0, len(personas))
	for _, p := range personas {
		out = append(out, personaBody{Persona: p.key, ID: p.id, Name: p.name, Role: p.role})
	}
	writeJSON(w, http.StatusOK, out)
}

type meBody struct {
	ID        gm.OperatorID `json:"id"`
	Name      string        `json:"name"`
	Roles     []gm.Role     `json:"roles"`
	Demo      bool          `json:"demo"`
	ExpiresAt time.Time     `json:"expires_at"`
	// LastSignIn 是正式帳號上一次登入的時間（稽核紀錄裡這一次之前的那一筆）；沒有紀錄、示範身分都不給。
	LastSignIn *time.Time `json:"last_sign_in,omitempty"`
	// SignInsFull 是這一次登入沒記進稽核紀錄（登入的紀錄到了上限，照樣放行）：LastSignIn 不是真的上一次，畫面要照實說。
	SignInsFull bool        `json:"sign_ins_full,omitempty"`
	Allowed     []gm.Action `json:"allowed"` // 這個帳號的角色能做的動作（照權限表）；畫面據此決定顯示什麼，服務照樣再檢查一次
	Limits      limitsBody  `json:"limits"`
}

type limitsBody struct {
	Threshold     int64 `json:"adjust_threshold"`
	Limit         int64 `json:"adjust_limit"`
	WindowSeconds int64 `json:"adjust_window_seconds"`
	TTLSeconds    int64 `json:"request_ttl_seconds"`
	// 查局紀錄的上限（ADR-0005 決策 11）：畫面照它限制日期與寫說明，服務照樣再擋一次。
	LookupRangeDays int64 `json:"lookup_range_days"`
	LookupAgeDays   int64 `json:"lookup_age_days"`
	LookupsPerHour  int64 `json:"lookups_per_hour"`
}

func (a *API) meOf(s session) meBody {
	allowed := []gm.Action{}
	for _, act := range gm.Actions() {
		if gm.Allowed(s.actor.Roles, act) {
			allowed = append(allowed, act)
		}
	}
	var last *time.Time
	if !s.lastSignIn.IsZero() {
		last = &s.lastSignIn
	}
	l := a.cfg.Limits
	return meBody{
		ID: s.actor.ID, Name: s.name, Roles: s.actor.Roles, Demo: s.actor.Demo, ExpiresAt: s.expires, LastSignIn: last, SignInsFull: s.signInsFull, Allowed: allowed,
		Limits: limitsBody{
			Threshold: l.Threshold, Limit: l.Limit, WindowSeconds: int64(l.Window / time.Second), TTLSeconds: int64(l.TTL / time.Second),
			LookupRangeDays: gm.MaxRangeDays, LookupAgeDays: gm.MaxAgeDays, LookupsPerHour: LookupsPerHour,
		},
	}
}

func (a *API) me(w http.ResponseWriter, _ *http.Request, c caller) {
	writeJSON(w, http.StatusOK, a.meOf(c.sess))
}

type sessionBody struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Me        meBody    `json:"me"`
}

// login 以一位示範人物登入，發一個只帶那個角色的短期權杖。
func (a *API) login(w http.ResponseWriter, r *http.Request, c caller) {
	if a.limitedSource(w, a.logins, c.ip) {
		return
	}
	var body struct {
		Persona string `json:"persona"`
	}
	if !a.decode(w, r, &body) {
		return
	}
	var p *persona
	for i := range personas {
		if personas[i].key == body.Persona {
			p = &personas[i]
		}
	}
	if p == nil {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	switch err := a.issue(w, session{actor: gm.Actor{ID: p.id, Roles: []gm.Role{p.role}, Demo: true}, name: p.name}); {
	case err == nil:
		a.log.InfoContext(r.Context(), "示範登入", "persona", p.key)
	case !errors.Is(err, errBusy): // 登入數到了上限只回 503，不記
		a.log.ErrorContext(r.Context(), "示範登入發不出權杖", "persona", p.key, "err", err)
	}
}

// issue 發一個 SessionTTL 的權杖給 sess 的身分，回 201 與權杖；
// 發不出來時寫好錯誤的回應（登入數到了上限是 503 busy，其他是 500）並回那個錯，日誌由呼叫的人記，才帶得上是誰。
func (a *API) issue(w http.ResponseWriter, sess session) error {
	now := a.cfg.Clock.Now()
	sess.expires = now.Add(SessionTTL)
	tok, err := a.sessions.issue(a.cfg.Rand, sess, now)
	switch {
	case errors.Is(err, errBusy):
		failRetry(w, http.StatusServiceUnavailable, "busy", true)
		return err
	case err != nil:
		fail(w, http.StatusInternalServerError, "internal")
		return err
	}
	writeJSON(w, http.StatusCreated, sessionBody{Token: tok, ExpiresAt: sess.expires, Me: a.meOf(sess)})
	return nil
}

func (a *API) logout(w http.ResponseWriter, _ *http.Request, c caller) {
	a.sessions.revoke(c.token)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) player(w http.ResponseWriter, r *http.Request, c caller) {
	var game *Game
	for i := range a.cfg.Games {
		if string(a.cfg.Games[i].ID) == r.PathValue("game") {
			game = &a.cfg.Games[i]
		}
	}
	p := gm.PlayerID(r.PathValue("player"))
	if game == nil || !gm.ValidID(string(p)) {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	v, err := a.cfg.Service.Player(r.Context(), c.sess.actor, game.ID, p)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	writeJSON(w, http.StatusOK, a.playerOf(v, *game))
}

func (a *API) requests(w http.ResponseWriter, r *http.Request, c caller) {
	rs, err := a.cfg.Service.Requests(r.Context(), c.sess.actor)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	out := make([]requestBody, 0, len(rs))
	for _, q := range rs {
		out = append(out, a.requestOf(q))
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": out})
}

// audit 從 after 之後列一頁稽核紀錄；next 是下一頁的 after。
func (a *API) audit(w http.ResponseWriter, r *http.Request, c caller) {
	q := r.URL.Query()
	after, limit := uint64(0), auditPage
	var err error
	if s := q.Get("after"); s != "" {
		after, err = strconv.ParseUint(s, 10, 64)
	}
	if s := q.Get("limit"); s != "" && err == nil {
		limit, err = strconv.Atoi(s)
	}
	if err != nil || limit < 1 || limit > auditPageMax {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	rs, err := a.cfg.Service.AuditLog(r.Context(), c.sess.actor, after, limit)
	if err != nil {
		a.readFailed(w, r, c, err)
		return
	}
	next := after
	if len(rs) > 0 {
		next = rs[len(rs)-1].Seq
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": a.recordsOf(rs), "next": next})
}

// readFailed 回讀取的錯誤代碼；讀取不寫稽核紀錄，被拒的讀取記在日誌。
func (a *API) readFailed(w http.ResponseWriter, r *http.Request, c caller, err error) {
	status, code := readStatus(err)
	a.log.WarnContext(r.Context(), "讀取失敗", "actor", string(c.sess.actor.ID), "path", r.URL.Path, "code", code, "err", err)
	fail(w, status, code)
}

// clientID 是呼叫端產生的指令編號：畫面每次送出前產生一個，重送用同一個。
var clientID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// commandID 把呼叫端的編號加上帳號當前綴：不同帳號的編號不會互撞，也試探不到別人用過哪些編號。
func commandID(c caller, id string) (gm.CommandID, bool) {
	if !clientID.MatchString(id) {
		return "", false
	}
	return gm.CommandID(string(c.sess.actor.ID) + ":" + id), true
}

func (a *API) adjust(w http.ResponseWriter, r *http.Request, c caller) {
	var body struct {
		ID     string      `json:"id"`
		Game   gm.GameID   `json:"game"`
		Player gm.PlayerID `json:"player"`
		Amount int64       `json:"amount"`
		Reason string      `json:"reason"`
	}
	if !a.decode(w, r, &body) {
		return
	}
	id, ok := commandID(c, body.ID)
	if !ok {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	a.do(w, r, c, gm.Adjust{ID: id, Game: body.Game, Player: body.Player, Amount: body.Amount, Reason: body.Reason})
}

type decideBody struct {
	ID      string       `json:"id"`
	Request gm.RequestID `json:"request"`
	Note    string       `json:"note"`
}

func (a *API) approve(w http.ResponseWriter, r *http.Request, c caller) {
	var body decideBody
	if !a.decode(w, r, &body) {
		return
	}
	if id, ok := commandID(c, body.ID); ok {
		a.do(w, r, c, gm.Approve{ID: id, Request: body.Request, Note: body.Note})
		return
	}
	fail(w, http.StatusBadRequest, "invalid")
}

func (a *API) reject(w http.ResponseWriter, r *http.Request, c caller) {
	var body decideBody
	if !a.decode(w, r, &body) {
		return
	}
	if id, ok := commandID(c, body.ID); ok {
		a.do(w, r, c, gm.Reject{ID: id, Request: body.Request, Note: body.Note})
		return
	}
	fail(w, http.StatusBadRequest, "invalid")
}

// retryHint 是錯誤回應要不要標出「用同一個編號重送」。
type retryHint int8

const (
	noHint    retryHint = iota
	retrySame           // 結果不明或意圖留著：用同一個編號重送會完成，不會做兩次
	noRetry             // 重送沒有用
)

// commandErrors 是沒有留下結果的指令錯誤；依序比對，不在表上的是結果不明（例如帳本逾時）。
var commandErrors = [...]struct {
	err    error
	status int
	code   string
	retry  retryHint
}{
	{gm.ErrInvalid, http.StatusBadRequest, "invalid", noHint},
	{gm.ErrKeyConflict, http.StatusConflict, "key_conflict", noHint},
	{gm.ErrNoIntent, http.StatusNotFound, "no_intent", noHint},
	{gm.ErrOwnIntent, http.StatusConflict, "own_intent", noHint},
	// 遊戲換了位子或重開過：結果不明，但重送不會自己好（標記是第一次的），要人查帳結案（ADR-0005 決策 12）
	{gm.ErrTargetChanged, http.StatusConflict, "target_changed", noRetry},
	{gm.ErrIntentHeld, http.StatusServiceUnavailable, "writes_disabled", retrySame},
	{gm.ErrWritesDisabled, http.StatusServiceUnavailable, "writes_disabled", noRetry},
	{gm.ErrCorrupt, http.StatusInternalServerError, "internal", noRetry},
	{gm.ErrStoreFull, http.StatusServiceUnavailable, "store_full", noRetry}, // 這一份稽核紀錄（或替身帳本）滿了：沒寫任何紀錄，重送沒有用
}

// do 送出一道指令。寫了稽核紀錄的結果（生效、成為申請、確定的拒絕）一律 200，拒絕的原因在 code；
// 其他錯誤沒有留下結果，照 commandErrors 回代碼，並寫日誌（審查 S-1：沒有稽核紀錄的拒絕也要查得到）。
func (a *API) do(w http.ResponseWriter, r *http.Request, c caller, cmd gm.Command) {
	res, err := a.cfg.Service.Do(r.Context(), c.sess.actor, cmd)
	a.reply(w, r, c, res, err)
}

// reply 把一道指令（或接手）的結果寫成回應，規則見 do。
func (a *API) reply(w http.ResponseWriter, r *http.Request, c caller, res gm.Result, err error) {
	if res.Outcome != "" {
		writeJSON(w, http.StatusOK, resultBody{
			Command: string(res.Command), Outcome: string(res.Outcome), Code: string(res.Code),
			Request: string(res.Request), Replay: res.Replay, Seq: res.Seq,
		})
		return
	}
	status, code, retry := http.StatusServiceUnavailable, "unavailable", retrySame
	for _, e := range commandErrors {
		if errors.Is(err, e.err) {
			status, code, retry = e.status, e.code, e.retry
			break
		}
	}
	a.log.WarnContext(r.Context(), "指令沒有留下結果", "actor", string(c.sess.actor.ID), "path", r.URL.Path, "code", code, "err", err)
	if retry == noHint {
		fail(w, status, code)
		return
	}
	failRetry(w, status, code, retry == retrySame)
}

// decode 讀 JSON 本文：上限 4 KiB、5 秒內讀完、不認得的欄位與多餘的內容一律拒絕。
func (a *API) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	_ = http.NewResponseController(w).SetReadDeadline(a.cfg.Clock.Now().Add(bodyReadTimeout)) // 測試的 ResponseRecorder 不支援，略過
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		fail(w, http.StatusRequestEntityTooLarge, "too_large")
		return false
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		fail(w, http.StatusBadRequest, "invalid")
		return false
	}
	return true
}
