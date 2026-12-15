package settle

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// budget 是測試用的 GM 上限（AdjustBudget）：單筆與合計，不看時間；keys 是還能記幾把新鍵（-1 = 不限）。
type budget struct {
	mu                   sync.Mutex
	perAdjust, perWindow int64
	sum                  int64
	keys                 int
	took                 int // TakeKey 被呼叫的次數
}

func newBudget(perAdjust, perWindow int64) *budget {
	return &budget{perAdjust: perAdjust, perWindow: perWindow, keys: -1}
}

func (b *budget) Allow(abs int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return abs <= b.perAdjust && b.sum+abs <= b.perWindow
}

func (b *budget) Spend(abs int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sum += abs
}

func (b *budget) TakeKey() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.took++
	if b.keys == 0 {
		return false
	}
	if b.keys > 0 {
		b.keys--
	}
	return true
}

// adjusterFor 建管 w 這一款（款式 id test）的 GM 調整；另有一款空的 other（同一個鍵換一款的案例用）。
func adjusterFor(w *world, maxKeys int) *Adjuster {
	return NewAdjuster(map[string]Store{"test": w.store, "other": NewMemory(64)}, maxKeys, w.clock)
}

func adj(key, player string, amount int64) Adjustment {
	return Adjustment{Key: key, Title: "test", Player: player, Amount: amount, Note: "測試"}
}

// 驗收 c-slots-gm-link G2、G8（game-rules §6「GM 調整」）：判斷順序是沒有帳戶、超過上限、餘額不足、超過餘額上限；
// 四種拒絕都是這個鍵的確定結果：情況變了（開了戶、上限放寬、餘額夠了）同內容重送也不會晚一步生效，換內容是衝突。
// 生效的重送回當時的餘額，之後的轉輪改變餘額也一樣；同一個鍵換一款也是衝突（鍵是整款遊戲一份）。
func TestAdjustOrderAndFinality(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", nil)
	a := adjusterFor(w, MaxAdjustKeys)
	caps := newBudget(1_000, 1_500)

	// 沒有帳戶排在最前：同時超過上限也回沒有帳戶；之後開了戶，同內容重送仍是沒有帳戶，帳戶不是 GM 開的。
	if _, err := a.Adjust(ctx, adj("k-none", "p", 5_000), caps); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("沒有帳戶：%v", err)
	}
	w.enter(t, "p")
	if _, err := a.Adjust(ctx, adj("k-none", "p", 5_000), caps); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("開戶之後重送：%v，應仍是沒有帳戶", err)
	}
	if got := w.state(t, "p").Account.Balance; got != OpeningGrant {
		t.Fatalf("被拒的調整動了餘額：%d", got)
	}

	// 超過上限排在餘額不足之前：扣回 6,000 同時超過單筆上限與錢包，回超過上限。
	if _, err := a.Adjust(ctx, adj("k-cap", "p", -6_000), caps); !errors.Is(err, ErrCap) {
		t.Fatalf("單筆超過上限：%v", err)
	}
	caps.perAdjust = 1 << 40
	caps.perWindow = 1 << 41
	if _, err := a.Adjust(ctx, adj("k-cap", "p", -6_000), caps); !errors.Is(err, ErrCap) {
		t.Fatalf("上限放寬之後重送：%v，應仍是超過上限", err)
	}
	if _, err := a.Adjust(ctx, adj("k-cap", "p", -5), caps); !errors.Is(err, ErrKeyConflict) {
		t.Fatalf("同鍵換內容：%v", err)
	}
	if caps.sum != 0 {
		t.Fatalf("被拒的調整算進了合計：%d", caps.sum)
	}

	// 餘額不足：只看錢包；之後補了錢，同內容重送仍是餘額不足。
	if _, err := a.Adjust(ctx, adj("k-short", "p", -(OpeningGrant+1)), caps); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("扣回超過錢包：%v", err)
	}
	if _, err := a.Adjust(ctx, adj("k-top", "p", 10), caps); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Adjust(ctx, adj("k-short", "p", -(OpeningGrant+1)), caps); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("補了錢之後重送：%v，應仍是餘額不足", err)
	}

	// 超過餘額上限：補發之後超過 MaxAdjustedBalance；扣回不看上限。
	if _, err := a.Adjust(ctx, adj("k-limit", "p", MaxAdjustedBalance), nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("補發後超過餘額上限：%v", err)
	}
	if _, err := a.Adjust(ctx, adj("k-fill", "p", MaxAdjustedBalance-OpeningGrant-10), nil); err != nil {
		t.Fatalf("補到剛好等於上限：%v", err)
	}
	if _, err := a.Adjust(ctx, adj("k-back", "p", -1), nil); err != nil {
		t.Fatalf("在上限上扣回：%v", err)
	}

	// 生效的重送回當時的餘額，之後轉了一局也一樣；同一個鍵換一款是衝突。
	bal, err := a.Adjust(ctx, adj("k-top", "p", 10), caps)
	if err != nil || bal != OpeningGrant+10 {
		t.Fatalf("生效的重送：%d %v，應為 %d", bal, err, OpeningGrant+10)
	}
	other := adj("k-top", "p", 10)
	other.Title = "other"
	if _, err := a.Adjust(ctx, other, caps); !errors.Is(err, ErrKeyConflict) {
		t.Fatalf("同一個鍵換一款：%v，應為衝突", err)
	}
	if got, err := a.Balance(ctx, "test", "p"); err != nil || got != MaxAdjustedBalance-1 {
		t.Fatalf("查餘額：%d %v", got, err)
	}
}

// 驗收 G7、G8：款式不存在是內容不合規定（GM 線的約定：400 invalid，不是結果不明）：不留紀錄、不碰上限也不拿新鍵的名額，
// 同一個鍵之後送到存在的款式照常生效；查不存在的款式也是內容不合規定。沒來過的玩家查餘額是 0。
func TestAdjustUnknownTitle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", nil)
	a := adjusterFor(w, MaxAdjustKeys)
	w.enter(t, "p")
	caps := newBudget(1_000, 1_000)
	x := adj("k1", "p", 10)
	x.Title = "no-such-title"
	for range 2 {
		if _, err := a.Adjust(ctx, x, caps); !errors.Is(err, ErrAdjustInvalid) {
			t.Fatalf("款式不存在：%v，應為內容不合規定", err)
		}
	}
	if caps.took != 0 || caps.sum != 0 {
		t.Fatalf("款式不存在不該拿新鍵的名額或算進上限：拿了 %d 把、合計 %d", caps.took, caps.sum)
	}
	if bal, err := a.Adjust(ctx, adj("k1", "p", 10), caps); err != nil || bal != OpeningGrant+10 {
		t.Fatalf("同一個鍵送到存在的款式：%d %v", bal, err)
	}
	if _, err := a.Balance(ctx, "no-such-title", "p"); !errors.Is(err, ErrAdjustInvalid) {
		t.Fatalf("查不存在的款式：%v，應為內容不合規定", err)
	}
	if got, err := a.Balance(ctx, "test", "never-seen"); err != nil || got != 0 {
		t.Fatalf("查沒來過的玩家：%d %v，應為 0", got, err)
	}
}

// 驗收 G8：內容不合規定不留紀錄、不碰上限也不拿新鍵的名額，同一個鍵之後送合法的內容照常生效。
func TestAdjustInvalidLeavesNoRecord(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", nil)
	a := adjusterFor(w, MaxAdjustKeys)
	w.enter(t, "p")
	caps := newBudget(1_000, 1_000)
	bad := []Adjustment{
		{Key: "k", Title: "test", Player: "p", Amount: 0, Note: "金額 0"},
		{Key: "k", Title: "test", Player: "p", Amount: MaxAdjustAmount + 1, Note: "太大"},
		{Key: "k", Title: "test", Player: "p", Amount: -MaxAdjustAmount - 1, Note: "太小"},
		{Key: "k", Title: "test", Player: "p", Amount: 1, Note: ""},
		{Key: "k", Title: "test", Player: "p", Amount: 1, Note: " \t\n"},
		{Key: "k", Title: "test", Player: "p", Amount: 1, Note: strings.Repeat("x", MaxNoteBytes+1)},
		{Key: "k", Title: "test", Player: "p", Amount: 1, Note: "\xff"},
		{Key: "gm/k", Title: "test", Player: "p", Amount: 1, Note: "n"},
		{Key: "", Title: "test", Player: "p", Amount: 1, Note: "n"},
		{Key: strings.Repeat("k", MaxAdjustKeyBytes+1), Title: "test", Player: "p", Amount: 1, Note: "n"},
		{Key: "k", Title: "", Player: "p", Amount: 1, Note: "n"},
		{Key: "k", Title: "test", Player: "", Amount: 1, Note: "n"},
		{Key: "k", Title: "test", Player: "p/q", Amount: 1, Note: "n"},
	}
	for _, x := range bad {
		if _, err := a.Adjust(ctx, x, caps); !errors.Is(err, ErrAdjustInvalid) {
			t.Fatalf("%+v：%v，應為內容不合規定", x, err)
		}
	}
	if caps.took != 0 || caps.sum != 0 {
		t.Fatalf("不合規定的調整拿了名額 %d、算進合計 %d", caps.took, caps.sum)
	}
	if bal, err := a.Adjust(ctx, adj("k", "p", 1), caps); err != nil || bal != OpeningGrant+1 {
		t.Fatalf("同一個鍵送合法的內容：%d %v", bal, err)
	}
}

// 驗收 G8：GM 鍵不跟著玩家被移出儲存：玩家被移除、再進來拿到新的開戶發放之後，舊的 GM 鍵重送回原結果、不再生效一次。
func TestAdjustSurvivesEviction(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", NewMemory(8))
	a := adjusterFor(w, MaxAdjustKeys)
	w.enter(t, "p")
	if bal, err := a.Adjust(ctx, adj("k1", "p", 700), nil); err != nil || bal != OpeningGrant+700 {
		t.Fatalf("補發：%d %v", bal, err)
	}
	for i := range 20 { // 灌別的玩家，把 p 擠出儲存
		w.enter(t, fmt.Sprint("q", i))
	}
	if got := w.state(t, "p").Account.Balance; got != OpeningGrant {
		t.Fatalf("p 應該已被移除、重新開戶，餘額 %d", got)
	}
	if bal, err := a.Adjust(ctx, adj("k1", "p", 700), nil); err != nil || bal != OpeningGrant+700 {
		t.Fatalf("移除後重送：%d %v，應回原結果", bal, err)
	}
	if got := w.state(t, "p").Account.Balance; got != OpeningGrant {
		t.Fatalf("移除後重送又生效了一次：餘額 %d", got)
	}
}

// 驗收 G8：記住結果的 GM 鍵有上界：滿了，新的鍵回帳本已滿、不留紀錄、帳不動；已記住的鍵照樣回原結果。
func TestAdjustKeysBounded(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", nil)
	a := adjusterFor(w, 2)
	w.enter(t, "p")
	if _, err := a.Adjust(ctx, adj("k1", "p", 1), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Adjust(ctx, adj("k2", "nobody", 1), nil); !errors.Is(err, ErrNoAccount) {
		t.Fatal(err) // 被拒的也佔一格
	}
	if _, err := a.Adjust(ctx, adj("k3", "p", 1), nil); !errors.Is(err, ErrFull) {
		t.Fatalf("記滿之後的新鍵：%v", err)
	}
	if got := w.state(t, "p").Account.Balance; got != OpeningGrant+1 {
		t.Fatalf("記滿之後帳動了：%d", got)
	}
	if bal, err := a.Adjust(ctx, adj("k1", "p", 1), nil); err != nil || bal != OpeningGrant+1 {
		t.Fatalf("已記住的鍵：%d %v", bal, err)
	}
	if s := a.Stats(); s.FullKeys != 1 {
		t.Fatalf("記滿而拒絕的次數 %d", s.FullKeys)
	}
}

// 驗收 G8：新鍵的名額（AdjustBudget.TakeKey）在留紀錄之前拿：拿不到回太頻繁、不留紀錄，同一個鍵之後照常判斷；
// 被拒的鍵也拿名額，重送已有的鍵不拿。
func TestAdjustKeyBudget(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := newWorld(t, "v1", nil)
	a := adjusterFor(w, MaxAdjustKeys)
	w.enter(t, "p")
	caps := newBudget(1_000, 1_000_000)
	caps.keys = 1
	if _, err := a.Adjust(ctx, adj("k1", "nobody", 1), caps); !errors.Is(err, ErrNoAccount) {
		t.Fatal(err)
	}
	if _, err := a.Adjust(ctx, adj("k2", "p", 1), caps); !errors.Is(err, ErrBusy) {
		t.Fatalf("名額用完：%v", err)
	}
	if got := w.state(t, "p").Account.Balance; got != OpeningGrant {
		t.Fatalf("太頻繁卻動了帳：%d", got)
	}
	took := caps.took
	if _, err := a.Adjust(ctx, adj("k1", "nobody", 1), caps); !errors.Is(err, ErrNoAccount) || caps.took != took {
		t.Fatalf("重送已有的鍵：%v，拿名額 %d → %d", err, took, caps.took)
	}
	caps.keys = 1
	if bal, err := a.Adjust(ctx, adj("k2", "p", 1), caps); err != nil || bal != OpeningGrant+1 {
		t.Fatalf("名額回來之後同一個鍵：%d %v", bal, err)
	}
	if s := a.Stats(); s.BusyKeys != 1 {
		t.Fatalf("太頻繁而拒絕的次數 %d", s.BusyKeys)
	}
}

// 驗收 G2：上限每個行程一份、不分款式。兩款同時各送 25 筆單筆上限的調整，生效的合計剛好是時段上限。
func TestAdjustConcurrentAcrossTitles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w1, w2 := newWorld(t, "v1", nil), newWorld(t, "v1", nil)
	a := NewAdjuster(map[string]Store{"t1": w1.store, "t2": w2.store}, MaxAdjustKeys, w1.clock)
	w1.enter(t, "p")
	w2.enter(t, "p")
	caps := newBudget(100, 1_000)
	errs := make([]error, 50)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			x := adj(fmt.Sprint("k", i), "p", 100)
			x.Title = []string{"t1", "t2"}[i%2]
			_, errs[i] = a.Adjust(ctx, x, caps)
		})
	}
	wg.Wait()
	var applied int
	for _, err := range errs {
		switch {
		case err == nil:
			applied++
		case !errors.Is(err, ErrCap):
			t.Fatal(err)
		}
	}
	got := w1.state(t, "p").Account.Balance + w2.state(t, "p").Account.Balance
	if applied != 10 || got != 2*OpeningGrant+1_000 || caps.sum != 1_000 {
		t.Fatalf("生效 %d 筆、兩款合計 %d、上限記了 %d；應為 10 筆、%d、1000", applied, got, caps.sum, 2*OpeningGrant+1_000)
	}
}
