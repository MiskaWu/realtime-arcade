package settle

import (
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// 定理 1、2（game-rules §6）：隨機操作序列的每一步之後，加總等於累計發放加 GM 調整的淨額、每局分錄加總為 0、玩家餘額非負且等於分錄。
// 序列裡有 GM 調整（驗收 c-slots-gm-link G8）：補發與扣回、重送與換內容；淨額只算第一次生效的那一筆。
func TestLedgerConservation(t *testing.T) {
	t.Parallel()
	var b [8]byte
	_, _ = crand.Read(b[:])
	for _, seed := range []uint64{1, 2, 3, 20261209, binary.LittleEndian.Uint64(b[:])} {
		// 有收集條的款式（驗收 c-neon-hive H5）：同一串操作，另外每一步斷言收集條的鏈與「入帳 + 存量 = 回報」。
		for _, withMeter := range []bool{false, true} {
			t.Run(fmt.Sprint("seed=", seed, "/meter=", withMeter), func(t *testing.T) {
				t.Parallel()
				ledgerSequence(t, seed, withMeter)
			})
		}
	}
}

// ledgerSequence 是 TestLedgerConservation 的一串隨機操作；withMeter 時款式有收集條。
// ledgerSequence 是 TestLedgerConservation 的一串隨機操作；withMeter 時款式有收集條。
func ledgerSequence(t *testing.T, seed uint64, withMeter bool) {
	t.Helper()
	rng := prng(seed)
	w := newWorld(t, "v1", nil)
	if withMeter {
		w = meterWorld(t, "v1", nil)
	}
	book := meterBook{}
	gm := adjusterFor(w, MaxAdjustKeys)
	w.gmApplied = map[string]bool{}
	players := []string{"p1", "p2", "p3"}
	opened := map[string]bool{}
	next, settled, adjusted := 0, 0, 0
	for step := range 1500 {
		p := players[rng.intn(len(players))]
		w.advance(time.Duration(rng.intn(20)) * time.Second)
		acc := w.enterQuietly(t, p)
		opened[p] = true
		if acc.Unacked != "" && rng.intn(3) > 0 { // 有時候晚一點才確認，有時候一直沒確認就繼續送
			_, _ = w.Ack(t.Context(), p, acc.Unacked)
		}
		req := SpinRequest{RoundID: rid(next), Title: "test", LineBet: []int64{1, 2, 5, 10, 10, 3}[rng.intn(6)], Commit: acc.Active.Commit}
		switch rng.intn(7) {
		case 0: // 重送以前的局（可能是別人的局號）
			req.RoundID = rid(rng.intn(next + 1))
		case 1:
			req.Commit[0]++
		case 2:
			_, _ = w.Activate(t.Context(), p, "c", acc.Pending.Commit)
			req = SpinRequest{}
		case 3: // GM 調整：鍵從小的集合裡挑，會重送、換內容；金額可正可負，扣回可能超過錢包
			key := fmt.Sprint("g", rng.intn(40))
			x := Adjustment{Key: key, Title: "test", Player: p, Amount: int64(rng.intn(6001) - 3000), Note: "隨機"}
			if x.Amount == 0 {
				x.Amount = 1
			}
			if _, err := gm.Adjust(t.Context(), x, nil); err == nil && !w.gmApplied[key] {
				w.gmApplied[key] = true
				w.gmNet += x.Amount
				adjusted++
			}
			req = SpinRequest{}
		default:
			next++
		}
		if req.RoundID != "" {
			if r, err := w.Spin(t.Context(), p, req); err == nil {
				settled++
				book.record(t, p, r, withMeter, step)
				if rng.intn(4) > 0 {
					_, _ = w.Ack(t.Context(), p, r.ID)
				}
			}
		}
		checkLedger(t, w, opened, step)
		book.check(t, w, opened, step)
	}
	if settled < 100 || adjusted < 10 {
		t.Fatalf("只結算了 %d 局、GM 調整生效 %d 筆，序列沒有測到東西", settled, adjusted)
	}
	if withMeter && book.fills() < 5 {
		t.Fatalf("收集條只滿了 %d 次，序列沒有測到滿格", book.fills())
	}
}

// meterBook 照每位玩家結算過的局，記下入帳與回報的合計、最後一局的局後（驗收 c-neon-hive H5）。
type meterBook map[string]*meterTally

type meterTally struct {
	seen               map[string]bool
	credited, returned int64
	last               Meter
	fills              int
}

// record 記一局：重送拿回的舊紀錄不再算；新的一局局前要接上這位玩家上一局的局後（鏈不斷、不重複存入）。
func (b meterBook) record(t *testing.T, player string, r Round, withMeter bool, step int) {
	t.Helper()
	if !withMeter {
		if r.MeterBefore != nil || r.MeterAfter != nil || r.MeterPaid != 0 {
			t.Fatalf("第 %d 步：沒有收集條的款式帶了收集條欄位", step)
		}
		return
	}
	k := b[player]
	if k == nil {
		k = &meterTally{seen: map[string]bool{}}
		b[player] = k
	}
	if k.seen[r.ID] {
		return
	}
	k.seen[r.ID] = true
	if *r.MeterBefore != k.last {
		t.Fatalf("第 %d 步：%s 的局 %s 局前 %+v，上一局的局後是 %+v", step, player, r.ID, *r.MeterBefore, k.last)
	}
	var base int64
	for _, x := range r.Wins {
		base += x.Amount
	}
	k.credited += r.TotalWin
	k.returned += base + int64(r.MeterDrops)*testRule.Value*r.LineBet
	k.last = *r.MeterAfter
	if r.MeterPaid > 0 {
		k.fills++
	}
}

// check：每一步之後，每位玩家的帳戶收集條等於最後一局的局後，而且入帳合計 + 存量 = 回報合計。
func (b meterBook) check(t *testing.T, w *world, opened map[string]bool, step int) {
	t.Helper()
	for p := range opened {
		k := b[p]
		if k == nil {
			continue
		}
		got := w.state(t, p).Account.Meter
		if got != k.last || k.credited+got.Banked != k.returned {
			t.Fatalf("第 %d 步：%s 的收集條 %+v（最後一局的局後 %+v），入帳 %d + 存量 %d ≠ 回報 %d", step, p, got, k.last, k.credited, got.Banked, k.returned)
		}
	}
}

func (b meterBook) fills() int {
	n := 0
	for _, k := range b {
		n += k.fills
	}
	return n
}

func (w *world) enterQuietly(t *testing.T, player string) Account {
	t.Helper()
	for {
		st := w.state(t, player)
		if st.Account.Active != nil {
			return st.Account
		}
		if _, err := w.Activate(t.Context(), player, "client", st.Account.Pending.Commit); err != nil {
			t.Fatal(err)
		}
	}
}

func checkLedger(t *testing.T, w *world, opened map[string]bool, step int) {
	t.Helper()
	all := w.store.Entries()
	bal := balances(all)
	var sum int64
	for name, v := range bal {
		if name != platformAccount && name != GMAccount {
			sum += v
		}
	}
	if want := int64(len(opened)) * OpeningGrant; sum != want+w.gmNet || bal[platformAccount] != -want || bal[GMAccount] != -w.gmNet {
		t.Fatalf("第 %d 步：帳戶加總 %d、平台 %d、GM 調整 %d，累計發放 %d、GM 淨額 %d", step, sum, bal[platformAccount], bal[GMAccount], want, w.gmNet)
	}
	for p := range opened {
		if got := w.state(t, p).Account.Balance; got < 0 || got != bal[playerAccount(p)] {
			t.Fatalf("第 %d 步：%s 餘額 %d，分錄算出 %d", step, p, got, bal[playerAccount(p)])
		}
	}
	for _, e := range all {
		if e.Amount <= 0 {
			t.Fatalf("第 %d 步：分錄金額 %d 不是正數", step, e.Amount)
		}
	}
}

// 定理 3：同一局號不論重複、亂序、並行送幾次，都只有一筆紀錄與一組分錄，每次拿到同一個結果。
func TestSettleOnceUnderDuplicateReorderAndRetry(t *testing.T) {
	w := newWorld(t, "v1", nil)
	commit := w.enter(t, "p").Active.Commit
	const rounds, dup = keptRounds + 10, 16 // 比記憶體儲存留的局多，最舊的 10 局的紀錄會被修剪
	first := make([]Round, rounds)
	for n := range rounds {
		got := make([]Round, dup)
		errs := make([]error, dup)
		var wg sync.WaitGroup
		for i := range dup {
			wg.Go(func() {
				got[i], errs[i] = w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(n), Title: "test", LineBet: 2, Commit: commit})
			})
		}
		wg.Wait()
		for i := range dup {
			if errs[i] != nil || !reflect.DeepEqual(got[i], got[0]) {
				t.Fatalf("第 %d 局的第 %d 次：%+v, %v；第 0 次 %+v", n, i, got[i], errs[i], got[0])
			}
		}
		first[n] = got[0]
		w.ack(t, "p", n)
	}
	entries := len(w.store.Entries())
	for i := range rounds {
		n := i * 7 % rounds // 亂序重送很久以前的局
		before := w.state(t, "p")
		r, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(n), Title: "test", LineBet: 2, Commit: commit})
		if n < rounds-keptRounds {
			// 紀錄已修剪：拿不回原結果，但一樣不能再結算（定理 3）。
			if codeOf(err) != RoundIDConflict || !reflect.DeepEqual(w.state(t, "p"), before) {
				t.Fatalf("重送已修剪的第 %d 局：%+v, %v", n, r, err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(r, first[n]) {
			t.Fatalf("重送第 %d 局：%+v, %v", n, r, err)
		}
	}
	all := w.store.Entries()
	if len(all) != entries {
		t.Fatalf("重送之後分錄從 %d 筆變成 %d 筆", entries, len(all))
	}
	for n, r := range first {
		if n < rounds-keptRounds {
			continue // 分錄已併起來，加總由下面的對帳檢查
		}
		es := roundEntries(all, "p", r.ID)
		want := 1
		if r.TotalWin > 0 {
			want = 2
		}
		if len(es) != want || r.Nonce != uint64(n) {
			t.Fatalf("第 %d 局：%d 筆分錄（要 %d）、序號 %d", n, len(es), want, r.Nonce)
		}
		if r.BalanceAfter != r.BalanceBefore-r.TotalBet+r.TotalWin || r.TotalBet != 20 {
			t.Fatalf("第 %d 局的金額不對：%+v", n, r)
		}
	}
	if bal := balances(all); bal[playerAccount("p")] != w.balance(t, "p") || bal[platformAccount] != -OpeningGrant {
		t.Fatalf("帳不平：%v", bal)
	}
	rows, err := w.History(t.Context(), "p", MaxHistory)
	if err != nil || len(rows) != keptRounds {
		t.Fatalf("紀錄 %d 筆、%v", len(rows), err)
	}
}

func TestRoundIDConflict(t *testing.T) {
	w := newWorld(t, "v1", nil)
	commit := w.enter(t, "p").Active.Commit
	w.spin(t, "p", 1, 1)
	before := w.state(t, "p")
	_, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(1), Title: "test", LineBet: 2, Commit: commit})
	if codeOf(err) != RoundIDConflict || !reflect.DeepEqual(w.state(t, "p"), before) {
		t.Fatalf("換線注重送同一局號：%v", err)
	}
}

func TestRoundIDIsScopedToPlayer(t *testing.T) {
	w := newWorld(t, "v1", nil)
	w.enter(t, "a")
	w.enter(t, "b")
	ra, rb := w.spin(t, "a", 1, 1), w.spin(t, "b", 1, 1)
	if ra.Commit == rb.Commit {
		t.Fatal("兩位玩家拿到同一局")
	}
	if len(roundEntries(w.store.Entries(), "a", rid(1))) == 0 || len(roundEntries(w.store.Entries(), "b", rid(1))) == 0 {
		t.Fatal("兩位玩家要各有自己的分錄")
	}
	if ok, err := w.Ack(t.Context(), "c", rid(1)); ok || err == nil {
		t.Fatalf("沒開戶的玩家 Ack = %v, %v", ok, err)
	}
}

// 拒絕的檢查順序（game-rules §6 第 3–8 步）：條件逐項疊加，永遠是最前面的那一項決定錯誤碼；拒絕不改積分與序號。
func TestRejectionOrder(t *testing.T) {
	type cond struct {
		name  string
		code  Code
		apply func(*world, *Account, *SpinRequest)
	}
	conds := []cond{ // 由前到後，和 §6 的步驟相同
		{"維護中", TitleUnavailable, func(w *world, _ *Account, _ *SpinRequest) { w.Close() }},
		{"承諾不同", SeedCommitMismatch, func(_ *world, _ *Account, r *SpinRequest) { r.Commit[0]++ }},
		{"序號用完", SeedExhausted, func(_ *world, a *Account, _ *SpinRequest) { a.Active.NextNonce = 1 << 48 }},
		{"版本切換過", VersionChanged, func(_ *world, a *Account, _ *SpinRequest) { a.Active.Version = testVersion("v2", 2) }},
		{"有未確認的局", UnseenResults, func(_ *world, a *Account, _ *SpinRequest) { a.Unacked = rid(1) }},
		{"積分不足", InsufficientCredits, func(_ *world, a *Account, _ *SpinRequest) { a.Balance = 9 }},
	}
	for mask := 1; mask < 1<<len(conds); mask++ {
		w := newWorld(t, "v1", nil)
		w.enter(t, "p")
		r1 := w.spin(t, "p", 1, 1)
		w.ack(t, "p", 1)
		acc := w.state(t, "p").Account
		epoch := *acc.Active
		acc.Active = &epoch
		req := SpinRequest{RoundID: rid(2), Title: "test", LineBet: 1, Commit: epoch.Commit}
		want := Code(0)
		var names []string
		for i, c := range conds {
			if mask>>i&1 == 1 {
				c.apply(w, &acc, &req)
				names = append(names, c.name)
				if want == 0 {
					want = c.code
				}
			}
		}
		name := strings.Join(names, "、")
		if err := w.store.Update(t.Context(), "p", "", func(Snapshot) (Change, error) { return Change{Account: &acc}, nil }); err != nil {
			t.Fatal(err)
		}
		before, entries := w.state(t, "p"), len(w.store.Entries())
		if _, err := w.Spin(t.Context(), "p", req); codeOf(err) != want {
			t.Fatalf("%s：%v，要 %v", name, err, want)
		}
		if !reflect.DeepEqual(w.state(t, "p"), before) || len(w.store.Entries()) != entries {
			t.Fatalf("%s：被拒卻改了狀態", name)
		}
		// 已結算的局號在任何狀況下重送，都拿回原結果。
		if got, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(1), Title: "test", LineBet: 1}); err != nil || !reflect.DeepEqual(got, r1) {
			t.Fatalf("%s：重送已結算的局得到 %v", name, err)
		}
	}
}

func TestMalformedRequestsChangeNothing(t *testing.T) {
	w := newWorld(t, "v1", nil)
	acc := w.enter(t, "p")
	good := SpinRequest{RoundID: rid(1), Title: "test", LineBet: 1, Commit: acc.Active.Commit}
	for name, edit := range map[string]func(*SpinRequest){
		"局號空": func(r *SpinRequest) { r.RoundID = "" }, "局號不是 UUID": func(r *SpinRequest) { r.RoundID = "x" },
		"款式不存在": func(r *SpinRequest) { r.Title = "other" }, "線注 0": func(r *SpinRequest) { r.LineBet = 0 },
		"線注負數": func(r *SpinRequest) { r.LineBet = -1 }, "線注不在選項": func(r *SpinRequest) { r.LineBet = 3 },
		"線注過大": func(r *SpinRequest) { r.LineBet = 1 << 62 },
	} {
		req := good
		edit(&req)
		before, n := w.state(t, "p"), len(w.store.Entries())
		if _, err := w.Spin(t.Context(), "p", req); codeOf(err) != InvalidRequest {
			t.Errorf("%s：%v", name, err)
		}
		if !reflect.DeepEqual(w.state(t, "p"), before) || len(w.store.Entries()) != n {
			t.Errorf("%s：改了狀態", name)
		}
	}
	for _, seed := range []string{"", "空白", "a b", string(make([]byte, 65))} {
		if _, err := w.Activate(t.Context(), "p", seed, acc.Pending.Commit); codeOf(err) != InvalidRequest {
			t.Errorf("client_seed %q：%v", seed, err)
		}
	}
	for _, n := range []int{0, -1, MaxHistory + 1} {
		if _, err := w.History(t.Context(), "p", n); codeOf(err) != InvalidRequest {
			t.Errorf("紀錄筆數 %d：%v", n, err)
		}
	}
}

// 不變量 5：未確認的局最多 1 局，拒絕時附上那一局；確認之後才能開新局。
func TestAtMostOneUnackedRound(t *testing.T) {
	w := newWorld(t, "v1", nil)
	commit := w.enter(t, "p").Active.Commit
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for n := range 20 {
		wg.Go(func() {
			_, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(n), Title: "test", LineBet: 1, Commit: commit})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if codeOf(err) != UnseenResults {
				t.Errorf("第 %d 局：%v", n, err)
			}
		})
	}
	wg.Wait()
	st := w.state(t, "p")
	if ok != 1 || st.Unacked == nil || st.Account.Active.NextNonce != 1 {
		t.Fatalf("成功 %d 局、未確認 %v", ok, st.Unacked)
	}
	_, err := w.Spin(t.Context(), "p", SpinRequest{RoundID: rid(99), Title: "test", LineBet: 1, Commit: commit})
	if r, isRej := err.(*Rejection); !isRej || r.Round == nil || r.Round.ID != st.Unacked.ID { //nolint:errorlint // 就是要看附帶的局
		t.Fatalf("拒絕要附上未確認的那一局：%v", err)
	}
	before, _ := w.History(t.Context(), "p", 1)
	if done, err := w.Ack(t.Context(), "p", st.Unacked.ID); !done || err != nil {
		t.Fatal(done, err)
	}
	after, _ := w.History(t.Context(), "p", 1)
	if !reflect.DeepEqual(before[0].Round, after[0].Round) || before[0].Acked || !after[0].Acked {
		t.Fatal("確認不得改變局紀錄，只多一筆 Ack")
	}
	if done, err := w.Ack(t.Context(), "p", st.Unacked.ID); done || err != nil {
		t.Fatalf("重複確認要忽略：%v %v", done, err)
	}
	w.spin(t, "p", 99, 1)
}

// 同一種子期的序號從 0 起連續，含並行的 Spin 與換種子交錯。看的是每次下注拿到的局，
// 不是存起來的紀錄（記憶體儲存只留最近 keptRounds 局）。
func TestNoncesAreContiguousPerEpoch(t *testing.T) {
	w := newWorld(t, "v1", nil)
	w.enter(t, "p")
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		got []Round
	)
	for g := range 8 {
		wg.Go(func() {
			for i := range 60 {
				st, err := w.Open(context.Background(), "p")
				if err != nil {
					t.Error(err)
					return
				}
				if g == 0 && i%10 == 0 {
					w.advance(time.Minute)
					_, _ = w.Activate(context.Background(), "p", fmt.Sprint("c", i), st.Account.Pending.Commit)
					continue
				}
				id := rid(g*1000 + i)
				// 換種子的這一條每次都轉到成功為止（被別條的未確認局擋下就重送同一局號），
				// 每個種子期一定有局，交錯不靠排程的運氣（機器忙時曾只測到 2 期）。
				for try := 0; ; try++ {
					r, err := w.Spin(context.Background(), "p", SpinRequest{RoundID: id, Title: "test", LineBet: 1, Commit: st.Account.Active.Commit})
					if err == nil {
						mu.Lock()
						got = append(got, r)
						mu.Unlock()
						_, _ = w.Ack(context.Background(), "p", id)
						break
					}
					if g != 0 {
						break
					}
					if try == 100_000 {
						t.Errorf("換種子的那一條一直轉不成：%v", err)
						return
					}
					runtime.Gosched()
				}
			}
		})
	}
	wg.Wait()
	nonces := map[uint64][]uint64{}
	for _, r := range got {
		nonces[r.EpochID] = append(nonces[r.EpochID], r.Nonce)
	}
	for epoch, ns := range nonces {
		slices.Sort(ns)
		for i, n := range ns {
			if n != uint64(i) {
				t.Fatalf("種子期 %d：第 %d 小的序號是 %d（全部 %v）", epoch, i, n, ns)
			}
		}
	}
	if len(nonces) < 3 || len(got) < 50 {
		t.Fatalf("只有 %d 期、%d 局，沒有測到交錯", len(nonces), len(got))
	}
}
