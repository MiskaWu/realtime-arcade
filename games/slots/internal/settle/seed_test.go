package settle

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestOpenGrantsOnce(t *testing.T) {
	w := newWorld(t, "v1", nil)
	a := w.state(t, "p")
	if a.Account.Balance != OpeningGrant || a.Account.Active != nil || a.Account.Pending.Version != w.Info().Effective {
		t.Fatalf("開戶：%+v", a)
	}
	if b := w.state(t, "p"); !reflect.DeepEqual(a, b) || len(w.store.Entries()) != 1 {
		t.Fatal("第二次進來不得再發放或換種子")
	}
	if _, err := w.Spin(t.Context(), "nobody", SpinRequest{RoundID: rid(1), Title: "test", LineBet: 1}); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("沒開戶就下注：%v", err)
	}
}

// game-rules §8：承諾先公開，啟用後的種子期就是承諾的那一個；舊種子在下一期啟用時揭露。
func TestActivateUsesTheCommittedSeedAndRevealsTheOld(t *testing.T) {
	w := newWorld(t, "v1", nil)
	p0 := w.state(t, "p").Account.Pending
	a1, err := w.Activate(t.Context(), "p", "one", p0.Commit)
	if err != nil || a1.Active.Commit != p0.Commit || a1.Active.Seed != p0.Seed || a1.Active.ClientSeed != "one" || a1.Revealed != nil || a1.Active.NextNonce != 0 {
		t.Fatalf("第一次啟用：%+v, %v", a1, err)
	}
	if a1.Pending.Commit == p0.Commit {
		t.Fatal("啟用之後要有新的待啟用種子")
	}
	w.spin(t, "p", 1, 1)
	if rows, _ := w.History(t.Context(), "p", 1); rows[0].Seed != nil {
		t.Fatal("種子期還在用，不得揭露 server_seed")
	}
	a2, err := w.Activate(t.Context(), "p", "two", a1.Pending.Commit)
	if err != nil || a2.Revealed == nil || *a2.Revealed != p0.Seed || a2.Active.ID != a1.Active.ID+1 {
		t.Fatalf("第二次啟用：%+v, %v", a2, err)
	}
	if rows, _ := w.History(t.Context(), "p", 1); rows[0].Seed == nil || *rows[0].Seed != p0.Seed {
		t.Fatal("結束的種子期要揭露 server_seed")
	}
	a3, err := w.Activate(t.Context(), "p", "two", a2.Active.Commit) // 重送
	if err != nil || a3.Active.Commit != a2.Active.Commit || a3.Pending != a2.Pending || a3.Revealed == nil || *a3.Revealed != p0.Seed {
		t.Fatalf("重送要冪等：%+v, %v", a3, err)
	}
}

func TestActivateMismatch(t *testing.T) {
	store := NewMemory(1 << 20)
	w := newWorld(t, "v1", store)
	acc := w.enter(t, "p")
	bad := acc.Pending.Commit
	bad[0]++
	t.Run("版本沒變：只有速率計數增加", func(t *testing.T) {
		_, err := w.Activate(t.Context(), "p", "x", bad)
		got := w.state(t, "p").Account
		if codeOf(err) != SeedCommitMismatch || len(got.Activations) != len(acc.Activations)+1 {
			t.Fatalf("%v，計數 %d", err, len(got.Activations))
		}
		got.Activations = acc.Activations
		if !reflect.DeepEqual(got, acc) {
			t.Fatalf("狀態變了：%+v → %+v", acc, got)
		}
	})
	t.Run("版本換了：待啟用的種子換成新版本，其他不變", func(t *testing.T) {
		w2 := newWorld(t, "v2", store)
		_, err := w2.Activate(t.Context(), "p", "x", acc.Pending.Commit)
		var rej *Rejection
		if !errors.As(err, &rej) || rej.Code != SeedCommitMismatch || rej.Account.Pending.Version.ID != "v2" {
			t.Fatalf("%v", err)
		}
		got := w2.state(t, "p").Account
		if got.Pending != rej.Account.Pending || !reflect.DeepEqual(got.Active, acc.Active) || got.Balance != acc.Balance {
			t.Fatalf("%+v", got)
		}
	})
}

// 版本在種子期內固定：切換版本後舊種子期的 Spin 被拒、積分不變，換掉的待啟用種子保留；確認（啟用）後才玩到新版本。
func TestVersionChangeNeedsANewEpoch(t *testing.T) {
	store := NewMemory(1 << 20)
	old := newWorld(t, "v1", store)
	acc := old.enter(t, "p")
	old.spin(t, "p", 1, 1)
	old.ack(t, "p", 1)
	w := newWorld(t, "v2", store)
	balance := w.balance(t, "p")
	_, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(2), Title: "test", LineBet: 1, Commit: acc.Active.Commit})
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Code != VersionChanged || rej.Account.Pending.Version.ID != "v2" || w.balance(t, "p") != balance {
		t.Fatalf("%v", err)
	}
	if _, err := w.Activate(t.Context(), "p", "new", rej.Account.Pending.Commit); err != nil {
		t.Fatalf("拒絕時換上的待啟用種子要保留：%v", err)
	}
	if r := w.spin(t, "p", 2, 1); r.Version.ID != "v2" || r.Nonce != 0 {
		t.Fatalf("新種子期的局：%+v", r)
	}
}

// 定理 4 的前提 (a)（game-rules §4、§8）：種子期的 server_seed 與版本組合就是待啟用種子建立時的那一組，
// 每一局紀錄的版本、承諾與種子期都等於它所在的種子期；版本切換只能經由新的待啟用種子進到下一期。
func TestRoundsCarryTheirEpoch(t *testing.T) {
	store := NewMemory(1 << 20)
	w1 := newWorld(t, "v1", store)
	p1 := w1.state(t, "p").Account.Pending
	a1, err := w1.Activate(t.Context(), "p", "one", p1.Commit)
	if err != nil {
		t.Fatal(err)
	}
	w2 := newWorld(t, "v2", store)
	p2 := w2.state(t, "p").Account.Pending // 版本換了：待啟用種子換成 v2 的
	a2, err := w2.Activate(t.Context(), "p", "two", p2.Commit)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pending Pending
		epoch   *Epoch
		version string
	}{{p1, a1.Active, "v1"}, {p2, a2.Active, "v2"}} {
		e := c.epoch
		if e.Seed != c.pending.Seed || e.Commit != c.pending.Commit || e.Version != c.pending.Version || e.Version.ID != c.version {
			t.Errorf("第 %d 期啟用的不是承諾的那一組：待啟用 %+v，種子期 %+v", e.ID, c.pending, e)
		}
	}
	w2.spin(t, "p", 1, 1)
	w2.ack(t, "p", 1)
	w2.spin(t, "p", 2, 2)
	rows, err := w2.History(t.Context(), "p", 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%d 局，%v", len(rows), err)
	}
	for _, row := range rows {
		r := row.Round
		if r.EpochID != a2.Active.ID || r.Commit != a2.Active.Commit || r.Version != a2.Active.Version || r.ClientSeed != "two" {
			t.Errorf("局 %s 紀錄的種子期與版本 %d %x %+v %q，應為第 %d 期的", r.ID, r.EpochID, r.Commit[:4], r.Version, r.ClientSeed, a2.Active.ID)
		}
	}
}

func (w *world) balance(t *testing.T, player string) int64 {
	t.Helper()
	var b int64
	if err := w.store.Update(t.Context(), player, "", func(s Snapshot) (Change, error) { b = s.Account.Balance; return Change{}, nil }); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestActivateRateLimit(t *testing.T) {
	w := newWorld(t, "v1", nil)
	var bad [32]byte
	w.state(t, "p")
	for range ActivationsPerMin { // 被拒的也計入
		if _, err := w.Activate(t.Context(), "p", "x", bad); codeOf(err) != SeedCommitMismatch {
			t.Fatal(err)
		}
		w.advance(time.Second)
	}
	_, err := w.Activate(t.Context(), "p", "x", w.state(t, "p").Account.Pending.Commit)
	var rej *Rejection
	if !errors.As(err, &rej) || rej.Code != RateLimited || rej.RetryAfter != 55*time.Second {
		t.Fatalf("第 %d 次：%v", ActivationsPerMin+1, err)
	}
	w.advance(rej.RetryAfter)
	if _, err := w.Activate(t.Context(), "p", "x", w.state(t, "p").Account.Pending.Commit); err != nil {
		t.Fatalf("等待之後：%v", err)
	}
}

// 記憶體儲存到上限時移除最久沒動的玩家；留下來的人帳照樣平，被移除的人回來是新帳戶。
func TestMemoryEvictsTheIdlePlayer(t *testing.T) {
	w := newWorld(t, "v1", NewMemory(20))
	w.enter(t, "idle")
	w.spin(t, "idle", 1, 10)
	w.enter(t, "busy")
	for n := range 30 {
		w.spin(t, "busy", n, 1)
		w.ack(t, "busy", n)
	}
	if rows, _ := w.History(t.Context(), "busy", MaxHistory); len(rows) != 30 {
		t.Fatalf("正在玩的人剩 %d 局", len(rows))
	}
	bal := balances(w.store.Entries())
	if bal[platformAccount] != -OpeningGrant || bal[playerAccount("busy")] != w.balance(t, "busy") || bal[playerAccount("idle")] != 0 {
		t.Fatalf("帳不平：%v", bal)
	}
	if st := w.state(t, "idle"); st.Account.Balance != OpeningGrant || st.Account.Active != nil || st.Unacked != nil {
		t.Fatalf("被移除的人：%+v", st)
	}
}
