package settle

import (
	"fmt"
	"testing"
	"time"
)

// stored 是儲存裡實際存了多少筆：每位玩家本身、每一局、每一個揭露的種子。上限要管的就是這些。
func stored(m *Memory) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.players {
		n += 1 + len(p.order) + len(p.revealed)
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
