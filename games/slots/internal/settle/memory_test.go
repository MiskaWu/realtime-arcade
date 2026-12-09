package settle

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// stored 是儲存裡實際存了多少筆：每位玩家本身、每一局、每一個揭露的種子、每 forgottenPerUnit 個記住的局號。上限要管的就是這些。
func stored(m *Memory) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.players {
		n += 1 + len(p.order) + len(p.revealed) + (len(p.forgotten)+forgottenPerUnit-1)/forgottenPerUnit
		for _, r := range p.rounds {
			n += len(r.Subs)
		}
	}
	return n
}

// checkAccounting：計數等於實際存的筆數，而且不超過上限。計數少算的話，上限永遠不會觸發移除。
func checkAccounting(t *testing.T, m *Memory) {
	t.Helper()
	got := stored(m)
	m.mu.Lock()
	used, limit := m.used, m.limit
	m.mu.Unlock()
	if used != got || got > limit {
		t.Fatalf("計數 %d，實際存了 %d 筆，上限 %d", used, got, limit)
	}
}

// activate 換一次種子；先把時鐘往前撥，避開每分鐘的次數上限。
func (w *world) activate(t *testing.T, player string) {
	t.Helper()
	w.advance(13 * time.Second)
	if _, err := w.Activate(t.Context(), player, "client", w.state(t, player).Account.Pending.Commit); err != nil {
		t.Fatal(err)
	}
}

// 資安審查 M1：一直換種子、不下注，不能讓儲存長大。沒有局的種子期揭露了也沒有東西要驗算，不必存。
func TestSeedChurnWithoutSpinsStoresNothing(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(1<<20))
	w.enter(t, "churn")
	for range 10_000 {
		w.activate(t, "churn")
	}
	if n := stored(w.store); n != 1 {
		t.Fatalf("換了一萬次種子、沒有下注，儲存裡有 %d 筆（只該有玩家本身）", n)
	}
	checkAccounting(t, w.store)
}

// 有局的種子期要留著揭露的種子（紀錄頁驗算要用），所以也要算進上限：多位玩家邊轉邊換，計數始終等於實際筆數、不超過上限。
func TestMemoryCountsRevealedSeeds(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(60))
	for i := range 40 {
		player := fmt.Sprintf("p%02d", i)
		w.enter(t, player)
		for n := range 5 {
			w.spin(t, player, n, 1)
			w.ack(t, player, n)
			w.activate(t, player)
			checkAccounting(t, w.store)
		}
	}
	// 留下來的人，紀錄頁照樣拿得到每一局所屬種子期揭露的種子。
	rows, err := w.History(t.Context(), "p39", MaxHistory)
	if err != nil || len(rows) != 5 {
		t.Fatalf("最後一位的紀錄：%d 筆，%v", len(rows), err)
	}
	for _, r := range rows {
		if r.Seed == nil {
			t.Fatalf("第 %s 局的種子期已結束，紀錄卻沒有揭露的種子", r.Round.ID)
		}
	}
}

// 子局也算筆數（engine.md §10 第 2 項）：上限是照「一筆約 1 KB」訂的，一局 25 轉免費遊戲的紀錄約是一般局的十幾倍，
// 只照局數算的話，全部都是大局時會超出容器的預算。多位玩家一直轉（有觸發、有修剪、有移除），計數始終等於實際筆數、不超過上限。
func TestMemoryCountsSubSpins(t *testing.T) {
	store := NewMemory(400) // 一位玩家最多 1 + 50 局 + 100 轉；6 位會超過，中間要移除
	s, err := New(Config{
		Versions:  []Version{testVersion("v1", 1)},
		Machines:  []*sim.Machine{testMachineWith(t, "v1", 1, tripleStep{}, bonusStep{})},
		Effective: "v1", LineBets: []int64{1, 2, 5, 10}, Fair: &fakeFair{},
		Store: store, Now: func() time.Time { return time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Service: s, store: store}
	triggered := 0
	for i := range 6 {
		player := fmt.Sprintf("p%d", i)
		w.enter(t, player)
		for n := range MaxHistory + 10 {
			r := w.spin(t, player, n, 1)
			if len(r.Subs) > 0 {
				triggered++
			}
			w.ack(t, player, n)
			checkAccounting(t, w.store)
		}
	}
	if triggered < 20 {
		t.Fatalf("只觸發 %d 局，沒有涵蓋到子局", triggered)
	}
}

// 「能不能玩」審查建議：一位玩家一直轉，存的局數不能跟著長大（移除不會動正在寫的人，上限擋不住他）。
// 紀錄頁最多看 MaxHistory 局、重送與確認只碰最近一局，所以每位玩家只留最近 MaxHistory 局；
// 移掉的局的分錄併起來，帳照樣平；所屬種子期已經沒有局的揭露種子也一起移掉。
func TestMemoryKeepsOnlyTheLatestRounds(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(1<<20))
	w.enter(t, "heavy")
	const total = 4*MaxHistory + 7
	for n := range total {
		w.spin(t, "heavy", n, 1)
		w.ack(t, "heavy", n)
		if n%10 == 9 {
			w.activate(t, "heavy")
		}
		checkAccounting(t, w.store)
	}
	if n := stored(w.store); n > 1+2*MaxHistory {
		t.Fatalf("轉了 %d 局，存了 %d 筆", total, n)
	}

	rows, err := w.History(t.Context(), "heavy", MaxHistory)
	if err != nil || len(rows) != MaxHistory || rows[0].Round.ID != rid(total-1) || rows[MaxHistory-1].Round.ID != rid(total-MaxHistory) {
		t.Fatalf("紀錄頁：%d 筆，%v", len(rows), err)
	}
	active := w.state(t, "heavy").Account.Active.ID
	for _, r := range rows {
		if (r.Seed != nil) != (r.Round.EpochID < active) {
			t.Fatalf("第 %s 局（種子期 %d，目前 %d）：揭露的種子 %v", r.Round.ID, r.Round.EpochID, active, r.Seed != nil)
		}
	}

	balance := w.balance(t, "heavy")
	bal := balances(w.store.Entries())
	if bal[platformAccount] != -OpeningGrant || bal[playerAccount("heavy")] != balance {
		t.Fatalf("帳不平：%v，餘額 %d", bal, balance)
	}
	if again := w.spin(t, "heavy", total-1, 1); again.ID != rid(total-1) || w.balance(t, "heavy") != balance {
		t.Fatalf("重送最近一局：%s，餘額 %d → %d", again.ID, balance, w.balance(t, "heavy"))
	}
}

// 積分複審：修剪掉的局號再送來，不論參數同不同，都不能再結算（定理 3：同一局號最多結算一次，沒有「只算最近 50 局」的但書）。
// 正常用戶端走得到：等結果時斷線、重連的 Welcome 沒有未確認的局，就會用同一局號重送。
func TestTrimmedRoundIDsNeverSettleAgain(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(1<<20))
	w.enter(t, "p")
	for n := range keptRounds + 10 {
		w.spin(t, "p", n, 2)
		w.ack(t, "p", n)
	}
	commit := w.state(t, "p").Account.Active.Commit
	for _, req := range []SpinRequest{
		{RoundID: rid(0), Title: "test", LineBet: 2, Commit: commit},  // 同參數
		{RoundID: rid(1), Title: "test", LineBet: 10, Commit: commit}, // 換線注
	} {
		before, entries := w.state(t, "p"), len(w.store.Entries())
		r, err := w.Spin(t.Context(), "p", req)
		if codeOf(err) != RoundIDConflict {
			t.Fatalf("重送已修剪的 %s（線注 %d）：%+v, %v", req.RoundID, req.LineBet, r, err)
		}
		if after := w.state(t, "p"); !reflect.DeepEqual(after, before) || len(w.store.Entries()) != entries {
			t.Fatalf("被拒之後狀態或分錄變了：餘額 %d → %d、序號 %d → %d", before.Account.Balance, after.Account.Balance,
				before.Account.Active.NextNonce, after.Account.Active.NextNonce)
		}
	}
	checkAccounting(t, w.store)
}

// 記住的局號也有上限：到了就不再開新局（回款式暫停），記憶體才有上界。已結算的最近一局照樣拿得回來。
func TestMemoryRefusesNewRoundsWhenFull(t *testing.T) {
	m := NewMemory(1 << 20)
	m.forgottenLimit = 5
	w := newWorld(t, "v1", m)
	w.enter(t, "p")
	last := keptRounds + 5
	for n := range last {
		w.spin(t, "p", n, 1)
		w.ack(t, "p", n)
	}
	before := w.state(t, "p")
	if _, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(last), Title: "test", LineBet: 1, Commit: before.Account.Active.Commit}); codeOf(err) != TitleUnavailable {
		t.Fatalf("記住的局號滿了還能開新局：%v", err)
	}
	if !reflect.DeepEqual(w.state(t, "p"), before) {
		t.Fatal("被拒之後狀態變了")
	}
	if r := w.spin(t, "p", last-1, 1); r.ID != rid(last-1) || w.balance(t, "p") != before.Account.Balance {
		t.Fatalf("重送最近一局：%+v", r)
	}
	checkAccounting(t, w.store)
}
