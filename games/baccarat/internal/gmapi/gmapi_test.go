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
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/gmapi"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
)

const tok = "gmapi-unit-test-bearer-0123456789abcdef"

func serve(t *testing.T, led gmapi.Ledger, tok string) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	gmapi.Register(mux, gmapi.Config{Token: []byte(tok), Ledger: led, Logger: slog.New(slog.DiscardHandler)})
	return mux
}

func do(t *testing.T, h http.Handler, method, path, auth string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// 樣例檔：和 GM 那一側的轉接器測試讀同一份（protocol.md §8）。
type examples struct {
	About string `json:"about"`
	Token string `json:"token"`
	Setup struct {
		Players       []ledger.PlayerID `json:"players"`
		MaxAdjustKeys int               `json:"max_adjust_keys"`
	} `json:"setup"`
	Cases []struct {
		Name     string          `json:"name"`
		Auth     string          `json:"auth"`
		Method   string          `json:"method"`
		Path     string          `json:"path"`
		Body     json.RawMessage `json:"body"`
		Status   int             `json:"status"`
		Response json.RawMessage `json:"response"`
	} `json:"cases"`
}

// 樣例逐筆送進真的處理器（背後是記憶體帳本），狀態碼與回應本文都要和樣例一模一樣。
func TestExamplesMatchHandler(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../../platform/gm/testdata/baccarat_adjust_examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var ex examples
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ex); err != nil {
		t.Fatalf("樣例檔讀不了：%v", err)
	}
	led := ledger.NewMemoryWithLimits(ledger.Limits{
		KeepRounds: ledger.KeepRounds, MaxBets: ledger.MaxBets, MaxPlayers: ledger.MaxPlayers, MaxForgotten: ledger.MaxForgotten,
		MaxAdjustKeys: ex.Setup.MaxAdjustKeys,
	})
	for _, p := range ex.Setup.Players {
		if err := led.Grant(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	h := serve(t, led, ex.Token)
	seen := map[int]bool{}
	for _, c := range ex.Cases {
		// auth：省略是帶正確的權杖，"none" 是不帶，"wrong" 是帶錯的；其他值是樣例寫錯，不默默當成不帶。
		auth, ok := map[string]string{"": "Bearer " + ex.Token, "none": "", "wrong": "Bearer " + ex.Token + "x"}[c.Auth]
		if !ok {
			t.Fatalf("%s：auth %q 不認得（只有省略、none、wrong）", c.Name, c.Auth)
		}
		w := do(t, h, c.Method, c.Path, auth, c.Body)
		if w.Code != c.Status || !sameJSON(t, w.Body.Bytes(), c.Response) {
			t.Fatalf("%s：得到 %d %s，樣例是 %d %s", c.Name, w.Code, strings.TrimSpace(w.Body.String()), c.Status, c.Response)
		}
		seen[c.Status] = true
	}
	// 樣例要涵蓋每一種狀態碼，GM 那一側才測得到每一種對映。
	for _, s := range []int{200, 400, 401, 409, 503} {
		if !seen[s] {
			t.Errorf("樣例沒有 %d 的案例", s)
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

// 沒設權杖時兩個端點都不存在：和打一個不存在的路徑一樣是 404。
func TestGMRoutesOnlyWithToken(t *testing.T) {
	t.Parallel()
	led := ledger.NewMemory()
	off := serve(t, led, "")
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, gmapi.AdjustPath}, {http.MethodGet, gmapi.BalancePath + "?player=a"},
	} {
		if w := do(t, off, c.method, c.path, "Bearer "+tok, []byte(`{}`)); w.Code != http.StatusNotFound {
			t.Errorf("沒設權杖：%s %s 得到 %d，應為 404", c.method, c.path, w.Code)
		}
	}
	on := serve(t, led, tok)
	if w := do(t, on, http.MethodGet, gmapi.BalancePath+"?player=a", "Bearer "+tok, nil); w.Code != http.StatusOK {
		t.Errorf("設了權杖：查餘額得到 %d", w.Code)
	}
}

// 權杖缺、錯、格式不對都回同一個 401，而且在讀本文之前就擋下（超大的本文也是 401，不是 413）。
func TestAuth(t *testing.T) {
	t.Parallel()
	h := serve(t, ledger.NewMemory(), tok)
	big := bytes.Repeat([]byte("x"), 2*gmapi.MaxBody)
	var first string
	for _, auth := range []string{
		"", "Bearer", "Bearer ", "Bearer " + tok + "x", "Bearer " + tok[:len(tok)-1], "Basic " + tok, tok,
		"Bearer  " + tok, "Bearer " + strings.ToUpper(tok),
	} {
		for _, body := range [][]byte{[]byte(`{}`), big} {
			w := do(t, h, http.MethodPost, gmapi.AdjustPath, auth, body)
			if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("Authorization %q：得到 %d %q", auth, w.Code, w.Header().Get("WWW-Authenticate"))
			}
			if first == "" {
				first = w.Body.String()
			}
			if w.Body.String() != first {
				t.Fatalf("Authorization %q 的回應和別的 401 不同：%q、%q", auth, w.Body.String(), first)
			}
		}
	}
	// 認證方式的名稱不分大小寫（RFC 9110 §11.1）。
	if w := do(t, h, http.MethodGet, gmapi.BalancePath+"?player=a", "bearer "+tok, nil); w.Code != http.StatusOK {
		t.Fatalf("小寫的 bearer：得到 %d", w.Code)
	}
}

// 本文超過 4 KiB 回 413，不論有沒有宣告 Content-Length。
func TestTooLarge(t *testing.T) {
	t.Parallel()
	h := serve(t, ledger.NewMemory(), tok)
	note := strings.Repeat("x", gmapi.MaxBody)
	body := fmt.Appendf(nil, `{"key":"k","player":"a","amount":1,"note":%q}`, note)
	w := do(t, h, http.MethodPost, gmapi.AdjustPath, "Bearer "+tok, body)
	if w.Code != http.StatusRequestEntityTooLarge || strings.TrimSpace(w.Body.String()) != `{"result":"too_large"}` {
		t.Fatalf("得到 %d %s", w.Code, w.Body.String())
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, gmapi.AdjustPath, strings.NewReader(string(body)))
	r.ContentLength = -1 // 沒宣告長度：分段傳送
	r.Header.Set("Authorization", "Bearer "+tok)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("沒宣告長度：得到 %d", w.Code)
	}
}

// fake 是回指定錯誤的帳本。
type fake struct {
	err error
	got ledger.Adjustment
}

func (f *fake) Adjust(_ context.Context, a ledger.Adjustment) (int64, error) {
	f.got = a
	if f.err != nil {
		return 0, f.err
	}
	return 42, nil
}

func (f *fake) Balance(context.Context, ledger.PlayerID) (int64, error) { return 7, f.err }

// 帳本的每一種結果對到一個狀態碼與代碼（protocol.md §8 的表）；回應只有代碼與數字，不帶玩家、附註或錯誤字串。
func TestAdjustResponses(t *testing.T) {
	t.Parallel()
	const player, note = "player-0123", "附註不能出現在回應裡"
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, 200, `{"result":"applied","balance":42}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrInsufficient), 409, `{"result":"insufficient"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrKeyConflict), 409, `{"result":"key_conflict"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrNoAccount), 409, `{"result":"no_account"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrLimit), 409, `{"result":"limit"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrInvalid), 400, `{"result":"invalid"}`},
		{fmt.Errorf("包一層 %q：%w", player, ledger.ErrFull), 503, `{"result":"unavailable"}`},
		{fmt.Errorf("資料庫 %q 斷線", player), 503, `{"result":"unavailable"}`},
	} {
		f := &fake{err: c.err}
		h := serve(t, f, tok)
		body := fmt.Appendf(nil, `{"key":"req-1","player":%q,"amount":-5,"note":%q}`, player, note)
		w := do(t, h, http.MethodPost, gmapi.AdjustPath, "Bearer "+tok, body)
		if w.Code != c.status || strings.TrimSpace(w.Body.String()) != c.body {
			t.Errorf("%v：得到 %d %s，應為 %d %s", c.err, w.Code, w.Body.String(), c.status, c.body)
		}
		if ct, cc := w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"); ct != "application/json" || cc != "no-store" {
			t.Errorf("%v：標頭 %q %q", c.err, ct, cc)
		}
		if want := (ledger.Adjustment{Key: "req-1", Player: player, Amount: -5, Note: note}); f.got != want {
			t.Errorf("交給帳本的是 %+v，應為 %+v", f.got, want)
		}
	}
	// 查餘額：帳本出錯回 503，一樣不帶錯誤字串。
	w := do(t, serve(t, &fake{err: errors.New("斷線 " + player)}, tok), http.MethodGet, gmapi.BalancePath+"?player="+player, "Bearer "+tok, nil)
	if w.Code != 503 || strings.TrimSpace(w.Body.String()) != `{"result":"unavailable"}` {
		t.Errorf("查餘額出錯：得到 %d %s", w.Code, w.Body.String())
	}
}

// 本文要剛好是一個 JSON 物件、欄位齊全且型別正確；玩家要合格式。這些都在帳本之前擋下，回 400。
func TestMalformed(t *testing.T) {
	t.Parallel()
	f := &fake{}
	h := serve(t, f, tok)
	for _, body := range []string{
		``, `null`, `[]`, `"x"`, `{`, `{"key":"k","player":"a","amount":1,"note":"n"} {}`, `{"key":"k","player":"a","amount":1,"note":"n"}x`,
		`{"key":"k","player":"a","amount":"1","note":"n"}`, `{"key":"k","player":"a","amount":1e3,"note":"n"}`,
		`{"key":"k","player":"a","amount":9223372036854775808,"note":"n"}`, `{"key":1,"player":"a","amount":1,"note":"n"}`,
		// 欄位名要完全相同、不得重複：encoding/json 比對欄位不分大小寫、重複的取最後一個，金額會和送出端看到的不同。
		`{"key":"k","player":"a","amount":1,"note":"n","amount":-1}`, `{"key":"k","player":"a","amount":1,"note":"n","AMOUNT":-1}`,
		`{"KEY":"k","player":"a","amount":1,"note":"n"}`, `{"key":"k","player":"a","Amount":1,"note":"n"}`,
	} {
		f.got = ledger.Adjustment{}
		w := do(t, h, http.MethodPost, gmapi.AdjustPath, "Bearer "+tok, []byte(body))
		if w.Code != http.StatusBadRequest || strings.TrimSpace(w.Body.String()) != `{"result":"invalid"}` {
			t.Errorf("本文 %q：得到 %d %s", body, w.Code, w.Body.String())
		}
		if f.got != (ledger.Adjustment{}) {
			t.Errorf("本文 %q 不合規定，卻交給了帳本：%+v", body, f.got)
		}
	}
	for _, q := range []string{"", "?player=", "?player=a%2Fb", "?player=" + strings.Repeat("a", 129), "?player=a&player=b", "?player=%E7%8E%A9"} {
		if w := do(t, h, http.MethodGet, gmapi.BalancePath+q, "Bearer "+tok, nil); w.Code != http.StatusBadRequest {
			t.Errorf("查餘額 %q：得到 %d", q, w.Code)
		}
	}
}
