package app_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm/internal/app"
)

// demoGames 是 /v1/info 裡示範身分調得動的款：示範身分能動（demo）、有跨局的積分（features 有 points）。
func demoGames(t *testing.T, info map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	games, _ := info["games"].([]any)
	for _, g := range games {
		m, _ := g.(map[string]any)
		if m["demo"] == true && slices.Contains(anyStrings(m["features"]), "points") {
			out = append(out, m)
		}
	}
	return out
}

// 擁有者給人看的示範流程（驗收 g-gm-demo-entry D12，lessons L-1314）：預備站把清單上每個遊戲服務都接上之後（百家樂、老虎機每一款、搶記憶體，
// 之後新增的服務也自動算進來），
// 示範身分照樣走得完「Mia 補發 5,000 → 成為申請 → 換老周核准」。走的是只在預備站出現的示範帳本：只記在後台、不連任何遊戲，
// 畫面的名稱與說明寫明是示範；接上的款示範身分照舊不能動，遊戲什麼都沒收到。
func TestStagingDemoFlowWithEveryGameConnected(t *testing.T) {
	t.Parallel()
	cfg, f := linkTo(t, "baccarat")
	for _, svc := range app.Services() {
		cfg.Ports[svc] = f.addr.Port() // 示範身分被拒之前不會連過去，同一個假監聽就夠
	}
	if len(cfg.Ports) < 3 {
		t.Fatalf("接上的服務 %v，要清單上每一個", cfg.Ports)
	}
	a, err := app.New(t.Context(), cfg, nil, clock{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := a.Handler()
	_, info := send(t, h, http.MethodGet, "/v1/info", "", nil)
	open := demoGames(t, info)
	if len(open) != 1 {
		t.Fatalf("預備站全部接上時示範身分調得動的款 %v，要恰好一款示範帳本（不然 Mia → 老周 的示範流程走不完）：%v", open, info["games"])
	}
	book := open[0]
	game, _ := book["id"].(string)
	name, _ := book["name"].(string)
	note, _ := book["note"].(string)
	if !strings.Contains(name, "示範") || !strings.Contains(note, "示範") || book["connected"] != false {
		t.Errorf("示範帳本 %v：名稱與說明要寫明示範、不連遊戲", book)
	}
	login := func(persona string) string {
		code, sess := send(t, h, http.MethodPost, "/v1/demo/sessions", "", map[string]string{"persona": persona})
		tok, _ := sess["token"].(string)
		if code != http.StatusCreated || tok == "" {
			t.Fatalf("示範 %s 登入 %d %v", persona, code, sess)
		}
		return tok
	}
	mia, zhou := login("operator"), login("approver")
	code, res := send(t, h, http.MethodPost, "/v1/adjust", mia, map[string]any{
		"id": "c0ffee00c0ffee10", "game": game, "player": "p-1024", "amount": 5000, "reason": "週末活動獎勵",
	})
	req, _ := res["request"].(string)
	if code != http.StatusOK || res["outcome"] != "pending" || req == "" {
		t.Fatalf("Mia 補發 5,000：%d %v，要成為申請", code, res)
	}
	code, res = send(t, h, http.MethodPost, "/v1/approve", zhou, map[string]any{"id": "c0ffee00c0ffee11", "request": req})
	if code != http.StatusOK || res["outcome"] != "done" {
		t.Fatalf("老周核准：%d %v，要生效", code, res)
	}
	code, pl := send(t, h, http.MethodGet, "/v1/players/"+game+"/p-1024", mia, nil)
	if code != http.StatusOK || pl["balance"] != 5000.0 {
		t.Errorf("核准後的餘額 %d %v，要 5000", code, pl)
	}
	if got := f.received(); len(got) != 0 {
		t.Errorf("示範流程走的是後台的示範帳本，遊戲卻收到 %v", got)
	}
}

// 示範帳本只在預備站：正式站本來每一款都記在後台、示範身分都能動，不多一列。預備站排在最後，不搶正式帳號的預設。
func TestDemoLedgerOnlyOnStaging(t *testing.T) {
	t.Parallel()
	ids := func(kv map[string]string) []string {
		_, info := send(t, build(t, kv).Handler(), http.MethodGet, "/v1/info", "", nil)
		games, _ := info["games"].([]any)
		out := make([]string, 0, len(games))
		for _, g := range games {
			m, _ := g.(map[string]any)
			id, _ := m["id"].(string)
			out = append(out, id)
		}
		return out
	}
	next, prod := ids(map[string]string{"MR_STAGE": "next", "MR_GM_MODE": "both"}), ids(map[string]string{"MR_STAGE": "prod", "MR_GM_MODE": "both"})
	if len(next) != len(prod)+1 || next[len(next)-1] != "demo-ledger" || !slices.Equal(next[:len(prod)], prod) {
		t.Errorf("預備站 %v、正式站 %v：預備站要在最後多一列 demo-ledger，其他照同樣的順序", next, prod)
	}
}
