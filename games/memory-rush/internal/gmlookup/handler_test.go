package gmlookup_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gmlookup"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

const (
	player = "0c5b2f9e-7d1a-4e3b-9f2c-5a6b7c8d9e0f"
	match  = "6f1e2d3c-4b5a-4968-8776-655443322110"
)

// now 是台北 2026-12-16 11:00：今天 12-16，最近 7 天從 12-10 起，90 天前是 09-17。
var now = time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)

// fakeReader 記下收到的查詢；block 不是 nil 時等它關掉或請求的期限到。
type fakeReader struct {
	mu      sync.Mutex
	pages   []store.GMPageQuery
	details []store.GMDetailQuery
	page    []store.GMSeat
	detail  store.GMDetail
	err     error
	block   chan struct{}
	entered chan struct{} // 不是 nil 時，每次進來送一個
}

func (f *fakeReader) wait(ctx context.Context) error {
	if f.entered != nil {
		f.entered <- struct{}{}
	}
	if f.block == nil {
		return nil
	}
	select {
	case <-f.block:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeReader) GMMatches(ctx context.Context, q store.GMPageQuery) ([]store.GMSeat, error) {
	f.mu.Lock()
	f.pages = append(f.pages, q)
	f.mu.Unlock()
	if err := f.wait(ctx); err != nil {
		return nil, err
	}
	return slices.Clone(f.page), f.err
}

func (f *fakeReader) GMMatch(ctx context.Context, q store.GMDetailQuery) (store.GMDetail, error) {
	f.mu.Lock()
	f.details = append(f.details, q)
	f.mu.Unlock()
	if err := f.wait(ctx); err != nil {
		return store.GMDetail{}, err
	}
	return f.detail, f.err
}

func (f *fakeReader) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.pages) + len(f.details)
}

func newHandler(t *testing.T, r gmlookup.Reader, perHour int, clock func() time.Time, logs *bytes.Buffer) *gmlookup.Handler {
	t.Helper()
	if clock == nil {
		clock = func() time.Time { return now }
	}
	w := new(bytes.Buffer)
	if logs != nil {
		w = logs
	}
	h, err := gmlookup.New(gmlookup.Config{Reader: r, PerHour: perHour, Now: clock, Logger: slog.New(slog.NewJSONHandler(w, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(t *testing.T, h http.Handler, target string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://memory-rush"+target, nil))
	var body map[string]any
	if rec.Code != http.StatusTemporaryRedirect && rec.Code != http.StatusMovedPermanently {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s：本文不是 JSON：%q", target, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s：Content-Type %q", target, ct)
		}
	}
	return rec.Code, body
}

func seat(id string, endedMS int64) store.GMSeat {
	return store.GMSeat{MatchID: id, EndedAtMS: endedMS, RulesVersion: 3, Seat: 2, Score: 1840, Chips: 1325, Wagered: 2400, PaidOut: 2725}
}

func uuidN(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// 驗收 ML13：沒給日期是最近 7 天（含今天）；清單一次最多 50 局，讀 51 列判斷還有沒有更舊的；範圍內沒有局回空陣列。
func TestListDefaultsToLastSevenDays(t *testing.T) {
	r := &fakeReader{}
	code, body := get(t, newHandler(t, r, 600, nil, nil), "/gm/v1/matches?player="+player)
	if code != http.StatusOK || fmt.Sprint(body) != "map[matches:[]]" {
		t.Fatalf("要 200 {matches:[]}，得 %d %v", code, body)
	}
	want := store.GMPageQuery{PlayerID: player, FromDay: "2026-12-10", ToDay: "2026-12-16", Limit: 51}
	if len(r.pages) != 1 || r.pages[0] != want {
		t.Errorf("查詢 %+v，要 %+v", r.pages, want)
	}
}

// 驗收 ML13：50 局一頁、新的在前，還有更舊的時回 next；帶 before=<next> 再查，接續點照游標、範圍照舊。
func TestListPagesWithCursor(t *testing.T) {
	r := &fakeReader{}
	for i := range 51 {
		r.page = append(r.page, seat(uuidN(100-i), 1797390765123-int64(i)*1000))
	}
	h := newHandler(t, r, 600, nil, nil)
	code, body := get(t, h, "/gm/v1/matches?player="+player+"&from=2026-12-12&to=2026-12-16")
	rows, _ := body["matches"].([]any)
	if code != http.StatusOK || len(rows) != 50 {
		t.Fatalf("要 200、50 局，得 %d %d", code, len(rows))
	}
	last := r.page[49]
	next := fmt.Sprintf("%d.%s", last.EndedAtMS, last.MatchID)
	if body["next"] != next {
		t.Errorf("next 要是第 50 局的游標 %q，得 %v", next, body["next"])
	}
	first, _ := rows[0].(map[string]any)
	if first["ended_at"] != "2026-12-16T03:12:45.123Z" || first["match"] != uuidN(100) {
		t.Errorf("第一列：%v", first)
	}
	r.page = r.page[:3]
	code, body = get(t, h, "/gm/v1/matches?player="+player+"&from=2026-12-12&to=2026-12-16&before="+next)
	if _, has := body["next"]; code != http.StatusOK || has {
		t.Errorf("沒有更舊的就沒有 next：%d %v", code, body)
	}
	want := store.GMPageQuery{PlayerID: player, FromDay: "2026-12-12", ToDay: "2026-12-16", Limit: 51, Before: &store.GMCursor{EndedAtMS: last.EndedAtMS, MatchID: last.MatchID}}
	if got := r.pages[1]; got.Before == nil || *got.Before != *want.Before || got.FromDay != want.FromDay || got.ToDay != want.ToDay || got.Limit != 51 {
		t.Errorf("第二頁的查詢 %+v，要 %+v", got, want)
	}
}

// 驗收 ML13、設計審查建議 5（#308）：參數多一個、少一個、重複、格式不合、範圍超過上限都是 400 invalid，不自動縮小範圍、不查資料庫、
// 也不算進每小時的次數。玩家編號與局號只收小寫的 UUID：「.」「..」（含編碼過的 %2E）一律不收（#316 資安審查）。
func TestListRejects(t *testing.T) {
	q := "/gm/v1/matches?"
	for name, target := range map[string]string{
		"沒有玩家":          q,
		"玩家是空的":         q + "player=",
		"玩家重複":          q + "player=" + player + "&player=" + player,
		"多一個參數":         q + "player=" + player + "&seat=2",
		"玩家大寫":          q + "player=" + strings.ToUpper(player),
		"玩家不是 UUID":     q + "player=p-1",
		"玩家是 .":         q + "player=.",
		"玩家是 ..":        q + "player=..",
		"玩家是編碼過的 ..":    q + "player=%2E%2E",
		"只給 from":       q + "player=" + player + "&from=2026-12-10",
		"只給 to":         q + "player=" + player + "&to=2026-12-16",
		"from 晚於 to":    q + "player=" + player + "&from=2026-12-16&to=2026-12-15",
		"含頭尾 8 天":       q + "player=" + player + "&from=2026-12-08&to=2026-12-15",
		"to 晚於今天":       q + "player=" + player + "&from=2026-12-11&to=2026-12-17",
		"from 早於 90 天前": q + "player=" + player + "&from=2026-09-16&to=2026-09-20",
		"日期格式不合":        q + "player=" + player + "&from=2026-12-1&to=2026-12-16",
		"日期不存在":         q + "player=" + player + "&from=2026-02-30&to=2026-03-01",
		"from 重複":       q + "player=" + player + "&from=2026-12-10&from=2026-12-11&to=2026-12-16",
		"游標是空的":         q + "player=" + player + "&before=",
		"游標沒有局號":        q + "player=" + player + "&before=1797390765123",
		"游標的時刻不是數字":     q + "player=" + player + "&before=x." + match,
		"游標的時刻是負數":      q + "player=" + player + "&before=-1." + match,
		"游標的時刻太長":       q + "player=" + player + "&before=12345678901234567." + match,
		"游標的局號大寫":       q + "player=" + player + "&before=1797390765123." + strings.ToUpper(match),
		"游標的局號是 ..":     q + "player=" + player + "&before=1797390765123...",
		"查詢字串編碼壞掉":      q + "player=" + player + "&from=%zz",
		"游標重複":          q + "player=" + player + "&before=1." + match + "&before=2." + match,
	} {
		t.Run(name, func(t *testing.T) {
			r := &fakeReader{}
			h := newHandler(t, r, 1, nil, nil)
			if code, body := get(t, h, target); code != http.StatusBadRequest || body["result"] != "invalid" || len(body) != 1 {
				t.Errorf("要 400 {result:invalid}，得 %d %v", code, body)
			}
			if r.calls() != 0 {
				t.Error("參數不合不查資料庫")
			}
			if code, _ := get(t, h, q+"player="+player); code != http.StatusOK {
				t.Errorf("參數不合不算進每小時的次數（上限 1，之後的合格查詢要過），得 %d", code)
			}
		})
	}
	for name, target := range map[string]string{
		"含頭尾剛好 7 天": q + "player=" + player + "&from=2026-12-10&to=2026-12-16",
		"剛好 90 天前":  q + "player=" + player + "&from=2026-09-17&to=2026-09-17",
		"同一天":       q + "player=" + player + "&from=2026-12-16&to=2026-12-16",
		"游標的時刻是 0":  q + "player=" + player + "&before=0." + match,
		"參數順序不影響":   q + "before=0." + match + "&player=" + player,
	} {
		if code, _ := get(t, newHandler(t, &fakeReader{}, 600, nil, nil), target); code != http.StatusOK {
			t.Errorf("%s：要 200，得 %d", name, code)
		}
	}
}

func detailOf(n int) store.GMDetail {
	d := store.GMDetail{GMSeat: seat(match, 1797390765123), Settlements: []store.GMSettlement{}, Refunds: []store.GMRefund{}}
	for i := range n {
		if i%2 == 0 {
			d.Settlements = append(d.Settlements, store.GMSettlement{Seq: uint32(i), AtMS: 1797390675323 + int64(i), Bet: 100, Payout: 0, Target: "memory-card", Build: "v1.4.0"})
		} else {
			d.Refunds = append(d.Refunds, store.GMRefund{Seq: uint32(i), AtMS: 1797390675323 + int64(i), Amount: 100, Build: "v1.4.0"})
		}
	}
	return d
}

// 驗收 ML13：明細查這位玩家在這一局的座位，局的日期不早於 90 天前；結算與退款各讀 501 筆，合計超過 500 筆是資料異常（503 unavailable、記 Error），
// 不回半截；沒坐這一局或超過 90 天回 404 not_found；資料庫出錯回 503 unavailable。
func TestDetail(t *testing.T) {
	path := "/gm/v1/matches/" + match + "?player=" + player
	r := &fakeReader{detail: detailOf(500)}
	var logs bytes.Buffer
	h := newHandler(t, r, 600, nil, &logs)
	code, body := get(t, h, path)
	sets, _ := body["settlements"].([]any)
	refs, _ := body["refunds"].([]any)
	if code != http.StatusOK || len(sets)+len(refs) != 500 || body["match"] != match {
		t.Fatalf("500 筆要整份回，得 %d %d", code, len(sets)+len(refs))
	}
	want := store.GMDetailQuery{MatchID: match, PlayerID: player, SinceDay: "2026-09-17", MaxRows: 501}
	if len(r.details) != 1 || r.details[0] != want {
		t.Errorf("查詢 %+v，要 %+v", r.details, want)
	}
	r.detail = detailOf(501)
	if code, body = get(t, h, path); code != http.StatusServiceUnavailable || body["result"] != "unavailable" || len(body) != 1 {
		t.Errorf("501 筆要 503 unavailable、不回半截，得 %d %v", code, body)
	}
	if !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("資料異常要記 Error：%s", logs.String())
	}
	r.detail, r.err = store.GMDetail{}, fmt.Errorf("gm match: %w", store.ErrNotFound)
	if code, body = get(t, h, path); code != http.StatusNotFound || body["result"] != "not_found" || len(body) != 1 {
		t.Errorf("沒坐這一局要 404 not_found，得 %d %v", code, body)
	}
	r.err = errors.New("連不上資料庫")
	if code, body = get(t, h, path); code != http.StatusServiceUnavailable || body["result"] != "unavailable" {
		t.Errorf("資料庫出錯要 503 unavailable，得 %d %v", code, body)
	}
	r.err = nil
	if code, body = get(t, newHandler(t, &fakeReader{err: errors.New("x")}, 600, nil, nil), "/gm/v1/matches?player="+player); code != http.StatusServiceUnavailable || body["result"] != "unavailable" {
		t.Errorf("清單的資料庫出錯也是 503 unavailable，得 %d %v", code, body)
	}
}

// #316 資安審查：局號放在路徑裡。沒編碼的「.」「..」由路由器轉址、進不到處理程式；編碼過的（%2E）進到處理程式，照局號的格式回 400。
// 兩種都不查資料庫、不回 200。
func TestDetailRejects(t *testing.T) {
	p := "?player=" + player
	for name, target := range map[string]string{
		"局號是編碼過的 ..": "/gm/v1/matches/%2E%2E" + p,
		"局號是編碼過的 .":  "/gm/v1/matches/%2e" + p,
		"局號帶編碼過的斜線":  "/gm/v1/matches/..%2F" + p,
		"局號大寫":       "/gm/v1/matches/" + strings.ToUpper(match) + p,
		"局號不是 UUID":  "/gm/v1/matches/m-1" + p,
		"沒有玩家":       "/gm/v1/matches/" + match,
		"玩家重複":       "/gm/v1/matches/" + match + p + "&player=" + player,
		"多一個參數":      "/gm/v1/matches/" + match + p + "&from=2026-12-10",
		"玩家是編碼過的 ..": "/gm/v1/matches/" + match + "?player=%2E%2E",
	} {
		r := &fakeReader{detail: detailOf(1)}
		if code, body := get(t, newHandler(t, r, 600, nil, nil), target); code != http.StatusBadRequest || body["result"] != "invalid" {
			t.Errorf("%s：要 400 invalid，得 %d %v", name, code, body)
		}
		if r.calls() != 0 {
			t.Errorf("%s：不查資料庫", name)
		}
	}
	for name, target := range map[string]string{
		"局號是 ..":   "/gm/v1/matches/.." + p,
		"局號是 .":    "/gm/v1/matches/." + p,
		"路徑多一段 ..": "/gm/v1/matches/" + match + "/.." + p,
	} {
		r := &fakeReader{detail: detailOf(1)}
		if code, _ := get(t, newHandler(t, r, 600, nil, nil), target); code == http.StatusOK {
			t.Errorf("%s：不得回 200", name)
		}
		if r.calls() != 0 {
			t.Errorf("%s：不查資料庫", name)
		}
	}
}

// 驗收 ML13：每個行程同時最多 2 個查詢在跑，第 3 個立刻回 503 busy（不排隊、不查資料庫）；跑完的讓出名額。
func TestConcurrentLimit(t *testing.T) {
	r := &fakeReader{block: make(chan struct{}), entered: make(chan struct{}, 4)}
	h := newHandler(t, r, 600, nil, nil)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Go(func() { codes[i], _ = get(t, h, "/gm/v1/matches?player="+player) })
	}
	<-r.entered
	<-r.entered
	if code, body := get(t, h, "/gm/v1/matches/"+match+"?player="+player); code != http.StatusServiceUnavailable || body["result"] != "busy" {
		t.Errorf("第 3 個要 503 busy，得 %d %v", code, body)
	}
	if r.calls() != 2 {
		t.Errorf("第 3 個不查資料庫，查了 %d 次", r.calls())
	}
	close(r.block)
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Errorf("前兩個要 200，得 %v", codes)
	}
	r.entered = nil
	if code, _ := get(t, h, "/gm/v1/matches?player="+player); code != http.StatusOK {
		t.Errorf("跑完的讓出名額，得 %d", code)
	}
}

// 驗收 ML13：每小時最多 PerHour 次（每個行程一份），到頂回 503 busy、不查資料庫；滿一小時之後的次數不再算。
func TestHourlyLimit(t *testing.T) {
	at := now
	r := &fakeReader{}
	h := newHandler(t, r, 3, func() time.Time { return at }, nil)
	for i := range 3 {
		at = now.Add(time.Duration(i) * time.Minute)
		if code, _ := get(t, h, "/gm/v1/matches?player="+player); code != http.StatusOK {
			t.Fatalf("第 %d 次要 200，得 %d", i+1, code)
		}
	}
	if code, body := get(t, h, "/gm/v1/matches/"+match+"?player="+player); code != http.StatusServiceUnavailable || body["result"] != "busy" {
		t.Errorf("第 4 次要 503 busy，得 %d %v", code, body)
	}
	if r.calls() != 3 {
		t.Errorf("到頂不查資料庫，查了 %d 次", r.calls())
	}
	at = now.Add(time.Hour)
	if code, _ := get(t, h, "/gm/v1/matches?player="+player); code != http.StatusServiceUnavailable {
		t.Errorf("第一次滿一小時的那一刻還算在內，得 %d", code)
	}
	at = now.Add(time.Hour + time.Nanosecond)
	if code, _ := get(t, h, "/gm/v1/matches?player="+player); code != http.StatusOK {
		t.Errorf("第一次滿一小時之後讓出一次，得 %d", code)
	}
	if _, err := gmlookup.New(gmlookup.Config{Reader: r, PerHour: 0, Now: time.Now}); err == nil {
		t.Error("每小時上限 0 要建立失敗")
	}
	if _, err := gmlookup.New(gmlookup.Config{Reader: r, PerHour: 3601, Now: time.Now}); err == nil {
		t.Error("每小時上限超過天花板要建立失敗")
	}
}

// 設計審查建議 4（#308）：整個請求共用一個 2 秒的期限，資料庫那一側（含借連線的等待）卡住就照期限回 503 unavailable，名額讓出。
func TestDeadlineCoversWholeRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &fakeReader{block: make(chan struct{})}
		h := newHandler(t, r, 600, nil, nil)
		start := time.Now()
		code, body := get(t, h, "/gm/v1/matches/"+match+"?player="+player)
		if code != http.StatusServiceUnavailable || body["result"] != "unavailable" {
			t.Errorf("卡住要 503 unavailable，得 %d %v", code, body)
		}
		if d := time.Since(start); d != gmlookup.QueryTimeout || gmlookup.QueryTimeout != 2*time.Second {
			t.Errorf("要在 2 秒放棄，得 %v", d)
		}
		close(r.block)
		for range 2 {
			if code, _ := get(t, h, "/gm/v1/matches?player="+player); code != http.StatusOK {
				t.Errorf("逾時的請求要讓出名額，得 %d", code)
			}
		}
	})
}

// shape 把 JSON 值換成鍵與型別的形狀：物件是排好的鍵與每個鍵的形狀，陣列取第一個元素，其他是型別名。
func shape(v any) string {
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+":"+shape(x[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case []any:
		if len(x) == 0 {
			return "[]"
		}
		return "[" + shape(x[0]) + "]"
	case string:
		return "string"
	case float64:
		return "number"
	}
	return fmt.Sprintf("%T", v)
}

// 驗收 ML12：回應的鍵與型別逐欄對照 platform/gm/testdata/matchlink_examples.json（GM 轉接器只認這些形狀），
// 沒有名稱、建立時間、演練欄位、種子、其他座位；失敗的狀態碼與 result 代碼都在樣例上。
func TestShapesMatchExamples(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "platform", "gm", "testdata", "matchlink_examples.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ex struct {
		Cases []struct {
			Status int            `json:"status"`
			Reply  map[string]any `json:"reply"`
			Result string         `json:"result"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &ex); err != nil {
		t.Fatal(err)
	}
	shapes := map[string]map[string]bool{}
	for _, c := range ex.Cases {
		kind := c.Result
		if kind != "page" && kind != "detail" {
			kind = fmt.Sprintf("%d %s", c.Status, c.Result)
		}
		if shapes[kind] == nil {
			shapes[kind] = map[string]bool{}
		}
		shapes[kind][shape(c.Reply)] = true
	}
	r := &fakeReader{page: []store.GMSeat{seat(match, 1797390765123), seat(uuidN(1), 1797372067000)}, detail: detailOf(3)}
	h := newHandler(t, r, 600, nil, nil)
	check := func(kind, target string) {
		t.Helper()
		code, body := get(t, h, target)
		if kind == "page" || kind == "detail" {
			if code != http.StatusOK || !shapes[kind][shape(body)] {
				t.Errorf("%s：形狀 %s 不在樣例上（%v）", kind, shape(body), slices.Sorted(maps.Keys(shapes[kind])))
			}
			return
		}
		if got := fmt.Sprintf("%d %s", code, body["result"]); got != kind || !shapes[kind][shape(body)] {
			t.Errorf("%s：得 %s %s", kind, got, shape(body))
		}
	}
	check("page", "/gm/v1/matches?player="+player)
	r.page = append(r.page, make([]store.GMSeat, 49)...)
	for i := range r.page {
		r.page[i] = seat(uuidN(100-i), 1797390765123-int64(i))
	}
	check("page", "/gm/v1/matches?player="+player)
	r.page = nil
	check("page", "/gm/v1/matches?player="+player)
	check("detail", "/gm/v1/matches/"+match+"?player="+player)
	r.detail = detailOf(0)
	check("detail", "/gm/v1/matches/"+match+"?player="+player)
	check("400 invalid", "/gm/v1/matches?player=..")
	r.err = store.ErrNotFound
	check("404 not_found", "/gm/v1/matches/"+match+"?player="+player)
	r.err = errors.New("x")
	check("503 unavailable", "/gm/v1/matches?player="+player)
	busy := newHandler(t, &fakeReader{}, 1, nil, nil)
	get(t, busy, "/gm/v1/matches?player="+player)
	h = busy
	check("503 busy", "/gm/v1/matches?player="+player)
}

// protocol.md §9「日誌」：每次查詢記一筆 Info（路由、玩家編號、範圍或局號、回了幾筆、耗時），不記回應的數字。
func TestLogsEachLookup(t *testing.T) {
	var logs bytes.Buffer
	r := &fakeReader{page: []store.GMSeat{seat(match, 1797390765123)}}
	h := newHandler(t, r, 600, nil, &logs)
	get(t, h, "/gm/v1/matches?player="+player+"&from=2026-12-12&to=2026-12-16")
	var rec map[string]any
	if err := json.Unmarshal(logs.Bytes(), &rec); err != nil {
		t.Fatalf("一次查詢一筆日誌：%q", logs.String())
	}
	if rec["level"] != "INFO" || rec["route"] != "matches" || rec["player"] != player || rec["from"] != "2026-12-12" || rec["to"] != "2026-12-16" || rec["rows"] != float64(1) {
		t.Errorf("日誌：%v", rec)
	}
	if _, ok := rec["duration_ms"]; !ok {
		t.Errorf("日誌要有耗時：%v", rec)
	}
	for _, n := range []string{"1840", "1325", "2400", "2725"} {
		if strings.Contains(logs.String(), n) {
			t.Errorf("日誌不記回應的數字，出現 %s：%s", n, logs.String())
		}
	}
}
