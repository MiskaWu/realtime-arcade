package api_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/api"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

// badAudit 是寫不進去的稽核紀錄。
type badAudit struct {
	gm.Audit
	err error
}

func (a badAudit) Append(context.Context, gm.Record) (gm.Record, error) { return gm.Record{}, a.err }

// withAudit 換掉正式帳號的稽核紀錄，日誌寫進 log。
func withAudit(t *testing.T, a gm.Audit, log *bytes.Buffer) func(*api.Config) {
	t.Helper()
	return func(c *api.Config) {
		svc, err := gm.New(policy(true), gm.Deps{
			Ledgers: map[gm.GameID]gm.Ledger{baccarat: memstore.NewLedger(), slots: memstore.NewLedger()},
			Audit:   a, DemoAudit: memstore.NewAudit(), Clock: c.Clock,
		})
		if err != nil {
			t.Fatal(err)
		}
		c.Service, c.Log = svc, slog.New(slog.NewTextHandler(log, nil))
	}
}

// 正式帳號登入寫進稽核紀錄，回應與 /v1/me 帶上一次登入的時間；第一次登入與示範身分都沒有這一欄。
func TestSignInShowsLastTime(t *testing.T) {
	t.Parallel()
	h := newHarness(t, api.EnvNext, withAccounts)
	lastOf := func(r reply) any {
		t.Helper()
		wantStatus(t, r, http.StatusCreated, "")
		me, _ := r.body["me"].(map[string]any)
		if v, ok := me["sign_ins_full"]; ok {
			t.Errorf("登入紀錄沒滿卻帶了 sign_ins_full %v", v)
		}
		return me["last_sign_in"]
	}
	first := h.clock.Now()
	if v := lastOf(h.signIn("ap-fang", key(2))); v != nil {
		t.Errorf("第一次登入帶了 last_sign_in %v", v)
	}
	h.clock.advance(time.Hour)
	if v := lastOf(h.signIn("ops-ming", key(1))); v != nil {
		t.Errorf("另一個帳號的第一次登入帶了 last_sign_in %v", v)
	}
	r := h.signIn("ap-fang", key(2))
	want := first.UTC().Format(time.RFC3339Nano)
	if v := lastOf(r); v != want {
		t.Errorf("第二次登入的 last_sign_in 是 %v，要 %s", v, want)
	}
	tok, _ := r.body["token"].(string)
	if me := h.call(http.MethodGet, "/v1/me", tok, nil); me.body["last_sign_in"] != want {
		t.Errorf("/v1/me 的 last_sign_in 是 %v，要 %s（重新整理之後照樣看得到）", me.body["last_sign_in"], want)
	}
	log := h.call(http.MethodGet, "/v1/audit", tok, nil)
	recs, _ := log.body["records"].([]any)
	if len(recs) != 3 {
		t.Fatalf("稽核紀錄 %d 筆，要 3 次登入：%s", len(recs), log.raw)
	}
	if rec, _ := recs[1].(map[string]any); rec["action"] != "account.signin" || rec["actor_name"] != "阿明" || rec["outcome"] != "done" {
		t.Errorf("登入的紀錄 %v", rec)
	}
	for range 2 {
		demo := h.call(http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": "approver"})
		if v := lastOf(demo); v != nil {
			t.Errorf("示範身分帶了 last_sign_in %v", v)
		}
	}
	if n := len(listAll(t, h.demoAudit)); n != 0 {
		t.Errorf("示範登入留下 %d 筆紀錄，要 0", n)
	}
	if r := h.signIn("ap-fang", key(1)); r.status != http.StatusUnauthorized {
		t.Fatalf("金鑰錯 %d", r.status)
	}
	if again := h.call(http.MethodGet, "/v1/audit", tok, nil); len(again.body["records"].([]any)) != 3 { //nolint:forcetypeassert // 上面驗過是清單
		t.Errorf("登入失敗寫進了稽核紀錄：%s", again.raw)
	}
}

func listAll(t *testing.T, a gm.Audit) []gm.Record {
	t.Helper()
	rs, err := a.List(t.Context(), gm.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// 登入寫不進稽核紀錄就不登入；只有登入的紀錄到了上限時照常登入（不然誰都進不來看），回應帶 sign_ins_full（上次登入不準）。
// 兩種都記一行 Error。
func TestSignInWhenAuditFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err    error
		status int
	}{
		"磁碟寫不進去": {errors.New("磁碟滿了"), http.StatusServiceUnavailable},
		"紀錄壞了":   {gm.ErrCorrupt, http.StatusServiceUnavailable},
		"到了筆數上限": {gm.ErrStoreFull, http.StatusCreated},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			h := newHarness(t, api.EnvNext, withAccounts, withAudit(t, badAudit{memstore.NewAudit(), c.err}, &log))
			r := h.signIn("ops-ming", key(1))
			if r.status != c.status || (r.body["token"] != nil) != (c.status == http.StatusCreated) {
				t.Errorf("登入 %d %s，要 %d", r.status, r.raw, c.status)
			}
			if c.status == http.StatusCreated { // 照樣登入，但上次登入不準：回應與 /v1/me 都要說
				me, _ := r.body["me"].(map[string]any)
				tok, _ := r.body["token"].(string)
				if again := h.call(http.MethodGet, "/v1/me", tok, nil); me["sign_ins_full"] != true || again.body["sign_ins_full"] != true {
					t.Errorf("登入紀錄滿了，登入回應 %v、/v1/me %s 要帶 sign_ins_full", me, again.raw)
				}
			}
			if !strings.Contains(log.String(), "level=ERROR") {
				t.Errorf("沒有記 Error：%s", log.String())
			}
		})
	}
}

// brokenRand 是讀不出亂數的來源。
type brokenRand struct{}

func (brokenRand) Read([]byte) (int, error) { return 0, errors.New("讀不到亂數") }

// 登入已經記進稽核紀錄、卻發不出權杖時記一行日誌，帶帳號與原因：紀錄上有一次登入，日誌要說得出它為什麼沒進來。
func TestSignInLogsWhenNoToken(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		mutate func(*api.Config)
		before func(*harness)
		status int
		reason string
		level  string
	}{
		"產生權杖失敗":  {func(c *api.Config) { c.Rand = brokenRand{} }, func(*harness) {}, http.StatusInternalServerError, "讀不到亂數", "ERROR"},
		"登入數到了上限": {func(*api.Config) {}, func(h *harness) { h.api.FillSessions(h.clock.Now()) }, http.StatusServiceUnavailable, "同時登入的人太多", "WARN"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			audit := memstore.NewAudit()
			h := newHarness(t, api.EnvNext, withAccounts, withAudit(t, audit, &log), c.mutate)
			c.before(h)
			if r := h.signIn("ops-ming", key(1)); r.status != c.status || r.body["token"] != nil {
				t.Fatalf("登入 %d %s，要 %d", r.status, r.raw, c.status)
			}
			if n := len(listAll(t, audit)); n != 1 {
				t.Fatalf("稽核紀錄 %d 筆，要 1 筆登入", n)
			}
			var lines []string
			for l := range strings.Lines(log.String()) {
				if strings.Contains(l, "發不出權杖") {
					lines = append(lines, l)
				}
			}
			if len(lines) != 1 || !strings.Contains(lines[0], "level="+c.level) || !strings.Contains(lines[0], "account=ops-ming") || !strings.Contains(lines[0], c.reason) {
				t.Errorf("要一行 %s、帶帳號與原因（%s）的日誌：\n%s", c.level, c.reason, log.String())
			}
			if strings.Contains(log.String(), "msg=正式帳號登入 ") {
				t.Errorf("發不出權杖還記了登入成功：\n%s", log.String())
			}
		})
	}
}
