package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// key 是測試用的金鑰：32 位元組、base64url 不補等號（43 字），和擁有者產生的格式相同。
func key(seed byte) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
}

func account(id gm.OperatorID, name string, role gm.Role, seed byte) api.Account {
	return api.Account{ID: id, Name: name, Roles: []gm.Role{role}, KeySHA256: sha256.Sum256([]byte(key(seed)))}
}

// 正式帳號：營運「阿明」、核准「小芳」、已停用的客服「離職」，以及設定了弱金鑰（不是 32 位元組亂數）的「弱」。
var accounts = []api.Account{
	account("ops-ming", "阿明", gm.RoleOperator, 1),
	account("ap-fang", "小芳", gm.RoleApprover, 2),
	func() api.Account { a := account("cs-gone", "離職", gm.RoleSupport, 3); a.Disabled = true; return a }(),
	func() api.Account {
		a := account("cs-weak", "弱", gm.RoleSupport, 4)
		a.KeySHA256 = sha256.Sum256([]byte("password")) // 合法的 base64url，只是解出來 6 位元組
		return a
	}(),
}

func withAccounts(c *api.Config) { c.Accounts = accounts }

// signIn 以正式帳號登入，回狀態碼與本文。
func (h *harness) signIn(id, k string) reply {
	h.t.Helper()
	return h.call(http.MethodPost, "/v1/sessions", "", map[string]string{"account": id, "key": k})
}

func (h *harness) mustSignIn(id, k string) string {
	h.t.Helper()
	r := h.signIn(id, k)
	tok, _ := r.body["token"].(string)
	if r.status != http.StatusCreated || tok == "" {
		h.t.Fatalf("以 %s 登入：%d %s", id, r.status, r.raw)
	}
	return tok
}

// 正式帳號用部署注入的金鑰換一個 30 分鐘的權杖（ADR-0005 決策 6）：身分不是示範，角色照帳號設定，名字照設定。
// 金鑰錯、帳號不存在、帳號停用、金鑰格式不對，一律 401 不分原因；本文不合規定 400。
func TestAccountSignIn(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, withAccounts)
	r := h.signIn("ops-ming", key(1))
	if r.status != http.StatusCreated {
		t.Fatalf("登入 %d %s", r.status, r.raw)
	}
	me, _ := r.body["me"].(map[string]any)
	if me["id"] != "ops-ming" || me["name"] != "阿明" || me["demo"] != false || fmt.Sprint(me["roles"]) != "[operator]" {
		t.Errorf("登入後的身分 %v", me)
	}
	tok, _ := r.body["token"].(string)
	if got := h.call(http.MethodGet, "/v1/me", tok, nil); got.status != http.StatusOK || got.body["demo"] != false {
		t.Errorf("/v1/me %d %v", got.status, got.body)
	}
	for name, c := range map[string][2]string{
		"金鑰錯":    {"ops-ming", key(2)},
		"別人的金鑰":  {"ap-fang", key(1)},
		"帳號不存在":  {"nobody", key(1)},
		"帳號停用":   {"cs-gone", key(3)},
		"金鑰格式不對": {"ops-ming", "short"},
		"弱金鑰":    {"cs-weak", "password"}, // 雜湊對得上也不收：金鑰一定要是 32 位元組亂數，設定裡放了弱金鑰的雜湊也登不進來
		"示範帳號":   {"demo-zhe", key(1)},
	} {
		if r := h.signIn(c[0], c[1]); r.status != http.StatusUnauthorized || r.body["code"] != "unauthorized" || r.body["token"] != nil {
			t.Errorf("%s：%d %v，要 401 unauthorized", name, r.status, r.body)
		}
	}
	for name, body := range map[string]any{
		"多一個欄位": map[string]string{"account": "ops-ming", "key": key(1), "role": "approver"},
		"不是物件":  `"ops-ming"`,
	} {
		if r := h.call(http.MethodPost, "/v1/sessions", "", body); r.status != http.StatusBadRequest {
			t.Errorf("%s：%d，要 400", name, r.status)
		}
	}
	if r := h.call(http.MethodGet, "/v1/info", "", nil); r.body["sign_in"] != true {
		t.Errorf("有正式帳號時 info 要標出能登入：%v", r.body)
	}
}

// 正式帳號的登入也限流（和示範登入同一個每個來源的額度）：金鑰再怎麼試也只有每分鐘那幾次。
func TestAccountSignInIsRateLimited(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, withAccounts)
	limited := false
	for range api.SessionsPerMinute + 1 {
		if r := h.signIn("ops-ming", key(9)); r.status == http.StatusTooManyRequests {
			limited = true
		}
	}
	if !limited {
		t.Errorf("連試 %d 次金鑰都沒被限流", api.SessionsPerMinute+1)
	}
}

// 正式帳號經 HTTP 調整與核准：稽核紀錄不是示範、帶設定裡的名字；接上真帳本的遊戲（Policy.NoDemo）正式帳號照常能動。
func TestAccountAdjustApproveOverHTTP(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, withAccounts)
	ops, ap := h.mustSignIn("ops-ming", key(1)), h.mustSignIn("ap-fang", key(2))
	r := h.call(http.MethodPost, "/v1/adjust", ops, map[string]any{"id": "c0ffee00c0ffee00", "game": "baccarat", "player": "p1", "amount": 5_000, "reason": "斷線補償"})
	if r.status != http.StatusOK || r.body["outcome"] != "pending" {
		t.Fatalf("調整 %d %v", r.status, r.body)
	}
	req, _ := r.body["request"].(string)
	if r := h.call(http.MethodPost, "/v1/approve", ap, map[string]any{"id": "c0ffee00c0ffee01", "request": req, "note": "看過工單"}); r.status != http.StatusOK || r.body["outcome"] != "done" {
		t.Fatalf("核准 %d %v", r.status, r.body)
	}
	a := h.call(http.MethodGet, "/v1/audit", ap, nil)
	list, _ := a.body["records"].([]any)
	if len(list) == 0 {
		t.Fatalf("稽核紀錄 %v", a.raw)
	}
	for _, x := range list {
		rec, _ := x.(map[string]any)
		if rec["demo"] == true {
			t.Errorf("正式帳號的紀錄被標成示範：%v", rec)
		}
		if rec["actor"] == "ops-ming" && rec["actor_name"] != "阿明" {
			t.Errorf("紀錄的名字 %v，要阿明", rec["actor_name"])
		}
	}
}

// 帳號設定在讀進來時就驗：同一個帳號兩次、同一把金鑰兩個帳號、示範前綴、角色衝突、沒有角色、沒有名字都拒絕；
// 正式環境不收正式帳號（登入方式另開 ADR，ADR-0005 決策 6）。
func TestAccountsAreChecked(t *testing.T) {
	t.Parallel()
	dup := accounts[0]
	dup.Name, dup.KeySHA256 = "另一個", sha256.Sum256([]byte(key(9))) // 金鑰不同，只有帳號重複
	sameKey := account("ops-other", "另一個", gm.RoleOperator, 1)
	conflict := account("ops-both", "兩者", gm.RoleOperator, 5)
	conflict.Roles = []gm.Role{gm.RoleOperator, gm.RoleApprover}
	for name, c := range map[string]struct {
		env  api.Env
		list []api.Account
	}{
		"同一個帳號兩次":   {api.EnvNext, []api.Account{accounts[0], dup}},
		"兩個帳號同一把金鑰": {api.EnvNext, []api.Account{accounts[0], sameKey}},
		"示範前綴":      {api.EnvNext, []api.Account{account("demo-ops", "冒充", gm.RoleOperator, 6)}},
		"帳號格式不對":    {api.EnvNext, []api.Account{account("ops ming", "阿明", gm.RoleOperator, 6)}},
		"角色衝突":      {api.EnvNext, []api.Account{conflict}},
		"沒有角色":      {api.EnvNext, []api.Account{{ID: "ops-none", Name: "無", KeySHA256: sha256.Sum256([]byte(key(7)))}}},
		"沒有名字":      {api.EnvNext, []api.Account{account("ops-noname", "", gm.RoleOperator, 8)}},
		"名字有控制字元":   {api.EnvNext, []api.Account{account("ops-ctl", "阿\n明", gm.RoleOperator, 8)}},
		"正式環境":      {api.EnvProd, accounts[:1]},
	} {
		cfg := api.Config{
			Service: stubService{}, Env: c.env, Clock: &clock{}, Accounts: c.list,
			Games: []api.Game{{ID: baccarat, Name: "百家樂"}},
		}
		if _, err := api.New(cfg); !errors.Is(err, api.ErrConfig) {
			t.Errorf("%s：%v，要 ErrConfig", name, err)
		}
	}
}

// stubService 只用來建 API 檢查設定，不會被呼叫。
type stubService struct{ api.Service }

// failOnce 讓帳本第一次記帳回不明的錯（例如逾時），之後照常。
type failOnce struct {
	gm.Ledger
	mu   sync.Mutex
	done bool
}

func (l *failOnce) Post(ctx context.Context, tx gm.Tx) error {
	l.mu.Lock()
	first := !l.done
	l.done = true
	l.mu.Unlock()
	if first {
		return errors.New("帳本逾時")
	}
	return l.Ledger.Post(ctx, tx)
}

// 停用的帳號什麼指令都送不進來，連重送自己懸著的意圖也不行（P-24 的修法：擋在登入層）。停用要改帳號設定、重新部署：
// 新的服務程式讀到停用，登入就失敗；登入都存在記憶體，重新部署之後舊的權杖全部失效。懸著的意圖由核准人接手完成（決策 10）；帳號還能用的時候不給接手，讓做決定的人自己重送。
func TestDisabledAccountIsTakenOver(t *testing.T) {
	t.Parallel()
	c := &clock{now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	book := &failOnce{Ledger: memstore.NewLedger()}
	if err := book.Ledger.(*memstore.Ledger).Grant(t.Context(), "p1", 100); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	audit := memstore.NewAudit()
	svc, err := gm.New(policy(true), gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{baccarat: book, slots: memstore.NewLedger()}, Audit: audit, DemoAudit: memstore.NewAudit(), Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	build := func(list []api.Account) *harness {
		a, err := api.New(api.Config{
			Service: svc, Games: []api.Game{{ID: baccarat, Name: "百家樂", Connected: true}, {ID: slots, Name: "老虎機"}},
			Env: api.EnvNext, Clock: c, Accounts: list, Log: slog.New(slog.NewTextHandler(&log, nil)),
			Limits: api.Limits{Threshold: 1_000, Limit: 100_000, Window: time.Hour, TTL: time.Hour},
		})
		if err != nil {
			t.Fatal(err)
		}
		return &harness{t: t, api: a, clock: c}
	}
	before := build(accounts)
	ops := before.mustSignIn("ops-ming", key(1))
	adjust := map[string]any{"id": "c0ffee00c0ffee00", "game": "baccarat", "player": "p1", "amount": 300, "reason": "斷線補償"}
	if r := before.call(http.MethodPost, "/v1/adjust", ops, adjust); r.status != http.StatusServiceUnavailable || r.body["retry_same_id"] != true {
		t.Fatalf("帳本逾時：%d %v，要 503、用同一個編號重送", r.status, r.body)
	}

	takeOver := map[string]any{"command": "ops-ming:c0ffee00c0ffee00"}
	ap := before.mustSignIn("ap-fang", key(2))
	if d := before.call(http.MethodGet, "/v1/audit/dangling", ap, nil); !strings.Contains(d.raw, `"stuck":false`) {
		t.Errorf("帳號還能用，不算卡住：%s", d.raw)
	}
	wantStatus(t, before.call(http.MethodPost, "/v1/takeover", ap, takeOver), http.StatusConflict, "account_active")
	wantStatus(t, before.call(http.MethodPost, "/v1/takeover", ops, takeOver), http.StatusForbidden, "forbidden")
	// 被擋的接手不寫稽核紀錄（編號是原本那道指令的），日誌要查得到誰、哪一道、為什麼
	for code, who := range map[string]string{"account_active": "ap-fang", "forbidden": "ops-ming"} {
		if !hasLine(log.String(), "code="+code, "actor="+who, "command=ops-ming:c0ffee00c0ffee00") {
			t.Errorf("接手被擋（%s）要記一行日誌，帶帳號、指令編號與原因：\n%s", code, log.String())
		}
	}

	disabled := append([]api.Account{}, accounts...)
	disabled[0].Disabled = true
	after := build(disabled) // 改設定、重新部署
	if r := after.signIn("ops-ming", key(1)); r.status != http.StatusUnauthorized {
		t.Fatalf("停用之後登入 %d，要 401", r.status)
	}
	if r := after.call(http.MethodPost, "/v1/adjust", ops, adjust); r.status != http.StatusUnauthorized {
		t.Fatalf("停用之前的權杖在重新部署後 %d，要 401", r.status)
	}
	if v, _ := book.Balance(t.Context(), mustWallet(t, "p1")); v != 100 {
		t.Errorf("停用的帳號沒能重送，餘額 %d，要 100", v)
	}
	ap = after.mustSignIn("ap-fang", key(2))
	if d := after.call(http.MethodGet, "/v1/audit/dangling", ap, nil); !strings.Contains(d.raw, `"ops-ming"`) || !strings.Contains(d.raw, `"stuck":true`) {
		t.Errorf("核准人要看得到停用帳號懸著的意圖：%s", d.raw)
	}
	wantStatus(t, after.call(http.MethodPost, "/v1/takeover", ap, map[string]any{"command": "ops-ming:0000000000000000"}), http.StatusNotFound, "no_intent")
	for _, replay := range []bool{false, true} { // 再按一次回同一個結果，不再碰帳本：遊戲這時連不上也一樣
		if replay {
			book.mu.Lock()
			book.done = false // 下一次記帳會失敗
			book.mu.Unlock()
		}
		if r := after.call(http.MethodPost, "/v1/takeover", ap, takeOver); r.status != http.StatusOK || r.body["outcome"] != "done" || r.body["replay"] != replay {
			t.Fatalf("接手：%d %v，要生效、replay 是 %t", r.status, r.body, replay)
		}
	}
	if v, _ := book.Balance(t.Context(), mustWallet(t, "p1")); v != 400 {
		t.Errorf("接手之後餘額 %d，要 400", v)
	}
	if p := after.call(http.MethodGet, "/v1/players/baccarat/p1", ap, nil); !strings.Contains(p.raw, `"by_name":"阿明"`) || !strings.Contains(p.raw, `"taken_by_name":"小芳"`) {
		t.Errorf("調整明細要寫誰提出、誰接手：%s", p.raw)
	}
	if d := after.call(http.MethodGet, "/v1/audit/dangling", ap, nil); strings.Contains(d.raw, "ops-ming") {
		t.Errorf("接手之後不該還懸著：%s", d.raw)
	}
}

// 驗收 g-gm-takeover TO11：懸著的核准自帶它核准的那筆申請的內容與提出的人，卡片只讀這一份（lessons L-1320）。
func TestDanglingShowsWhatItApplies(t *testing.T) {
	t.Parallel()
	c := &clock{now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	book := &failOnce{Ledger: memstore.NewLedger()}
	svc, err := gm.New(policy(true), gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{baccarat: book, slots: memstore.NewLedger()}, Audit: memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	a, err := api.New(api.Config{
		Service: svc, Games: []api.Game{{ID: baccarat, Name: "百家樂", Connected: true}, {ID: slots, Name: "老虎機"}},
		Env: api.EnvNext, Clock: c, Accounts: accounts, Log: slog.New(slog.DiscardHandler),
		Limits: api.Limits{Threshold: 1_000, Limit: 100_000, Window: time.Hour, TTL: time.Hour},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, api: a, clock: c}
	ops := h.mustSignIn("ops-ming", key(1))
	asked := h.call(http.MethodPost, "/v1/adjust", ops, map[string]any{"id": "c0ffee00c0ffee00", "game": "baccarat", "player": "p1", "amount": 5000, "reason": "活動獎勵"})
	req, _ := asked.body["request"].(string)
	if req == "" {
		t.Fatalf("提出申請：%d %v", asked.status, asked.body)
	}
	ap := h.mustSignIn("ap-fang", key(2))
	if r := h.call(http.MethodPost, "/v1/approve", ap, map[string]any{"id": "c0ffee00c0ffee01", "request": req, "note": "看過工單"}); r.status != http.StatusServiceUnavailable {
		t.Fatalf("帳本逾時：%d %v，要 503", r.status, r.body)
	}
	d := h.call(http.MethodGet, "/v1/audit/dangling", ap, nil)
	var body struct {
		Records []struct {
			Request string         `json:"request"`
			Reason  string         `json:"reason"`
			Applies map[string]any `json:"applies"`
		} `json:"records"`
	}
	if err := json.Unmarshal([]byte(d.raw), &body); err != nil || len(body.Records) != 1 {
		t.Fatalf("懸著的意圖：%v %s", err, d.raw)
	}
	rec := body.Records[0]
	want := map[string]any{"game": "baccarat", "player": "p1", "amount": float64(5000), "reason": "活動獎勵", "requester": "ops-ming", "requester_name": "阿明"}
	if rec.Request != req || rec.Reason != "看過工單" || !maps.Equal(rec.Applies, want) {
		t.Errorf("懸著的核准 %+v，要帶申請 %s 的內容 %v；紀錄本身的原因照舊是核准的備註", rec, req, want)
	}
}

// movingBook 是分位子的遊戲帳本的替身：Pin 回現在的位子標記，交易帶的標記不同就回換了位子。
// restartTo 有值時，取完標記之後遊戲馬上重開成那個標記；fail 大於 0 時 Post 回逾時、不記帳。
type movingBook struct {
	*memstore.Ledger

	mu        sync.Mutex
	at        string
	restartTo string
	fail      int
}

func (b *movingBook) Pin(context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	pin := b.at
	if b.restartTo != "" {
		b.at, b.restartTo = b.restartTo, ""
	}
	return pin, nil
}

func (b *movingBook) Post(ctx context.Context, tx gm.Tx) error {
	b.mu.Lock()
	at, fail := b.at, b.fail
	if fail > 0 {
		b.fail--
	}
	b.mu.Unlock()
	switch {
	case tx.Pin != at:
		return gm.ErrLedgerTargetChanged
	case fail > 0:
		return errors.New("逾時")
	}
	return b.Ledger.Post(ctx, tx)
}

// 驗收 g-gm-closeout CO1、CO5、CO6：遊戲重開過，重送回 409 target_changed、不標重送；懸著的意圖標 moved，
// 核准人查帳結案寫下結果。只有核准角色能結，原帳號還能用、遊戲也沒換位子的不給結（他自己重送就會完成）；
// 被擋的結案記日誌；結果紀錄的備註在稽核紀錄裡看得到。
func TestCloseOutOverAPI(t *testing.T) {
	t.Parallel()
	c := &clock{now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	book := &movingBook{Ledger: memstore.NewLedger(), at: "a/1"}
	if err := book.Grant(t.Context(), "p1", 1_000); err != nil {
		t.Fatal(err)
	}
	svc, err := gm.New(policy(true), gm.Deps{Ledgers: map[gm.GameID]gm.Ledger{baccarat: book, slots: memstore.NewLedger()}, Audit: memstore.NewAudit(), DemoAudit: memstore.NewAudit(), Clock: c})
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	a, err := api.New(api.Config{
		Service: svc, Games: []api.Game{{ID: baccarat, Name: "百家樂", Connected: true}, {ID: slots, Name: "老虎機"}},
		Env: api.EnvNext, Clock: c, Accounts: accounts, Log: slog.New(slog.NewTextHandler(&log, nil)),
		Limits: api.Limits{Threshold: 1_000, Limit: 100_000, Window: time.Hour, TTL: time.Hour},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, api: a, clock: c}
	ops, ap := h.mustSignIn("ops-ming", key(1)), h.mustSignIn("ap-fang", key(2))
	adjust := func(id string) map[string]any {
		return map[string]any{"id": id, "game": "baccarat", "player": "p1", "amount": 300, "reason": "斷線補償"}
	}

	book.mu.Lock()
	book.fail = 1
	book.mu.Unlock()
	if r := h.call(http.MethodPost, "/v1/adjust", ops, adjust("c0ffee00c0ffee01")); r.status != http.StatusServiceUnavailable || r.body["retry_same_id"] != true {
		t.Fatalf("逾時：%d %v，要 503、用同一個編號重送", r.status, r.body)
	}
	closeOut := func(cmd, found, note string) map[string]any {
		return map[string]any{"command": "ops-ming:" + cmd, "found": found, "note": note}
	}
	wantStatus(t, h.call(http.MethodPost, "/v1/closeout", ap, closeOut("c0ffee00c0ffee01", "applied", "查過")), http.StatusConflict, "account_active")

	book.mu.Lock()
	book.restartTo = "a/2"
	book.mu.Unlock()
	for range 2 { // 重送也一樣：不標重送
		if r := h.call(http.MethodPost, "/v1/adjust", ops, adjust("c0ffee00c0ffee02")); r.status != http.StatusConflict || r.body["code"] != "target_changed" || r.body["retry_same_id"] != false {
			t.Fatalf("換了位子：%d %v，要 409 target_changed、不標重送", r.status, r.body)
		}
	}
	d := h.call(http.MethodGet, "/v1/audit/dangling", ap, nil)
	if !strings.Contains(d.raw, `"command":"ops-ming:c0ffee00c0ffee02"`) || strings.Count(d.raw, `"moved":true`) != 2 {
		t.Errorf("兩筆都要標 moved（重開之前逾時的那一筆也帶舊的標記，一樣完成不了）：%s", d.raw)
	}
	if !strings.Contains(d.raw, `"effect":"gm/ops-ming:c0ffee00c0ffee02"`) {
		t.Errorf("要帶到遊戲那邊查的交易鍵：%s", d.raw)
	}

	wantStatus(t, h.call(http.MethodPost, "/v1/closeout", ops, closeOut("c0ffee00c0ffee02", "not_applied", "查過")), http.StatusForbidden, "forbidden")
	for name, body := range map[string]map[string]any{
		"沒有查到的結果": {"command": "ops-ming:c0ffee00c0ffee02", "note": "查過"},
		"沒有備註":    {"command": "ops-ming:c0ffee00c0ffee02", "found": "applied"},
		"結果不認得":   closeOut("c0ffee00c0ffee02", "maybe", "查過"),
	} {
		if r := h.call(http.MethodPost, "/v1/closeout", ap, body); r.status != http.StatusBadRequest {
			t.Errorf("%s：%d %s，要 400", name, r.status, r.raw)
		}
	}
	note := "查了百家樂的帳，沒有 gm/ops-ming:c0ffee00c0ffee02"
	if r := h.call(http.MethodPost, "/v1/closeout", ap, closeOut("c0ffee00c0ffee02", "not_applied", note)); r.status != http.StatusOK || r.body["outcome"] != "refused" || r.body["code"] != "not_applied" {
		t.Fatalf("結案：%d %v，要被拒、not_applied", r.status, r.body)
	}
	for code, who := range map[string]string{"account_active": "ap-fang", "forbidden": "ops-ming"} {
		if !hasLine(log.String(), "code="+code, "actor="+who, "path=/v1/closeout") {
			t.Errorf("結案被擋（%s）要記一行日誌：\n%s", code, log.String())
		}
	}
	if d := h.call(http.MethodGet, "/v1/audit/dangling", ap, nil); strings.Contains(d.raw, "c0ffee00c0ffee02") {
		t.Errorf("結案之後不該還懸著：%s", d.raw)
	}
	if l := h.call(http.MethodGet, "/v1/audit", ap, nil); !strings.Contains(l.raw, `"note":"`+note+`"`) {
		t.Errorf("稽核紀錄要看得到結案的備註：%s", l.raw)
	}
}

// 驗收 g-gm-takeover TO5：停用的、從設定拿掉的帳號留下的意圖才給接手；還能用的與示範身分不給（示範身分不會停用，
// 用同一個編號重送就會完成）。
func TestWhoIsGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, func(c *api.Config) { c.Accounts = accounts })
	for name, c := range map[string]struct {
		rec  gm.Record
		want bool
	}{
		"還能用":   {gm.Record{Actor: "ops-ming"}, false},
		"停用":    {gm.Record{Actor: "cs-gone"}, true},
		"從設定拿掉": {gm.Record{Actor: "ops-left"}, true},
		"示範身分":  {gm.Record{Actor: "demo-zhe", Demo: true}, false},
	} {
		if got := h.api.Gone(c.rec); got != c.want {
			t.Errorf("%s：算停用 %t，要 %t", name, got, c.want)
		}
	}
}

func mustWallet(t *testing.T, p gm.PlayerID) gm.Account {
	t.Helper()
	a, err := gm.PlayerAccount(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// hasLine 回答日誌裡有沒有一行同時含有每一段文字。
func hasLine(log string, parts ...string) bool {
	for l := range strings.Lines(log) {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(l, p)
		}
		if all {
			return true
		}
	}
	return false
}
