package settle

import (
	"sync"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/drill"
)

// 驗收 c-slots-drill-isolation D1：演練與真人不同房（platform/opsmetrics/SPEC.md §9、§11 逐款開放的前提）。
// 老虎機是單人：一局只有一位玩家，「房」就是那位玩家自己的帳戶與局紀錄。演練 bot 與真人同時在同一款轉，
// 而且用相同的局號（用戶端鍵只在同一位玩家之內唯一），演練工作階段的每一局只有它自己：
// 局紀錄只在它的紀錄裡、就是回給它的那一局，分錄只動它自己與莊家的帳戶，餘額只由它自己的局決定；真人那一邊也一樣。
func TestDrillNeverMeetsHumans(t *testing.T) {
	bot, err := drill.NewPlayer("d1", "a")
	if err != nil {
		t.Fatal(err)
	}
	const human = "6f1c2a3b-0000-4000-8000-000000000001"
	const rounds = 30
	w := newWorld(t, "v1", nil)
	players := []string{bot, human}
	commits := map[string][32]byte{}
	for _, p := range players {
		w.enter(t, p)
		commits[p] = w.state(t, p).Account.Active.Commit
	}
	got := map[string]map[string]Round{bot: {}, human: {}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range players {
		wg.Go(func() {
			for n := 1; n <= rounds; n++ {
				r, err := w.Spin(t.Context(), p, SpinRequest{RoundID: rid(n), Title: "test", LineBet: 1, Commit: commits[p]})
				if err != nil {
					t.Errorf("%s 第 %d 局：%v", p, n, err)
					return
				}
				if ok, err := w.Ack(t.Context(), p, rid(n)); err != nil || !ok {
					t.Errorf("%s 第 %d 局確認：%v %v", p, n, ok, err)
					return
				}
				mu.Lock()
				got[p][r.ID] = r
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	entries := w.store.Entries()
	for _, p := range players {
		other := human
		if p == human {
			other = bot
		}
		hist, err := w.store.History(t.Context(), p, 2*rounds)
		if err != nil {
			t.Fatal(err)
		}
		if len(hist) != rounds || len(got[p]) != rounds {
			t.Fatalf("%s：紀錄 %d 局、回給它 %d 局，應該都是自己的 %d 局", p, len(hist), len(got[p]), rounds)
		}
		balance := int64(OpeningGrant)
		for _, h := range hist {
			mine, ok := got[p][h.Round.ID]
			if !ok || h.Round.Nonce != mine.Nonce || h.Round.TotalWin != mine.TotalWin || h.Round.EpochID != mine.EpochID {
				t.Fatalf("%s 的紀錄裡的局 %s 不是回給它的那一局：%+v", p, h.Round.ID, h.Round)
			}
			balance += h.Round.TotalWin - h.Round.TotalBet
			for _, e := range roundEntries(entries, p, h.Round.ID) {
				if e.From == playerAccount(other) || e.To == playerAccount(other) || (e.From != houseAccount("test") && e.To != houseAccount("test")) {
					t.Fatalf("%s 的局 %s 的分錄動到別的帳戶：%+v", p, h.Round.ID, e)
				}
			}
		}
		if acc := w.state(t, p).Account; acc.Balance != balance {
			t.Fatalf("%s 的餘額 %d，只由自己的局算應該是 %d", p, acc.Balance, balance)
		}
	}
}

// 驗收 c-slots-drill-bot DB5：儲存到上限時先移除演練 bot，演練 bot 的寫入永遠不會把真人移出儲存（移出等於積分與紀錄歸零）。
// 真人先玩、演練 bot 後玩：只照「最久沒動」挑的話，被移除的就是真人。
func TestDrillNeverEvictsHumans(t *testing.T) {
	const limit = 60
	w := newWorld(t, "v1", NewMemory(limit))
	humans := []string{"6f1c2a3b-0000-4000-8000-000000000001", "6f1c2a3b-0000-4000-8000-000000000002"}
	want := map[string]int64{}
	for i, p := range humans {
		w.enter(t, p)
		for n := range 10 {
			w.spin(t, p, 100*i+n, 1)
			w.ack(t, p, 100*i+n)
		}
		want[p] = w.balance(t, p)
	}
	for i := range 20 { // 20 個演練 bot 各 10 局，遠超過剩下的空間
		bot, err := drill.NewPlayer("d1", "a")
		if err != nil {
			t.Fatal(err)
		}
		w.enter(t, bot)
		for n := range 10 {
			w.spin(t, bot, 1000+100*i+n, 1)
			w.ack(t, bot, 1000+100*i+n)
		}
	}
	for _, p := range humans {
		rows, err := w.History(t.Context(), p, MaxHistory)
		if err != nil || len(rows) != 10 {
			t.Fatalf("真人 %s 被演練擠掉：剩 %d 局，原本 10 局（%v）", p, len(rows), err)
		}
		if got := w.balance(t, p); got != want[p] {
			t.Errorf("真人 %s 的餘額被演練改了：%d，原本 %d", p, got, want[p])
		}
	}
	w.store.mu.Lock()
	players, used := len(w.store.players), w.store.used
	w.store.mu.Unlock()
	if players >= 22 || used > limit {
		t.Errorf("上限照樣有效：儲存裡有 %d 位玩家、%d 筆，上限 %d 筆", players, used, limit)
	}
	// 真人之間照舊移除最久沒動的：第三位真人玩到上限，演練 bot 先清光，再輪到最久沒動的真人。
	const third = "6f1c2a3b-0000-4000-8000-000000000003"
	w.enter(t, third)
	for n := range MaxHistory {
		w.spin(t, third, 5000+n, 1)
		w.ack(t, third, 5000+n)
	}
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	for p := range w.store.players {
		if drill.Of(p).Bot {
			t.Errorf("還有演練 bot %s 在，真人就被移除了", p)
		}
	}
	if w.store.players[humans[0]] != nil || w.store.players[third] == nil {
		t.Errorf("要移除的是最久沒動的真人 %s，正在玩的 %s 要留著", humans[0], third)
	}
}
