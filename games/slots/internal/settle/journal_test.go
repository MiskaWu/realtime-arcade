package settle

import (
	"errors"
	"testing"
	"time"
)

// recorded 是記憶體儲存交給統計紀錄的一次寫入。
type recorded struct {
	player  string
	round   *Round
	entries []Entry
}

type fakeJournal struct{ got []recorded }

func (j *fakeJournal) Record(player string, round *Round, entries []Entry) {
	j.got = append(j.got, recorded{player, round, entries})
}

// 每一次生效的寫入，局紀錄與分錄都在同一個操作裡交給統計紀錄（platform/opsmetrics/SPEC.md §9 第 3 項）；
// 分錄帶時刻與局號，孤兒分錄才有自己的時刻可歸（SPEC §6.3）。重送、被拒、只確認的操作不交。
func TestMemoryHandsEveryWriteToTheJournal(t *testing.T) {
	j := &fakeJournal{}
	store := NewMemory(1 << 20)
	store.SetJournal(j)
	w := newWorld(t, "v1", store)
	w.enter(t, "p")
	opened := len(j.got)
	if opened != 1 || j.got[0].round != nil || len(j.got[0].entries) != 1 || j.got[0].entries[0].From != platformAccount {
		t.Fatalf("開戶只交開戶發放那一筆分錄，得 %+v", j.got)
	}
	if at := j.got[0].entries[0].At; !at.Equal(w.clock()) {
		t.Fatalf("開戶發放的時刻 %v，應該是 %v", at, w.clock())
	}
	w.advance(time.Second)
	r := w.spin(t, "p", 1, 2)
	if len(j.got) != opened+1 {
		t.Fatalf("一局交一次，得 %d 次", len(j.got)-opened)
	}
	got := j.got[opened]
	if got.player != "p" || got.round == nil || got.round.ID != r.ID || got.round.TotalBet != r.TotalBet || got.round.TotalWin != r.TotalWin {
		t.Fatalf("交出的局不對：%+v", got)
	}
	for _, e := range got.entries {
		if e.Round != r.ID || !e.At.Equal(r.At) {
			t.Fatalf("分錄 %+v 要帶局號 %s 與局的時刻 %v", e, r.ID, r.At)
		}
	}
	// 重送同一局號拿回原結果：不再交。
	if _, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: r.ID, Title: "test", LineBet: 2, Commit: r.Commit}); err != nil {
		t.Fatal(err)
	}
	// 被拒（未確認）不交；確認也不交。
	if _, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(2), Title: "test", LineBet: 2, Commit: r.Commit}); codeOf(err) != UnseenResults {
		t.Fatalf("應該是 UNSEEN_RESULTS，得 %v", err)
	}
	w.ack(t, "p", 1)
	if len(j.got) != opened+1 {
		t.Fatalf("重送、被拒、確認都不該交，多了 %d 次", len(j.got)-opened-1)
	}
}

// 寫入失敗或 fn 回錯誤時什麼都不交：統計紀錄和儲存要一起生效。
func TestMemoryHandsNothingWhenTheWriteFails(t *testing.T) {
	j := &fakeJournal{}
	store := NewMemory(1 << 20)
	store.SetJournal(j)
	boom := errors.New("boom")
	err := store.Update(t.Context(), "p", "", func(Snapshot) (Change, error) {
		return Change{Account: &Account{}, Entries: []Entry{{From: "a", To: "b", Amount: 1}}}, boom
	})
	if !errors.Is(err, boom) || len(j.got) != 0 {
		t.Fatalf("失敗的寫入交了 %d 次（err %v）", len(j.got), err)
	}
}
