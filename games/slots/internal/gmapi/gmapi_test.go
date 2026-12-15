package gmapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// examplesFile 是 GM 與遊戲共用的格式樣例（platform/gm/testdata）：GM 的轉接器測試拿它當假遊戲，這裡拿它驗真的處理程式。
const examplesFile = "../../../../platform/gm/testdata/gamelink_examples.json"

type examples struct {
	About string `json:"about"`
	Setup struct {
		Players []struct {
			ID      string `json:"id"`
			Balance int64  `json:"balance"`
		} `json:"players"`
		Caps struct {
			PerAdjust int64 `json:"per_adjust"`
			PerWindow int64 `json:"per_window"`
		} `json:"caps"`
		MaxAdjustKeys int `json:"max_adjust_keys"`
	} `json:"setup"`
	Cases []struct {
		Name     string          `json:"name"`
		Method   string          `json:"method"`
		Path     string          `json:"path"`
		Key      string          `json:"key"`
		Body     json.RawMessage `json:"body"`
		Status   int             `json:"status"`
		Response json.RawMessage `json:"response"`
	} `json:"cases"`
}

// fixedClock 是測試用的時鐘：Now 回 at，測試自己往前撥。
type fixedClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *fixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fixedClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func do(t *testing.T, h http.Handler, method, path, key string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set(svclink.HeaderIdempotencyKey, key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// testTitle 是樣例送進的款式：老虎機的款式在路徑裡（/gm/v1/titles/{title}/…；GM 線的約定，game-rules §18），
// 樣例的路徑送出前換成這一款的路徑，本文逐字照送。
const testTitle = "neon-orchard"

// samplePath 把樣例的路徑（/gm/v1/adjust、/gm/v1/balance?…）換成 testTitle 這一款的路徑。
func samplePath(p string) string {
	return strings.Replace(p, "/gm/v1/", "/gm/v1/titles/"+testTitle+"/", 1)
}

// world 是一款老虎機（款式 testTitle）的結算與儲存，加上管它的 GM 調整。
type world struct {
	svc *settle.Service
	adj *settle.Adjuster
}

func newWorld(t *testing.T, maxKeys int, now func() time.Time) *world {
	t.Helper()
	store := settle.NewMemory(1 << 20)
	svc, err := settle.New(settle.Config{
		Versions: []settle.Version{{ID: "v1", RTP: "24/25"}}, Machines: []*sim.Machine{testMachine(t)},
		Effective: "v1", LineBets: []int64{1}, Fair: fair{}, Store: store, Now: now,
		Stamp: func() (time.Time, func()) { return now(), func() {} },
	})
	if err != nil {
		t.Fatal(err)
	}
	return &world{svc: svc, adj: settle.NewAdjuster(map[string]settle.Store{testTitle: store}, maxKeys, now)}
}

// 驗收 c-slots-gm-link G1（ADR-0006 決策 6、7）：照順序把共用樣例的每一筆送進真的處理程式，狀態碼與本文都和樣例相同。
// 樣例共用一本帳與同一段上限時間；setup 的玩家先進場拿開戶發放，再用不算在樣例鍵數裡的 GM 調整補到樣例的初始餘額。
func TestExamplesMatchHandler(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(examplesFile)
	if err != nil {
		t.Fatal(err)
	}
	var ex examples
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields() // 樣例多了這裡不認得的欄位就紅：兩邊要一起改
	if err = dec.Decode(&ex); err != nil {
		t.Fatalf("解樣例：%v", err)
	}
	ctx := t.Context()
	var setupKeys int
	for _, p := range ex.Setup.Players {
		if p.Balance != settle.OpeningGrant {
			setupKeys++
		}
	}
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	w := newWorld(t, ex.Setup.MaxAdjustKeys+setupKeys, clk.Now)
	for i, p := range ex.Setup.Players {
		if _, err = w.svc.Open(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		if d := p.Balance - settle.OpeningGrant; d != 0 {
			a := settle.Adjustment{Key: fmt.Sprint("setup-", i), Title: testTitle, Player: p.ID, Amount: d, Note: "樣例的初始餘額"}
			if _, err = w.adj.Adjust(ctx, a, nil); err != nil {
				t.Fatalf("補初始餘額：%v", err)
			}
		}
	}
	caps, err := gmapi.NewCaps(ex.Setup.Caps.PerAdjust, ex.Setup.Caps.PerWindow, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	h := gmapi.New(w.adj, caps, slog.New(slog.DiscardHandler))
	seen := map[string]bool{}
	for _, c := range ex.Cases {
		res := do(t, h, c.Method, samplePath(c.Path), c.Key, c.Body)
		if res.Code != c.Status || !sameJSON(t, res.Body.Bytes(), c.Response) {
			t.Fatalf("%s：得到 %d %s，樣例是 %d %s", c.Name, res.Code, res.Body.String(), c.Status, c.Response)
		}
		var r struct{ Result string }
		_ = json.Unmarshal(c.Response, &r)
		seen[r.Result] = true
		clk.add(time.Second)
	}
	for _, r := range []string{"applied", "key_conflict", "insufficient", "cap", "limit", "no_account", "invalid", "unavailable"} {
		if !seen[r] {
			t.Errorf("樣例沒有 %s 的案例", r)
		}
	}
	// 不認得的款式回 400 invalid（GM 線的約定：GM 把它記成被拒；404 會被當成結果不明一直重送），帳本滿了也一樣。
	unknown := []struct {
		method, path string
		body         []byte
	}{
		{http.MethodPost, gmapi.AdjustPath("no-such-title"), []byte(`{"player":"` + ex.Setup.Players[0].ID + `","amount":1,"note":"不認得的款式"}`)},
		{http.MethodGet, gmapi.BalancePath("no-such-title") + "?player=" + ex.Setup.Players[0].ID, nil},
	}
	for _, u := range unknown {
		if res := do(t, h, u.method, u.path, "unknown-title", u.body); res.Code != http.StatusBadRequest || strings.TrimSpace(res.Body.String()) != `{"result":"invalid"}` {
			t.Errorf("不認得的款式 %s %s：得到 %d %s，應為 400 invalid", u.method, u.path, res.Code, res.Body.String())
		}
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	for _, p := range []struct {
		raw []byte
		v   *any
	}{{a, &x}, {b, &y}} {
		d := json.NewDecoder(bytes.NewReader(p.raw))
		d.UseNumber()
		if err := d.Decode(p.v); err != nil {
			t.Fatalf("不是 JSON：%q：%v", p.raw, err)
		}
	}
	return reflect.DeepEqual(x, y)
}

// 驗收 G2（決策 6）：時段合計看的是過去一小時內生效的調整；過了一小時的不再算。單筆上限不看時間。
func TestCapsWindow(t *testing.T) {
	t.Parallel()
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	caps, err := gmapi.NewCaps(50_000, 60_000, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !caps.Allow(40_000) {
		t.Fatal("上限內要放行")
	}
	caps.Spend(40_000)
	clk.add(59 * time.Minute)
	if caps.Allow(30_000) {
		t.Fatal("一小時內合計 70,000 超過 60,000，要擋")
	}
	if !caps.Allow(20_000) {
		t.Fatal("一小時內合計剛好 60,000，要放行")
	}
	clk.add(time.Minute) // 剛好一小時：第一筆不再算
	if !caps.Allow(50_000) {
		t.Fatal("過了一小時，先前的合計不再算")
	}
	if caps.Allow(50_001) {
		t.Fatal("單筆超過上限，要擋")
	}
}

// 驗收 G8：一小時內記下的新鍵數有上限（KeysPerWindow），到了就不給；過了一小時，先前的不再算。
func TestCapsKeyWindow(t *testing.T) {
	t.Parallel()
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	caps, err := gmapi.NewCaps(gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range gmapi.KeysPerWindow {
		if !caps.TakeKey() {
			t.Fatalf("一小時內第 %d 把新鍵要給", i+1)
		}
		clk.add(time.Second)
	}
	if caps.TakeKey() {
		t.Fatalf("一小時內第 %d 把新鍵要擋", gmapi.KeysPerWindow+1)
	}
	clk.add(time.Hour - time.Duration(gmapi.KeysPerWindow)*time.Second) // 第一把剛好滿一小時
	if !caps.TakeKey() {
		t.Fatal("第一把過了一小時，要再給一把")
	}
	if caps.TakeKey() {
		t.Fatal("只空出一把")
	}
}

// 驗收 G3（決策 6）：上限要是正數、單筆不大於時段合計，而且都不超過寫死的天花板；設定寫錯就建立失敗（啟動失敗）。
func TestCapsConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		perAdjust, perWindow int64
		ok                   bool
	}{
		{gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, true},
		{gmapi.CeilingPerAdjust, gmapi.CeilingPerWindow, true},
		{gmapi.CeilingPerAdjust + 1, gmapi.CeilingPerWindow, false},
		{gmapi.DefaultPerAdjust, gmapi.CeilingPerWindow + 1, false},
		{0, gmapi.DefaultPerWindow, false},
		{gmapi.DefaultPerAdjust, 0, false},
		{-1, gmapi.DefaultPerWindow, false},
		{gmapi.DefaultPerWindow + 1, gmapi.DefaultPerWindow, false},
	} {
		_, err := gmapi.NewCaps(c.perAdjust, c.perWindow, time.Now)
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, gmapi.ErrCaps)) {
			t.Errorf("單筆 %d、時段 %d：%v，應該 %v", c.perAdjust, c.perWindow, err, map[bool]string{true: "成功", false: "失敗"}[c.ok])
		}
	}
}

// fake 是回指定錯誤的帳本。
type fake struct {
	err          error
	got          settle.Adjustment
	caps         settle.AdjustBudget
	title, asked string // 查餘額收到的款式與玩家
}

func (f *fake) Adjust(_ context.Context, a settle.Adjustment, caps settle.AdjustBudget) (int64, error) {
	f.got, f.caps = a, caps
	if f.err != nil {
		return 0, f.err
	}
	return 42, nil
}

func (f *fake) Balance(_ context.Context, title, player string) (int64, error) {
	f.title, f.asked = title, player
	return 7, f.err
}

func newCaps(t *testing.T) *gmapi.Caps {
	t.Helper()
	c, err := gmapi.NewCaps(gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 驗收 G7：帳本的每一種結果對到一個狀態碼與代碼；回應只有代碼與數字，不帶玩家、附註或錯誤字串。
// 冪等鍵取自標頭、款式取自路徑，上限一定交給帳本。
func TestAdjustResponses(t *testing.T) {
	t.Parallel()
	const title, player, note = "neon-orchard", "player-0123", "附註不能出現在回應裡"
	caps := newCaps(t)
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, 200, `{"result":"applied","balance":42}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrInsufficient), 409, `{"result":"insufficient"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrKeyConflict), 409, `{"result":"key_conflict"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrNoAccount), 409, `{"result":"no_account"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrCap), 409, `{"result":"cap"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrLimit), 409, `{"result":"limit"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrAdjustInvalid), 400, `{"result":"invalid"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrFull), 503, `{"result":"unavailable"}`},
		{fmt.Errorf("包一層 %q：%w", player, settle.ErrBusy), 503, `{"result":"unavailable"}`},
		{fmt.Errorf("儲存 %q 斷線", player), 503, `{"result":"unavailable"}`},
	} {
		f := &fake{err: c.err}
		h := gmapi.New(f, caps, slog.New(slog.DiscardHandler))
		body := fmt.Appendf(nil, `{"player":%q,"amount":-5,"note":%q}`, player, note)
		w := do(t, h, http.MethodPost, gmapi.AdjustPath(title), "req-1", body)
		if w.Code != c.status || strings.TrimSpace(w.Body.String()) != c.body {
			t.Errorf("%v：得到 %d %s，應為 %d %s", c.err, w.Code, w.Body.String(), c.status, c.body)
		}
		if ct, cc := w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"); ct != "application/json" || cc != "no-store" {
			t.Errorf("%v：標頭 %q %q", c.err, ct, cc)
		}
		want := settle.Adjustment{Key: "req-1", Title: title, Player: player, Amount: -5, Note: note}
		if f.got != want || f.caps != caps {
			t.Errorf("交給帳本的是 %+v（上限 %v），應為 %+v（上限 %v）", f.got, f.caps, want, caps)
		}
	}
	// 查餘額：款式取自路徑；帳本說款式不存在回 400 invalid，其他錯誤回 503，一樣不帶錯誤字串。
	f := &fake{}
	if w := do(t, gmapi.New(f, caps, slog.New(slog.DiscardHandler)), http.MethodGet, gmapi.BalancePath(title)+"?player="+player, "", nil); w.Code != 200 ||
		strings.TrimSpace(w.Body.String()) != `{"balance":7}` || f.title != title || f.asked != player {
		t.Errorf("查餘額：得到 %d %s，帳本收到 %q %q", w.Code, w.Body.String(), f.title, f.asked)
	}
	w := do(t, gmapi.New(&fake{err: errors.New("斷線 " + player)}, caps, slog.New(slog.DiscardHandler)), http.MethodGet, gmapi.BalancePath(title)+"?player="+player, "", nil)
	if w.Code != 503 || strings.TrimSpace(w.Body.String()) != `{"result":"unavailable"}` {
		t.Errorf("查餘額出錯：得到 %d %s", w.Code, w.Body.String())
	}
	w = do(t, gmapi.New(&fake{err: fmt.Errorf("查 %q：%w", player, settle.ErrAdjustInvalid)}, caps, slog.New(slog.DiscardHandler)), http.MethodGet, gmapi.BalancePath("no-such-title")+"?player="+player, "", nil)
	if w.Code != 400 || strings.TrimSpace(w.Body.String()) != `{"result":"invalid"}` {
		t.Errorf("查不存在的款式：得到 %d %s", w.Code, w.Body.String())
	}
}

// 驗收 G7：本文只收 player、amount、note 三個欄位，要剛好是一個 JSON 物件、型別正確；冪等鍵、路徑裡的款式與玩家欄
// 都要合 GM 的編號格式。這些都在帳本之前擋下，回 400 invalid。
func TestMalformed(t *testing.T) {
	t.Parallel()
	f := &fake{}
	h := gmapi.New(f, newCaps(t), slog.New(slog.DiscardHandler))
	const good = `{"player":"a","amount":1,"note":"n"}`
	long := strings.Repeat("a", settle.MaxAdjustKeyBytes+1)
	for _, c := range []struct{ title, key, body string }{
		{"t", "k", ``},
		{"t", "k", `null`},
		{"t", "k", `[]`},
		{"t", "k", `"x"`},
		{"t", "k", `{`},
		{"t", "k", good + ` {}`},
		{"t", "k", good + `x`},
		{"t", "k", `{"player":"a","amount":"1","note":"n"}`},
		{"t", "k", `{"player":"a","amount":1e3,"note":"n"}`},
		{"t", "k", `{"player":"a","amount":9223372036854775808,"note":"n"}`},
		{"t", "k", `{"player":1,"amount":1,"note":"n"}`},
		{"t", "k", `{"player":"a","amount":1}`},
		{"t", "k", `{"player":"a","note":"n"}`},
		{"t", "k", `{"amount":1,"note":"n"}`},
		{"t", "k", `{"player":"a","amount":1,"note":"n","key":"k"}`}, // 冪等鍵在標頭，本文多帶就是不合規定
		// 欄位名要完全相同、不得重複：encoding/json 比對欄位不分大小寫、重複的取最後一個，金額會和送出端看到的不同。
		{"t", "k", `{"player":"a","amount":1,"note":"n","amount":-1}`},
		{"t", "k", `{"player":"a","amount":1,"note":"n","AMOUNT":-1}`},
		{"t", "k", `{"PLAYER":"a","amount":1,"note":"n"}`},
		{"t", "k", `{"player":"a","Amount":1,"note":"n"}`},
		{"t", "k", `{"player":"a","amount":1,"note":"` + strings.Repeat("x", gmapi.MaxBody) + `"}`}, // 本文太大
		// 玩家欄與路徑裡的款式不合 GM 的編號格式
		{"t", "k", `{"player":"","amount":1,"note":"n"}`},
		{"t", "k", `{"player":"a/b","amount":1,"note":"n"}`},
		{"t", "k", `{"player":"` + long + `","amount":1,"note":"n"}`},
		{"a b", "k", good},
		{"x/y", "k", good},
		{"玩", "k", good},
		{long, "k", good},
		{"t", "gm/k", good},
		{"t", "k k", good},
		{"t", long, good},
		{"t", "", good},
	} {
		f.got = settle.Adjustment{}
		w := do(t, h, http.MethodPost, gmapi.AdjustPath(c.title), c.key, []byte(c.body))
		if w.Code != http.StatusBadRequest || strings.TrimSpace(w.Body.String()) != `{"result":"invalid"}` {
			t.Errorf("款式 %.20q、鍵 %.20q、本文 %.60q：得到 %d %s", c.title, c.key, c.body, w.Code, w.Body.String())
		}
		if f.got != (settle.Adjustment{}) {
			t.Errorf("款式 %.20q、鍵 %.20q、本文 %.60q 不合規定，卻交給了帳本：%+v", c.title, c.key, c.body, f.got)
		}
	}
	for _, c := range []struct{ title, query string }{
		{"t", ""},
		{"t", "?player="},
		{"t", "?player=a%2Fb"},
		{"t", "?player=" + long},
		{"t", "?player=a&player=b"},
		{"t", "?player=%E7%8E%A9"},
		{"a b", "?player=a"},
		{long, "?player=a"},
	} {
		f.title, f.asked = "", ""
		if w := do(t, h, http.MethodGet, gmapi.BalancePath(c.title)+c.query, "", nil); w.Code != http.StatusBadRequest || f.title != "" {
			t.Errorf("查餘額 %.20q %q：得到 %d，帳本收到 %q", c.title, c.query, w.Code, f.title)
		}
	}
}

// 驗收 G2（快審的探針寫成測試）：真的帳本與真的上限，同時送 50 筆單筆上限的調整，生效的合計剛好是每小時上限、不超過；
// 其餘回 409 cap。上限照預設：單筆 100,000、每小時 1,000,000。
func TestConcurrentCapThroughHandler(t *testing.T) {
	t.Parallel()
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	w := newWorld(t, settle.MaxAdjustKeys, clk.Now)
	if _, err := w.svc.Open(t.Context(), "p1"); err != nil {
		t.Fatal(err)
	}
	caps, err := gmapi.NewCaps(gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	h := gmapi.New(w.adj, caps, slog.New(slog.DiscardHandler))
	codes := make([]int, 50)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			body := fmt.Appendf(nil, `{"player":"p1","amount":%d,"note":"並行"}`, gmapi.DefaultPerAdjust)
			codes[i] = do(t, h, http.MethodPost, gmapi.AdjustPath(testTitle), fmt.Sprint("req-", i), body).Code
		})
	}
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	want := int(gmapi.DefaultPerWindow / gmapi.DefaultPerAdjust)
	if count[http.StatusOK] != want || count[http.StatusConflict] != len(codes)-want {
		t.Fatalf("狀態碼 %v，應為 %d 個 200、%d 個 409", count, want, len(codes)-want)
	}
	b, err := w.adj.Balance(t.Context(), testTitle, "p1")
	if err != nil || b != settle.OpeningGrant+gmapi.DefaultPerWindow {
		t.Fatalf("餘額 %d %v，應為 %d", b, err, settle.OpeningGrant+gmapi.DefaultPerWindow)
	}
	if caps.Allow(1) {
		t.Fatal("合計已到每小時上限，再一筆也要擋")
	}
}
