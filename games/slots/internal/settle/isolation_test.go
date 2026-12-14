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
