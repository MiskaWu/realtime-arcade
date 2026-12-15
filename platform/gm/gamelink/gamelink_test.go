package gamelink_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gamelink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

const (
	gameID svclink.Identity = "baccarat.arcade-next.internal"
	gmID   svclink.Identity = "gm.arcade-next.internal"
)

var loopEdge = netip.MustParsePrefix("127.0.0.0/24")

// world 是一把專案 CA、幾個遊戲的位子（各一個 svclink 監聽），與指向它們的 GM 呼叫端。
type world struct {
	t     *testing.T
	ca    *svclinktest.CA
	mu    sync.Mutex
	hosts map[string]netip.AddrPort // 位子別名 → 位址；測試可以換（遊戲重開到別的位址）
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{t: t, ca: svclinktest.NewCA(t), hosts: map[string]netip.AddrPort{}}
}

// game 在 127.0.0.1 上開一個位子（slot），掛遊戲 GM 監聽的兩個端點；addr 不是零值時綁那個位址（測同一個位址重開）。
func (w *world) game(slot string, bundle *svclink.Bundle, h http.Handler, addr netip.AddrPort) *svclink.Server {
	w.t.Helper()
	if bundle == nil {
		bundle = w.ca.Bundle(w.t, gameID, svclink.RoleServer)
	}
	if !addr.IsValid() {
		addr = netip.MustParseAddrPort("127.0.0.1:0")
	}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: bundle, Addr: addr, Edge: loopEdge, Caller: gmID, Scope: svclink.ScopeControl(),
		Slot: slot, PerSource: 4, Now: svclinktest.Now,
	},
		svclink.Read("GET "+gamelink.Root.Balance(), svclink.Plain(h)),
		svclink.Write("POST "+gamelink.Root.Adjust(), svclink.Plain(h)),
	)
	if err != nil {
		w.t.Fatalf("開位子 %s：%v", slot, err)
	}
	a, err := s.Start()
	if err != nil {
		w.t.Fatalf("位子 %s 開始收連線：%v", slot, err)
	}
	w.t.Cleanup(func() {
		if c, ok := h.(*counter); ok {
			c.unstall() // 先放開卡著的請求，關位子才不會等它
		}
		_ = s.Shutdown(context.Background())
	})
	w.mu.Lock()
	w.hosts[slot] = netip.MustParseAddrPort(a.String())
	w.mu.Unlock()
	return s
}

// drop 讓位子別名查不到 slot（位子還在跑）：之後重查位子只會找到別的位子。
func (w *world) drop(slot string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.hosts, slot)
}

func (w *world) addr(slot string) netip.AddrPort {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hosts[slot]
}

// client 是 GM 的呼叫端：依序試 slots 的位子別名。等待上限用預設的 10 秒：要「可能已送到」用 counter.stall，不靠逾時（lessons L-1312）。
func (w *world) client(slots ...string) *svclink.Client {
	w.t.Helper()
	c, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: w.ca.Bundle(w.t, gmID, svclink.RoleClient), Server: gameID, Hosts: slots, Port: 1,
		Resolve: func(_ context.Context, host string, _ uint16) ([]netip.AddrPort, error) {
			if a := w.addr(host); a.IsValid() {
				return []netip.AddrPort{a}, nil
			}
			return nil, errors.New("查不到 " + host)
		},
		Now: svclinktest.Now,
	})
	if err != nil {
		w.t.Fatalf("GM 呼叫端：%v", err)
	}
	return c
}

// counter 是記下請求的假遊戲：回 status 與 body。
type counter struct {
	mu      sync.Mutex
	n       int
	keys    []string
	status  int
	body    string
	stallAt int           // 第幾次請求（從 1 起）收到後不回；0 是每次都照常回
	arrived chan struct{} // 不回的那一次請求到了就關上
	release chan struct{} // 關上才放開不回的那一次請求
	once    sync.Once
}

// stall 讓第 n 次請求收到後不回（每個假遊戲只卡一次），直到 unstall。回傳的通道在那一次請求到達時關上：
// 這時請求一定已經送到，測試在這之後取消請求，就得到「可能已送到」，不必等逾時（lessons L-1312）。
func (c *counter) stall(n int) <-chan struct{} {
	arrived := make(chan struct{})
	c.mu.Lock()
	c.stallAt, c.arrived, c.release = n, arrived, make(chan struct{})
	c.mu.Unlock()
	return arrived
}

// unstall 放開卡著的請求，可以重複呼叫。world.game 關位子前一定會呼叫：測試中途失敗也不會卡在關機。
// 不靠請求的 context：處理程式沒讀完本文時，呼叫端斷線不一定會取消它。
func (c *counter) unstall() {
	c.mu.Lock()
	release := c.release
	c.mu.Unlock()
	if release != nil {
		c.once.Do(func() { close(release) })
	}
}

func (c *counter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.n++
	n := c.n
	c.keys = append(c.keys, r.Header.Get(svclink.HeaderIdempotencyKey))
	status, body := c.status, c.body
	stall, arrived, release := n == c.stallAt, c.arrived, c.release
	c.mu.Unlock()
	if stall {
		close(arrived)
		<-release
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (c *counter) calls() (int, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n, append([]string(nil), c.keys...)
}

func applied(balance int) *counter {
	b, _ := json.Marshal(map[string]any{"result": "applied", "balance": balance})
	return &counter{status: http.StatusOK, body: string(b)}
}

// adjustTx 是 GM 核心交給帳本的調整：GM 調整帳戶對一位玩家，兩筆、合計為零。
func adjustTx(t *testing.T, key string, p gm.PlayerID, amount int64, note, pin string) gm.Tx {
	t.Helper()
	wallet, err := gm.PlayerAccount(p)
	if err != nil {
		t.Fatal(err)
	}
	return gm.Tx{
		Key:     "gm/" + key,
		Entries: []gm.Entry{{Account: wallet, Amount: amount}, {Account: gm.AdjustAccount, Amount: -amount}},
		Note:    note, At: svclinktest.Now(), Pin: pin,
	}
}

// examples 是 platform/gm/testdata/gamelink_examples.json：遊戲的端點測試與這裡讀同一份。
type exampleCase struct {
	Name     string          `json:"name"`
	Method   string          `json:"method"`
	Path     string          `json:"path"`
	Key      string          `json:"key"`
	Body     json.RawMessage `json:"body"`
	Status   int             `json:"status"`
	Response json.RawMessage `json:"response"`
}

func loadExamples(t *testing.T) []exampleCase {
	t.Helper()
	b, err := os.ReadFile("../testdata/gamelink_examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		About string          `json:"about"`
		Setup json.RawMessage `json:"setup"`
		Cases []exampleCase   `json:"cases"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		t.Fatalf("樣例的格式變了：%v", err)
	}
	return raw.Cases
}

// wantByResult 是樣例每一種回應在 GM 這側該變成的結果；樣例出現這裡沒有的回應，測試就紅，要先想好它對到什麼。
var wantByResult = map[string]error{
	"applied":      nil,
	"insufficient": gm.ErrLedgerInsufficient,
	"key_conflict": gm.ErrLedgerKeyConflict,
	"no_account":   gm.ErrLedgerNoAccount,
	"limit":        gm.ErrLedgerLimit,
	"cap":          gm.ErrLedgerCap,
	"invalid":      gm.ErrLedgerInvalid,
	"unavailable":  gamelink.ErrUnknown,
	"balance":      nil,
}

// sendable 是轉接器送得出來的調整本文：金額是整數、恰好三個欄位。送不出來的（小數、多的欄位）是給遊戲那側測的。
type sendable struct {
	Player gm.PlayerID `json:"player"`
	Amount int64       `json:"amount"`
	Note   string      `json:"note"`
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	dx, dy := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	dx.UseNumber()
	dy.UseNumber()
	if dx.Decode(&x) != nil || dy.Decode(&y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// 驗收 GL6、GL10：照樣例逐筆：轉接器送出的請求（方法、路徑、冪等鍵、本文）要和樣例一模一樣，收到樣例的回應要變成對的結果。
// 轉接器送不出來的案例跳過，但每一種回應都要至少碰到一次。
func TestExamples(t *testing.T) {
	t.Parallel()
	cases := loadExamples(t)
	var (
		mu  sync.Mutex
		cur exampleCase
	)
	var sent atomic.Int32
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		mu.Lock()
		c := cur
		mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method != c.Method || r.URL.RequestURI() != c.Path:
			t.Errorf("%s：送出 %s %s，樣例是 %s %s", c.Name, r.Method, r.URL.RequestURI(), c.Method, c.Path)
		case r.Header.Get(svclink.HeaderIdempotencyKey) != c.Key:
			t.Errorf("%s：冪等鍵 %q，樣例是 %q", c.Name, r.Header.Get(svclink.HeaderIdempotencyKey), c.Key)
		case c.Body != nil && !jsonEqual(body, c.Body):
			t.Errorf("%s：本文 %s，樣例是 %s", c.Name, body, c.Body)
		case c.Body != nil && r.Header.Get("Content-Type") != "application/json":
			t.Errorf("%s：Content-Type %q", c.Name, r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(c.Status)
		_, _ = w.Write(c.Response)
	})
	w := newWorld(t)
	w.game("a", nil, h, netip.AddrPort{})
	link := gamelink.New(w.client("a"))
	pin, err := link.Pin(t.Context())
	if err != nil {
		t.Fatalf("取位子：%v", err)
	}
	seen := map[string]bool{}
	for _, c := range cases {
		var resp struct {
			Result  string `json:"result"`
			Balance *int64 `json:"balance"`
		}
		if err := json.Unmarshal(c.Response, &resp); err != nil {
			t.Fatalf("%s：回應 %s", c.Name, c.Response)
		}
		kind := resp.Result
		if kind == "" {
			kind = "balance"
		}
		want, known := wantByResult[kind]
		if !known {
			t.Fatalf("%s：樣例的回應 %q 在 GM 這側沒有對照", c.Name, kind)
		}
		mu.Lock()
		cur = c
		mu.Unlock()
		before := sent.Load()
		switch c.Method {
		case http.MethodPost:
			var b sendable
			dec := json.NewDecoder(bytes.NewReader(c.Body))
			dec.DisallowUnknownFields()
			if dec.Decode(&b) != nil {
				continue // 小數、多的欄位：轉接器送不出來
			}
			err := link.Post(t.Context(), adjustTx(t, c.Key, b.Player, b.Amount, b.Note, pin))
			if (want == nil) != (err == nil) || (want != nil && !errors.Is(err, want)) {
				t.Errorf("%s：錯誤 %v，要 %v", c.Name, err, want)
			}
		case http.MethodGet:
			u, _ := url.Parse(c.Path)
			p := u.Query().Get("player")
			if p == "" {
				continue // 轉接器只查玩家帳戶，一定帶玩家
			}
			a, err := gm.PlayerAccount(gm.PlayerID(p))
			if err != nil {
				t.Fatal(err)
			}
			got, err := link.Balance(t.Context(), a)
			if err != nil || resp.Balance == nil || got != *resp.Balance {
				t.Errorf("%s：餘額 %d、%v，要 %v", c.Name, got, err, resp.Balance)
			}
		default:
			t.Fatalf("%s：方法 %s", c.Name, c.Method)
		}
		if sent.Load() != before+1 {
			t.Errorf("%s：送了 %d 次，要一次", c.Name, sent.Load()-before)
		}
		seen[kind] = true
	}
	for kind := range wantByResult {
		if !seen[kind] {
			t.Errorf("樣例裡沒有轉接器送得出來、回 %q 的案例", kind)
		}
	}
}

// 驗收 GL6：不在表上的回應一律是結果不明，不會被當成任何一個確定結果。
func TestUnknownRepliesAreUnknown(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"生效卻沒有餘額":   {http.StatusOK, `{"result":"applied"}`},
		"不認得的代碼":    {http.StatusOK, `{"result":"weird","balance":1}`},
		"狀態碼與代碼不配":  {http.StatusConflict, `{"result":"applied","balance":1}`},
		"確定結果配錯狀態碼": {http.StatusOK, `{"result":"insufficient"}`},
		"多的欄位":      {http.StatusOK, `{"result":"applied","balance":1,"extra":true}`},
		"不是 JSON":   {http.StatusInternalServerError, `oops`},
		"兩段 JSON":   {http.StatusOK, `{"result":"applied","balance":1}{}`},
		"回應太大":      {http.StatusOK, `{"result":"applied","balance":1,"pad":"` + strings.Repeat("x", 8<<10) + `"}`},
		"轉址":        {http.StatusFound, `{"result":"applied","balance":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.game("a", nil, &counter{status: c.status, body: c.body}, netip.AddrPort{})
			link := gamelink.New(w.client("a"))
			pin, err := link.Pin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			err = link.Post(t.Context(), adjustTx(t, "c1", "p1", 100, "補償", pin))
			if !errors.Is(err, gamelink.ErrUnknown) {
				t.Fatalf("錯誤 %v，要結果不明", err)
			}
			for _, sure := range []error{gm.ErrLedgerInsufficient, gm.ErrLedgerKeyConflict, gm.ErrLedgerNoAccount, gm.ErrLedgerLimit, gm.ErrLedgerCap, gm.ErrLedgerInvalid, gm.ErrLedgerTargetChanged} {
				if errors.Is(err, sure) {
					t.Errorf("結果不明的錯誤 %v 也是 %v", err, sure)
				}
			}
		})
	}
}

// 驗收 GL7：冒名的遊戲（別的 CA 簽的同名憑證、同一個 CA 的別款遊戲）握手就失敗，請求沒送出去。
func TestImpostorGameGetsNothing(t *testing.T) {
	t.Parallel()
	for name, bundle := range map[string]func(w *world) *svclink.Bundle{
		"別的 CA 簽的同名伺服器": func(*world) *svclink.Bundle {
			return svclinktest.NewCA(t).Bundle(t, gameID, svclink.RoleServer)
		},
		"同一個 CA 的別款遊戲": func(w *world) *svclink.Bundle {
			return w.ca.Bundle(t, "slots.arcade-next.internal", svclink.RoleServer)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			h := applied(100)
			w.game("a", bundle(w), h, netip.AddrPort{})
			link := gamelink.New(w.client("a"))
			if _, err := link.Pin(t.Context()); !errors.Is(err, svclink.ErrNotDelivered) {
				t.Errorf("取位子 %v，要沒送到", err)
			}
			wallet, _ := gm.PlayerAccount("p1")
			if _, err := link.Balance(t.Context(), wallet); !errors.Is(err, gamelink.ErrUnknown) {
				t.Errorf("查餘額 %v，要結果不明", err)
			}
			if n, _ := h.calls(); n != 0 {
				t.Errorf("冒名的遊戲收到 %d 個請求", n)
			}
		})
	}
}

// 驗收 GL8：可能已送到時回結果不明；重送用同一個冪等鍵打回同一個位子，另一個位子一次都沒收到。
// 先後由事件決定、不靠時間（lessons L-1312）：取位子時只開了 a，標記一定是 a；位子 a 收到第一次寫入之後 GM 才放棄等待，
// 所以一定是「可能已送到」。舊版靠 300 毫秒的等待上限同時做這兩件事，負載高時 a 的握手超過分到的一半，就先找到 b。
func TestMaybeDeliveredRetriesSameSlot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	a := applied(1100)
	arrived := a.stall(1)
	w.game("a", nil, a, netip.AddrPort{})
	link := gamelink.New(w.client("a", "b"))
	pin, err := link.Pin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pin, "a/") {
		t.Fatalf("位子標記 %q，要是 a", pin)
	}
	b := applied(1100)
	w.game("b", nil, b, netip.AddrPort{}) // 從這裡起重查位子查得到 b
	tx := adjustTx(t, "c1", "p1", 100, "補償", pin)
	ctx, giveUp := context.WithCancel(t.Context())
	go func() {
		<-arrived
		giveUp()
	}()
	err = link.Post(ctx, tx)
	giveUp()
	a.unstall() // GM 已經放棄，第一次請求回什麼都沒人收
	if !errors.Is(err, gamelink.ErrUnknown) || !errors.Is(err, svclink.ErrMaybeDelivered) {
		t.Fatalf("送到之後放棄等待，錯誤 %v，要結果不明（可能已送到）", err)
	}
	w.drop("a") // 現在重查位子只找得到 b；重送照樣要打回取標記時連到的 a
	if err := link.Post(t.Context(), tx); err != nil {
		t.Fatalf("重送：%v", err)
	}
	if n, keys := a.calls(); n != 2 || keys[0] != "c1" || keys[1] != "c1" {
		t.Errorf("位子 a 收到 %d 次、鍵 %v，要兩次、同一個鍵 c1", n, keys)
	}
	if n, _ := b.calls(); n != 0 {
		t.Errorf("位子 b 收到 %d 次，寫入不該換位子", n)
	}
}

// 驗收 GL8：GM 重開（新的轉接器、沒有快取）後重查位子：位子與開機編號都相同才送。
func TestRestartedGMChecksTarget(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := applied(1100)
	w.game("a", nil, h, netip.AddrPort{})
	c := w.client("a")
	pin, err := gamelink.New(c).Pin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := gamelink.New(c).Post(t.Context(), adjustTx(t, "c1", "p1", 100, "補償", pin)); err != nil {
		t.Fatalf("GM 重開後重送：%v", err)
	}
	if n, _ := h.calls(); n != 1 {
		t.Errorf("遊戲收到 %d 次，要一次", n)
	}
}

// 驗收 GL4、GL8：遊戲重開過（同一個位子、新的開機編號）：三種情況都回換了位子，新的遊戲行程一次都沒收到寫入。
//   - 轉接器有快取、遊戲重開到別的位址：舊位址連不上（沒送到），重查位子發現開機編號變了。
//   - 轉接器有快取、遊戲重開在同一個位址：遊戲照前置條件回 412。
//   - GM 也重開了（沒有快取）：重查位子就發現，不送。
func TestRestartedGameIsTargetChanged(t *testing.T) {
	t.Parallel()
	for name, sameAddr := range map[string]bool{"重開到別的位址": false, "重開在同一個位址": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			old := w.game("a", nil, applied(1100), netip.AddrPort{})
			c := w.client("a")
			link := gamelink.New(c)
			pin, err := link.Pin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			at := w.addr("a")
			if err := old.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			fresh := applied(1100)
			reuse := netip.AddrPort{}
			if sameAddr {
				reuse = at
			}
			w.game("a", nil, fresh, reuse)
			tx := adjustTx(t, "c1", "p1", 100, "補償", pin)
			if err := link.Post(t.Context(), tx); !errors.Is(err, gm.ErrLedgerTargetChanged) {
				t.Errorf("有快取：錯誤 %v，要換了位子", err)
			}
			if err := gamelink.New(c).Post(t.Context(), tx); !errors.Is(err, gm.ErrLedgerTargetChanged) {
				t.Errorf("GM 也重開：錯誤 %v，要換了位子", err)
			}
			if n, _ := fresh.calls(); n != 0 {
				t.Errorf("新的遊戲行程收到 %d 個寫入", n)
			}
		})
	}
}

// 驗收 GL9：只送「GM 調整帳戶對一位玩家」的兩筆調整；冪等鍵是去掉 gm/ 的編號。其他交易與沒有位子標記的交易不送出。
func TestOnlyAdjustTransactionsAreSent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := applied(1100)
	w.game("a", nil, h, netip.AddrPort{})
	link := gamelink.New(w.client("a"))
	pin, err := link.Pin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := gm.PlayerAccount("p2")
	good := adjustTx(t, "c1", "p1", 100, "補償", pin)
	with := func(f func(*gm.Tx)) gm.Tx {
		tx := good
		tx.Entries = append([]gm.Entry(nil), good.Entries...)
		f(&tx)
		return tx
	}
	for name, c := range map[string]struct {
		tx   gm.Tx
		want error
	}{
		"鍵不是 gm/ 開頭":   {with(func(tx *gm.Tx) { tx.Key = "c1" }), gm.ErrLedgerInvalid},
		"鍵含空白":         {with(func(tx *gm.Tx) { tx.Key = "gm/c 1" }), gm.ErrLedgerInvalid},
		"鍵超過 128 字":    {with(func(tx *gm.Tx) { tx.Key = "gm/" + strings.Repeat("c", 129) }), gm.ErrLedgerInvalid},
		"三筆分錄":         {with(func(tx *gm.Tx) { tx.Entries = append(tx.Entries, gm.Entry{Account: p2, Amount: 0}) }), gm.ErrLedgerInvalid},
		"兩位玩家":         {with(func(tx *gm.Tx) { tx.Entries[1].Account = p2 }), gm.ErrLedgerInvalid},
		"不是 GM 調整帳戶":   {with(func(tx *gm.Tx) { tx.Entries[1].Account = gm.SystemAccount("house") }), gm.ErrLedgerInvalid},
		"合計不為零":        {with(func(tx *gm.Tx) { tx.Entries[1].Amount = -99 }), gm.ErrLedgerInvalid},
		"玩家帳戶格式不對":     {with(func(tx *gm.Tx) { tx.Entries[0].Account = "player/a b" }), gm.ErrLedgerInvalid},
		"沒有位子標記":       {with(func(tx *gm.Tx) { tx.Pin = "" }), gm.ErrLedgerTargetChanged},
		"位子標記不是這個轉接器的": {with(func(tx *gm.Tx) { tx.Pin = "a" }), gm.ErrLedgerTargetChanged},
	} {
		if err := link.Post(t.Context(), c.tx); !errors.Is(err, c.want) {
			t.Errorf("%s：錯誤 %v，要 %v", name, err, c.want)
		}
	}
	if n, _ := h.calls(); n != 0 {
		t.Fatalf("不合格的交易送出了 %d 次", n)
	}
	if err := link.Post(t.Context(), good); err != nil {
		t.Fatalf("合格的調整：%v", err)
	}
	if n, keys := h.calls(); n != 1 || keys[0] != "c1" {
		t.Errorf("送了 %d 次、鍵 %v，要一次、鍵 c1", n, keys)
	}
}

// 驗收 GL10：只查得到玩家帳戶，系統帳戶不送出。
func TestBalanceOnlyForPlayers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h := &counter{status: http.StatusOK, body: `{"balance":5}`}
	w.game("a", nil, h, netip.AddrPort{})
	link := gamelink.New(w.client("a"))
	for _, a := range []gm.Account{gm.AdjustAccount, "player/", "player/a b", "p1"} {
		if _, err := link.Balance(t.Context(), a); !errors.Is(err, gm.ErrLedgerInvalid) {
			t.Errorf("查 %q：錯誤 %v，要內容不合規定", a, err)
		}
	}
	if n, _ := h.calls(); n != 0 {
		t.Errorf("不是玩家的帳戶送出了 %d 次", n)
	}
}

// 驗收 S3（g-gm-slots-link）：路徑根。只有一本帳的遊戲在 /gm/v1；有款式的遊戲每一款在 /gm/v1/titles/<款式>；款式不合格式建不出路徑根。
func TestBases(t *testing.T) {
	t.Parallel()
	if gamelink.Root.Adjust() != "/gm/v1/adjust" || gamelink.Root.Balance() != "/gm/v1/balance" {
		t.Errorf("Root 是 %s、%s", gamelink.Root.Adjust(), gamelink.Root.Balance())
	}
	b, err := gamelink.Title("neon-orchard")
	if err != nil || b.Adjust() != "/gm/v1/titles/neon-orchard/adjust" || b.Balance() != "/gm/v1/titles/neon-orchard/balance" {
		t.Errorf("neon-orchard：%s、%s、%v", b.Adjust(), b.Balance(), err)
	}
	for _, bad := range []string{"", "Neon", "neon/orchard", "..", "neon-", "-neon", "neon--x", "neon orchard", "neon_orchard", "neon%2forchard", strings.Repeat("a", 65)} {
		if _, err := gamelink.Title(bad); !errors.Is(err, gamelink.ErrTitle) {
			t.Errorf("款式 %q：%v，要 ErrTitle", bad, err)
		}
	}
}

// 驗收 S3、S5（g-gm-slots-link）：一款的轉接器只打那一款的路徑：同一個遊戲行程掛著兩款，取位子、調整、查餘額都不會打到另一款。
func TestTitleLedgerUsesItsPaths(t *testing.T) {
	t.Parallel()
	ca := svclinktest.NewCA(t)
	type title struct{ adjust, balance *counter }
	books := map[string]title{
		"neon-orchard": {applied(1100), &counter{status: http.StatusOK, body: `{"balance":1100}`}},
		"neon-quarry":  {applied(2200), &counter{status: http.StatusOK, body: `{"balance":2200}`}},
	}
	routes := make([]svclink.Route, 0, 2*len(books))
	for id, h := range books {
		b, err := gamelink.Title(id)
		if err != nil {
			t.Fatal(err)
		}
		routes = append(routes, svclink.Read("GET "+b.Balance(), svclink.Plain(h.balance)), svclink.Write("POST "+b.Adjust(), svclink.Plain(h.adjust)))
	}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, gameID, svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"), Edge: loopEdge,
		Caller: gmID, Scope: svclink.ScopeControl(), Slot: "a", PerSource: 4, Now: svclinktest.Now,
	}, routes...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	c, err := svclink.NewClient(svclink.ClientConfig{
		Bundle: ca.Bundle(t, gmID, svclink.RoleClient), Server: gameID, Hosts: []string{"a"}, Port: 1,
		Resolve: func(context.Context, string, uint16) ([]netip.AddrPort, error) {
			return []netip.AddrPort{netip.MustParseAddrPort(addr.String())}, nil
		},
		Now: svclinktest.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	base, err := gamelink.Title("neon-orchard")
	if err != nil {
		t.Fatal(err)
	}
	link := gamelink.NewAt(c, base)
	pin, err := link.Pin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := link.Post(t.Context(), adjustTx(t, "c1", "p1", 100, "補償", pin)); err != nil {
		t.Fatalf("調整：%v", err)
	}
	wallet, _ := gm.PlayerAccount("p1")
	if bal, err := link.Balance(t.Context(), wallet); err != nil || bal != 1100 {
		t.Fatalf("查餘額 %d %v，要霓虹果園的 1100", bal, err)
	}
	if n, keys := books["neon-orchard"].adjust.calls(); n != 1 || keys[0] != "c1" {
		t.Errorf("霓虹果園收到 %d 次調整、鍵 %v，要一次、鍵 c1", n, keys)
	}
	if n, _ := books["neon-orchard"].balance.calls(); n != 1 {
		t.Errorf("霓虹果園收到 %d 次查餘額，要一次", n)
	}
	for _, c := range []*counter{books["neon-quarry"].adjust, books["neon-quarry"].balance} {
		if n, _ := c.calls(); n != 0 {
			t.Errorf("霓虹礦坑收到 %d 次，要一次都沒有", n)
		}
	}
}
