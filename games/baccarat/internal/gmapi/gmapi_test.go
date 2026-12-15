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

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

// examplesFile 是 GM 與遊戲共用的格式樣例（platform/gm/testdata）：GM 的轉接器測試拿它當假遊戲，這裡拿它驗真的處理程式。
const examplesFile = "../../../../platform/gm/testdata/gamelink_examples.json"

type examples struct {
	About string `json:"about"`
	Setup struct {
		Players []struct {
			ID      ledger.PlayerID `json:"id"`
			Balance int64           `json:"balance"`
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
type fixedClock struct{ at time.Time }

func (c *fixedClock) Now() time.Time { return c.at }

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

// 驗收 G1（ADR-0006 決策 6、7；docs/acceptance/h-gm-gamelink.md）：照順序把共用樣例的每一筆送進真的處理程式，
// 狀態碼與本文都和樣例相同。樣例共用一本帳與同一段上限時間；setup 的初始餘額用不算在樣例鍵數裡的 GM 調整補出來。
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
		if p.Balance != ledger.NewPlayerGrant {
			setupKeys++
		}
	}
	led := ledger.NewMemoryWithLimits(ledger.Limits{
		KeepRounds: 10, MaxBets: 10, MaxPlayers: 100, MaxForgotten: 10, MaxAdjustKeys: ex.Setup.MaxAdjustKeys + setupKeys,
	})
	for i, p := range ex.Setup.Players {
		if err = led.Grant(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		if d := p.Balance - ledger.NewPlayerGrant; d != 0 {
			if _, err = led.Adjust(ctx, ledger.Adjustment{Key: fmt.Sprint("setup-", i), Player: p.ID, Amount: d, Note: "樣例的初始餘額"}, nil); err != nil {
				t.Fatalf("補初始餘額：%v", err)
			}
		}
	}
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	caps, err := gmapi.NewCaps(ex.Setup.Caps.PerAdjust, ex.Setup.Caps.PerWindow, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	h := gmapi.New(led, caps, slog.New(slog.DiscardHandler))
	seen := map[string]bool{}
	for _, c := range ex.Cases {
		w := do(t, h, c.Method, c.Path, c.Key, c.Body)
		if w.Code != c.Status || !sameJSON(t, w.Body.Bytes(), c.Response) {
			t.Fatalf("%s：得到 %d %s，樣例是 %d %s", c.Name, w.Code, w.Body.String(), c.Status, c.Response)
		}
		var res struct{ Result string }
		_ = json.Unmarshal(c.Response, &res)
		seen[res.Result] = true
		clk.at = clk.at.Add(time.Second)
	}
	for _, r := range []string{"applied", "key_conflict", "insufficient", "cap", "limit", "no_account", "invalid", "unavailable"} {
		if !seen[r] {
			t.Errorf("樣例沒有 %s 的案例", r)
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
	clk.at = clk.at.Add(59 * time.Minute)
	if caps.Allow(30_000) {
		t.Fatal("一小時內合計 70,000 超過 60,000，要擋")
	}
	if !caps.Allow(20_000) {
		t.Fatal("一小時內合計剛好 60,000，要放行")
	}
	clk.at = clk.at.Add(time.Minute) // 剛好一小時：第一筆不再算
	if !caps.Allow(50_000) {
		t.Fatal("過了一小時，先前的合計不再算")
	}
	if caps.Allow(50_001) {
		t.Fatal("單筆超過上限，要擋")
	}
}

// 驗收 G3：一小時內記下的新鍵數有上限（KeysPerWindow），到了就不給；過了一小時，先前的不再算。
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
		clk.at = clk.at.Add(time.Second)
	}
	if caps.TakeKey() {
		t.Fatalf("一小時內第 %d 把新鍵要擋", gmapi.KeysPerWindow+1)
	}
	clk.at = clk.at.Add(time.Hour - time.Duration(gmapi.KeysPerWindow)*time.Second) // 第一把剛好滿一小時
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
	err  error
	got  ledger.Adjustment
	caps ledger.AdjustBudget
}

func (f *fake) Adjust(_ context.Context, a ledger.Adjustment, caps ledger.AdjustBudget) (int64, error) {
	f.got, f.caps = a, caps
	if f.err != nil {
		return 0, f.err
	}
	return 42, nil
}

func (f *fake) Balance(context.Context, ledger.PlayerID) (int64, error) { return 7, f.err }

func newCaps(t *testing.T) *gmapi.Caps {
	t.Helper()
	c, err := gmapi.NewCaps(gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 帳本的每一種結果對到一個狀態碼與代碼；回應只有代碼與數字，不帶玩家、附註或錯誤字串。冪等鍵取自標頭，上限一定交給帳本。
func TestAdjustResponses(t *testing.T) {
	t.Parallel()
	const player, note = "player-0123", "附註不能出現在回應裡"
	caps := newCaps(t)
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, 200, `{"result":"applied","balance":42}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrInsufficient), 409, `{"result":"insufficient"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrKeyConflict), 409, `{"result":"key_conflict"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrNoAccount), 409, `{"result":"no_account"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrCap), 409, `{"result":"cap"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrLimit), 409, `{"result":"limit"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrInvalid), 400, `{"result":"invalid"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrFull), 503, `{"result":"unavailable"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrBusy), 503, `{"result":"unavailable"}`},
		{fmt.Errorf("資料庫 %q 斷線", player), 503, `{"result":"unavailable"}`},
	} {
		f := &fake{err: c.err}
		h := gmapi.New(f, caps, slog.New(slog.DiscardHandler))
		body := fmt.Appendf(nil, `{"player":%q,"amount":-5,"note":%q}`, player, note)
		w := do(t, h, http.MethodPost, gmapi.AdjustPath, "req-1", body)
		if w.Code != c.status || strings.TrimSpace(w.Body.String()) != c.body {
			t.Errorf("%v：得到 %d %s，應為 %d %s", c.err, w.Code, w.Body.String(), c.status, c.body)
		}
		if ct, cc := w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"); ct != "application/json" || cc != "no-store" {
			t.Errorf("%v：標頭 %q %q", c.err, ct, cc)
		}
		if want := (ledger.Adjustment{Key: "req-1", Player: player, Amount: -5, Note: note}); f.got != want || f.caps != caps {
			t.Errorf("交給帳本的是 %+v（上限 %v），應為 %+v（上限 %v）", f.got, f.caps, want, caps)
		}
	}
	// 查餘額：帳本出錯回 503，一樣不帶錯誤字串。
	w := do(t, gmapi.New(&fake{err: errors.New("斷線 " + player)}, caps, slog.New(slog.DiscardHandler)), http.MethodGet, gmapi.BalancePath+"?player="+player, "", nil)
	if w.Code != 503 || strings.TrimSpace(w.Body.String()) != `{"result":"unavailable"}` {
		t.Errorf("查餘額出錯：得到 %d %s", w.Code, w.Body.String())
	}
}

// 本文只收 player、amount、note 三個欄位，要剛好是一個 JSON 物件、型別正確；冪等鍵要合 GM 的編號格式。
// 這些都在帳本之前擋下，回 400 invalid。
func TestMalformed(t *testing.T) {
	t.Parallel()
	f := &fake{}
	h := gmapi.New(f, newCaps(t), slog.New(slog.DiscardHandler))
	const good = `{"player":"a","amount":1,"note":"n"}`
	for _, c := range []struct{ key, body string }{
		{"k", ``},
		{"k", `null`},
		{"k", `[]`},
		{"k", `"x"`},
		{"k", `{`},
		{"k", good + ` {}`},
		{"k", good + `x`},
		{"k", `{"player":"a","amount":"1","note":"n"}`},
		{"k", `{"player":"a","amount":1e3,"note":"n"}`},
		{"k", `{"player":"a","amount":9223372036854775808,"note":"n"}`},
		{"k", `{"player":1,"amount":1,"note":"n"}`},
		{"k", `{"player":"a","amount":1}`},
		{"k", `{"player":"a","note":"n"}`},
		{"k", `{"amount":1,"note":"n"}`},
		{"k", `{"player":"a","amount":1,"note":"n","key":"k"}`}, // 冪等鍵在標頭，本文多帶就是不合規定
		// 欄位名要完全相同、不得重複：encoding/json 比對欄位不分大小寫、重複的取最後一個，金額會和送出端看到的不同。
		{"k", `{"player":"a","amount":1,"note":"n","amount":-1}`},
		{"k", `{"player":"a","amount":1,"note":"n","AMOUNT":-1}`},
		{"k", `{"PLAYER":"a","amount":1,"note":"n"}`},
		{"k", `{"player":"a","Amount":1,"note":"n"}`},
		{"k", `{"player":"a","amount":1,"note":"` + strings.Repeat("x", gmapi.MaxBody) + `"}`}, // 本文太大
		{"gm/k", good},
		{"k k", good},
		{strings.Repeat("k", ledger.MaxAdjustKeyBytes+1), good},
		{"", good},
	} {
		f.got = ledger.Adjustment{}
		w := do(t, h, http.MethodPost, gmapi.AdjustPath, c.key, []byte(c.body))
		if w.Code != http.StatusBadRequest || strings.TrimSpace(w.Body.String()) != `{"result":"invalid"}` {
			t.Errorf("鍵 %q、本文 %.60q：得到 %d %s", c.key, c.body, w.Code, w.Body.String())
		}
		if f.got != (ledger.Adjustment{}) {
			t.Errorf("鍵 %q、本文 %.60q 不合規定，卻交給了帳本：%+v", c.key, c.body, f.got)
		}
	}
	for _, q := range []string{"", "?player=", "?player=a%2Fb", "?player=" + strings.Repeat("a", 129), "?player=a&player=b", "?player=%E7%8E%A9"} {
		if w := do(t, h, http.MethodGet, gmapi.BalancePath+q, "", nil); w.Code != http.StatusBadRequest {
			t.Errorf("查餘額 %q：得到 %d", q, w.Code)
		}
	}
}

// 驗收 G3、G9（快審的探針寫成測試）：真的帳本與真的上限，同時送 50 筆單筆上限的調整，生效的合計剛好是每小時上限、不超過；
// 其餘回 409 cap。上限照預設：單筆 100,000、每小時 1,000,000。
func TestConcurrentCapThroughHandler(t *testing.T) {
	t.Parallel()
	led := ledger.NewMemory()
	if err := led.Grant(t.Context(), "p1"); err != nil {
		t.Fatal(err)
	}
	clk := &fixedClock{at: time.Unix(1_700_000_000, 0)}
	caps, err := gmapi.NewCaps(gmapi.DefaultPerAdjust, gmapi.DefaultPerWindow, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	h := gmapi.New(led, caps, slog.New(slog.DiscardHandler))
	codes := make([]int, 50)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			body := fmt.Appendf(nil, `{"player":"p1","amount":%d,"note":"並行"}`, gmapi.DefaultPerAdjust)
			codes[i] = do(t, h, http.MethodPost, gmapi.AdjustPath, fmt.Sprint("req-", i), body).Code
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
	b, err := led.Balance(t.Context(), "p1")
	if err != nil || b != ledger.NewPlayerGrant+gmapi.DefaultPerWindow {
		t.Fatalf("餘額 %d %v，應為 %d", b, err, ledger.NewPlayerGrant+gmapi.DefaultPerWindow)
	}
	if caps.Allow(1) {
		t.Fatal("合計已到每小時上限，再一筆也要擋")
	}
}
