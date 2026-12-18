package app_test

import (
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// 審查 #308 (1)、驗收 ML3：搶記憶體一律沒有積分；給了 MR_GM_MEMORY_RUSH_PORT 就自動進 NoDemo（從清單與埠推導，不手列），沒給就不在。
func TestMemoryRushPortImpliesNoDemo(t *testing.T) {
	t.Parallel()
	base := map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both", "MR_PROJECT": "arcade-next", "MR_EDGE_NET": "172.30.0.0/24"}
	with := maps.Clone(base)
	with["MR_GM_MEMORY_RUSH_PORT"] = "9300"
	for name, c := range map[string]struct {
		kv     map[string]string
		noDemo bool
	}{"給了埠": {with, true}, "沒給埠": {base, false}} {
		cfg, err := app.Load(env(c.kv))
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		p := app.Policy(cfg)
		if got := slices.Contains(p.NoDemo, "memory-rush"); got != c.noDemo {
			t.Errorf("%s：NoDemo %v，要含搶記憶體 = %v", name, p.NoDemo, c.noDemo)
		}
		if !slices.Equal(p.NoPoints, []gm.GameID{"memory-rush"}) {
			t.Errorf("%s：NoPoints %v，要只有搶記憶體", name, p.NoPoints)
		}
	}
	if _, err := app.Load(env(map[string]string{"MR_STAGE": "prod", "MR_GM_MEMORY_RUSH_PORT": "9300"})); err == nil {
		t.Error("正式環境給了搶記憶體的埠，要起不來（ADR-0005 決策 5）")
	}
}

// 審查 #308 (1)：從 HTTP 層用示範客服、示範營運查接上的搶記憶體：回 403 demo_game，遊戲沒被呼叫（先拒再問）。
func TestStagingDemoCannotLookUpMemoryRush(t *testing.T) {
	t.Parallel()
	cfg, f := linkTo(t, "memory-rush")
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	rush := infoGame(t, h, "memory-rush")
	if rush["connected"] != true || rush["demo"] != false || !slices.Equal(anyStrings(rush["features"]), []string{"matches"}) || rush["note"] == "" {
		t.Fatalf("/v1/info 的搶記憶體 %v：要接上、示範身分不能動、只有局紀錄、帶說明", rush)
	}
	for _, persona := range []string{"support", "operator"} {
		code, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": persona})
		tok, _ := sess["token"].(string)
		if code != http.StatusCreated || tok == "" {
			t.Fatalf("以 %s 登入 %d %v", persona, code, sess)
		}
		if code, res := send(t, h, http.MethodPost, "/v1/matches", tok, map[string]any{"game": "memory-rush", "player": player, "reason": "客訴"}); code != http.StatusForbidden || res["code"] != "demo_game" {
			t.Errorf("示範%s查清單 %d %v，要 403 demo_game", persona, code, res)
		}
		if code, res := send(t, h, http.MethodPost, "/v1/match", tok, map[string]any{"game": "memory-rush", "player": player, "reason": "客訴", "match": rushMatch}); code != http.StatusForbidden || res["code"] != "demo_game" {
			t.Errorf("示範%s查明細 %d %v，要 403 demo_game", persona, code, res)
		}
	}
	if got := f.hit(); len(got) != 0 {
		t.Errorf("示範身分被拒，搶記憶體卻收到 %v", got)
	}
}

// 驗收 ML3、ML4、ML8：正式帳號經 svclink 查到搶記憶體的局紀錄（照 <專案>-memory-rush-a、-b 找、身分 memory-rush.<專案>.internal）；
// 調整搶記憶體回 not_adjustable 且遊戲沒收到；查玩家只回「沒有積分」，不問遊戲的帳本。
func TestStagingAccountLooksUpMemoryRush(t *testing.T) {
	t.Parallel()
	cfg, f := linkTo(t, "memory-rush")
	cfg.Accounts = writeAccounts(t, accountsYAML())
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	code, sess := send(t, h, http.MethodPost, "/v1/sessions", "", map[string]string{"account": "ops-ming", "key": opsKey})
	tok, _ := sess["token"].(string)
	if code != http.StatusCreated || tok == "" {
		t.Fatalf("登入 %d %v", code, sess)
	}
	code, page := send(t, h, http.MethodPost, "/v1/matches", tok, map[string]any{"game": "memory-rush", "player": player, "reason": "客訴 #12"})
	rows, _ := page["matches"].([]any)
	if code != http.StatusOK || len(rows) != 1 {
		t.Fatalf("查清單 %d %v", code, page)
	}
	code, one := send(t, h, http.MethodPost, "/v1/match", tok, map[string]any{"game": "memory-rush", "player": player, "reason": "客訴 #12", "match": rushMatch})
	if code != http.StatusOK || one["match"] != rushMatch {
		t.Fatalf("查明細 %d %v", code, one)
	}
	if got := f.hit(); !slices.Equal(got, []string{gamelink.MatchesPath, gamelink.MatchesPath + "/" + rushMatch}) {
		t.Errorf("搶記憶體收到 %v，要清單與明細各一次", got)
	}
	f.mu.Lock()
	asked := slices.Clone(f.asked)
	f.mu.Unlock()
	if !slices.Contains(asked, "arcade-next-memory-rush-a") {
		t.Errorf("位子別名問了 %v，要有 arcade-next-memory-rush-a", asked)
	}
	code, res := send(t, h, http.MethodPost, "/v1/adjust", tok, map[string]any{
		"id": "c0ffee00c0ffee00", "game": "memory-rush", "player": player, "amount": 500, "reason": "斷線補償",
	})
	if code != http.StatusOK || res["outcome"] != "refused" || res["code"] != "not_adjustable" {
		t.Errorf("調整搶記憶體 %d %v，要被拒、代碼 not_adjustable", code, res)
	}
	code, pl := send(t, h, http.MethodGet, "/v1/players/memory-rush/"+player, tok, nil)
	if code != http.StatusOK || pl["points"] != false {
		t.Errorf("查搶記憶體的玩家 %d %v，要 200、沒有積分", code, pl)
	}
	if got := f.hit(); len(got) != 2 || len(f.received()) != 0 {
		t.Errorf("調整與查玩家都不該問遊戲：收到 %v、調整 %v", got, f.received())
	}
	code, audit := send(t, h, http.MethodGet, "/v1/audit", tok, nil)
	recs, _ := audit["records"].([]any)
	var lookups []map[string]any
	for _, r := range recs {
		if m, _ := r.(map[string]any); m["action"] == "match.view" {
			lookups = append(lookups, m)
		}
	}
	if code != http.StatusOK || len(lookups) != 2 || lookups[1]["match"] != rushMatch || lookups[0]["reason"] != "客訴 #12" {
		t.Errorf("稽核紀錄 %d：查詢 %v，要兩筆、帶原因與局號", code, lookups)
	}
}

func infoGame(t *testing.T, h http.Handler, id string) map[string]any {
	t.Helper()
	_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
	games, _ := info["games"].([]any)
	for _, g := range games {
		if m, _ := g.(map[string]any); m["id"] == id {
			return m
		}
	}
	t.Fatalf("/v1/info 沒有 %s：%v", id, info)
	return nil
}

func anyStrings(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
