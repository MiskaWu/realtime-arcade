package ledger_test

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

func gm(key string, p ledger.PlayerID, amount int64) ledger.Adjustment {
	return ledger.Adjustment{Key: key, Player: p, Amount: amount, Note: "原因 " + key}
}

func (b *book) adjust(what string, a ledger.Adjustment, want int64) {
	b.t.Helper()
	got, err := b.Adjust(b.t.Context(), a, nil)
	b.ok(what, err)
	if got != want {
		b.t.Fatalf("%s：回傳的餘額 %d，應為 %d", what, got, want)
	}
}

func (b *book) adjusted() int64 {
	b.t.Helper()
	v, err := b.Adjusted(b.t.Context())
	b.ok("GM 調整的淨額", err)
	return v
}

// 玩家被 GM 調整後被移出帳本、再進來拿到新的發放：同一個 GM 鍵重送回原結果，餘額不再變（game-rules §6「GM 調整」）。
// 補發過的玩家要等餘額掉到初始積分以下才會被移除（比初始多的不移除，#114 的 P-11）。
func TestAdjustSurvivesEviction(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 100, MaxPlayers: 2, MaxForgotten: 10, MaxAdjustKeys: 10})
	ctx := t.Context()
	b.ok("發積分給 a", b.Grant(ctx, "a"))
	b.ok("發積分給 b", b.Grant(ctx, "b"))
	credit, debit := gm("k1", "a", 500), gm("k2", "b", -ledger.NewPlayerGrant-1)
	b.adjust("補發給 a", credit, ledger.NewPlayerGrant+500)
	_, err := b.Adjust(ctx, debit, nil)
	b.want("扣 b 超過餘額", err, ledger.ErrInsufficient)
	// a 輸掉 1,000：比初始積分少了 500，之後才可以被移除。
	big := b.bet("a", "big", "r0", 1_000)
	b.ok("a 扣款", b.PlaceBet(ctx, big))
	b.ok("關閉託管", b.CloseEscrow(ctx, "r0"))
	b.lose(big)
	// b 的餘額沒變，先被移除；c 玩過一局之後 a 是最久沒動的，接著被移除。
	b.ok("發積分給 c", b.Grant(ctx, "c"))
	b.gone("b", ledger.NewPlayerGrant)
	b.playRound("c", "r1")
	b.ok("發積分給 d", b.Grant(ctx, "d"))
	b.gone("a", 2*ledger.NewPlayerGrant-500)
	// a 再進來，拿到新的發放（擠掉餘額沒變的 d）；重送原結果，餘額不變。
	b.ok("a 再進來", b.Grant(ctx, "a"))
	b.adjust("重送給 a 的補發", credit, ledger.NewPlayerGrant+500)
	_, err = b.Adjust(ctx, gm("k1", "a", 400), nil)
	b.want("同鍵不同內容", err, ledger.ErrKeyConflict)
	if got := b.balance("a"); got != ledger.NewPlayerGrant {
		t.Fatalf("重送又生效了一次：a 的餘額 %d，應為 %d", got, ledger.NewPlayerGrant)
	}
	// b 再進來（擠掉 a），被拒的扣回重送仍是拒絕。
	b.ok("b 再進來", b.Grant(ctx, "b"))
	_, err = b.Adjust(ctx, debit, nil)
	b.want("重送扣 b", err, ledger.ErrInsufficient)
	if got := b.balance("b"); got != ledger.NewPlayerGrant {
		t.Fatalf("b 的餘額 %d，應為 %d", got, ledger.NewPlayerGrant)
	}
	if got := b.adjusted(); got != 500 {
		t.Fatalf("GM 調整的淨額 %d，應維持 500", got)
	}
	b.adjust("新的鍵照常生效", gm("k3", "b", -100), ledger.NewPlayerGrant-100)
	if s := b.Stats(); s.EvictedPlayers != 4 {
		t.Fatalf("應移除 4 次（b、a、d、a），得到 %+v", s)
	}
	b.conserved([]ledger.PlayerID{"a", "b", "c", "d"}, []ledger.RoundID{"r0", "r1"})
}

// GM 鍵的紀錄有上界：確定的結果（生效與三種拒絕）都佔一格，不合規定的不佔；滿了新的鍵回 ErrFull、沒有效果，已記住的照樣回原結果。
func TestAdjustKeysBounded(t *testing.T) {
	t.Parallel()
	b := newBook(t, ledger.Limits{KeepRounds: 10, MaxBets: 100, MaxPlayers: 10, MaxForgotten: 10, MaxAdjustKeys: 3})
	ctx := t.Context()
	b.ok("發積分", b.Grant(ctx, "a"))
	_, err := b.Adjust(ctx, gm("x", "a", 0), nil)
	b.want("不合規定", err, ledger.ErrInvalid)
	b.adjust("第一格：生效", gm("k1", "a", 500), ledger.NewPlayerGrant+500)
	_, err = b.Adjust(ctx, gm("k2", "unseen", 1), nil)
	b.want("第二格：沒有帳戶", err, ledger.ErrNoAccount)
	_, err = b.Adjust(ctx, gm("k3", "a", -ledger.NewPlayerGrant-501), nil)
	b.want("第三格：餘額不足", err, ledger.ErrInsufficient)
	for _, a := range []ledger.Adjustment{gm("k4", "a", 1), gm("x", "a", 1)} {
		_, err = b.Adjust(ctx, a, nil)
		b.want("滿了之後的新鍵 "+a.Key, err, ledger.ErrFull)
	}
	if got, adj := b.balance("a"), b.adjusted(); got != ledger.NewPlayerGrant+500 || adj != 500 {
		t.Fatalf("滿了被拒的調整有效果：餘額 %d、淨額 %d", got, adj)
	}
	b.adjust("已記住的鍵照樣回原結果", gm("k1", "a", 500), ledger.NewPlayerGrant+500)
	_, err = b.Adjust(ctx, gm("k2", "unseen", 1), nil)
	b.want("重送第二格", err, ledger.ErrNoAccount)
	_, err = b.Adjust(ctx, gm("k3", "a", -ledger.NewPlayerGrant-501), nil)
	b.want("重送第三格", err, ledger.ErrInsufficient)
	if s := b.Stats(); s.FullAdjustKeys != 2 {
		t.Fatalf("GM 鍵滿了的拒絕次數應為 2，得到 %+v", s)
	}
	b.conserved([]ledger.PlayerID{"a"}, nil)
}

// 上限留的空間：GM 補到上限之後，每一局都押滿每一區、每局都開最有利的結果，也要很久很久才到前端能精確表示的 2^53−1。
// 這裡每局只算 1 秒（實際一局至少約 19 秒，table.md §3），要求超過 1,000 年。
func TestAdjustCapLeavesRoomForWins(t *testing.T) {
	t.Parallel()
	var most int64
	for o := rules.Outcome(1); int(o) <= rules.NumOutcomes; o++ {
		var net int64
		for a := rules.Area(1); int(a) <= rules.NumAreas; a++ {
			s, err := sim.Settle(a, rules.Limit(a), o)
			if err != nil {
				t.Fatal(err)
			}
			net += s.Return() - rules.Limit(a)
		}
		most = max(most, net)
	}
	const maxSafe = 1<<53 - 1
	rounds := (maxSafe - ledger.MaxAdjustedBalance) / most
	years := rounds / (365 * 24 * 3600)
	t.Logf("一局最多淨贏 %d，從上限到 2^53−1 要 %d 局，每局 1 秒約 %d 年", most, rounds, years)
	if most <= 0 || years < 1_000 {
		t.Fatalf("上限 %d 留的空間不夠：一局最多淨贏 %d，每局 1 秒只要 %d 年", ledger.MaxAdjustedBalance, most, years)
	}
}

// splitmix 是 splitmix64（全 repo 不用 math/rand）。
type splitmix uint64

func (r *splitmix) n(k int) int {
	*r += 0x9e3779b97f4a7c15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return int((z ^ (z >> 31)) % uint64(k))
}

// 守恆的性質測試（記憶體帳本專屬：上界很小，會一直移除玩家與忘局）：隨機穿插發積分、入座離座、下注、結算、作廢、關閉託管與 GM 調整
// （鍵會重複、內容有時不同、有時撞上 GM 鍵的上界）。每一步之後 Σ W + Σ E + H + 移出帳本 = 發出的積分 + GM 調整的淨額、W 不為負；
// GM 調整的淨額等於「第一次就生效的那些」的合計（重送不會再生效，玩家被移除再進來也一樣）；同樣的 GM 調整每次回同一個結果。
// 固定種子 20 個加一個隨機種子，失敗時印出種子。
func TestConservationWithEvictionAndAdjust(t *testing.T) {
	t.Parallel()
	var random [8]byte
	_, _ = rand.Read(random[:]) // Go 1.24 起不會回錯誤
	const fixed = 20
	seeds := make([]uint64, 1, 1+fixed)
	seeds[0] = binary.BigEndian.Uint64(random[:])
	for i := range uint64(fixed) {
		seeds = append(seeds, i+1)
	}
	var evicted, forgot, resentAfterEviction, keysFull int64
	for _, seed := range seeds {
		s := churn(t, seed)
		evicted += s.EvictedPlayers
		forgot += s.EarlyForgottenRounds
		keysFull += s.FullAdjustKeys
		resentAfterEviction += s.resentAfterEviction
	}
	// 不讓性質測試空轉：這些情況都要真的發生過。
	if evicted == 0 || resentAfterEviction == 0 || keysFull == 0 {
		t.Fatalf("沒有測到要測的情況：移除玩家 %d、移除後重送 %d、GM 鍵滿了 %d（提早忘局 %d）", evicted, resentAfterEviction, keysFull, forgot)
	}
}

type churnStats struct {
	ledger.Stats
	resentAfterEviction int64
}

type adjustOutcome struct {
	balance int64
	err     error
	evicted int64 // 第一次送時，帳本已移除的玩家數
}

func churn(t *testing.T, seed uint64) churnStats {
	t.Helper()
	b := newBook(t, ledger.Limits{KeepRounds: 2, MaxBets: 40, MaxPlayers: 3, MaxForgotten: 8, MaxAdjustKeys: 8})
	ctx := t.Context()
	r := splitmix(seed)
	players := []ledger.PlayerID{"p0", "p1", "p2", "p3", "p4", "p5"}
	rounds := []ledger.RoundID{"r0", "r1", "r2", "r3", "r4", "r5"}
	var placed []ledger.Bet
	seen := map[ledger.Adjustment]adjustOutcome{}
	var wantAdjusted, resent int64
	for step := range 400 {
		what := fmt.Sprintf("種子 %#x 第 %d 步", seed, step)
		p := players[r.n(len(players))]
		var err error
		allowed := []error{nil}
		switch op := r.n(20); {
		case op < 3:
			err, allowed = b.Grant(ctx, p), []error{nil, ledger.ErrFull}
		case op < 4:
			err, allowed = b.Seat(ctx, p), []error{nil, ledger.ErrFull}
		case op < 5:
			err = b.Unseat(ctx, p)
		case op < 10:
			x := b.bet(p, strconv.Itoa(r.n(8)), rounds[r.n(len(rounds))], int64(1_000*(1+r.n(3))))
			err = b.PlaceBet(ctx, x)
			allowed = []error{nil, ledger.ErrInsufficient, ledger.ErrEscrowClosed, ledger.ErrKeyConflict, ledger.ErrFull}
			if err == nil {
				placed = append(placed, x)
			}
		case op < 13:
			if len(placed) == 0 {
				continue
			}
			x := placed[r.n(len(placed))]
			s, serr := sim.Refund(x.Stake)
			if r.n(3) > 0 {
				s, serr = sim.Settle(x.Area, x.Stake, rules.Outcome(1+r.n(3)))
			}
			b.ok("了結函式", serr)
			err = b.CloseBet(ctx, ledger.Close{Ref: x.Ref, Round: x.Round, Settlement: s})
			// 局被忘掉之後，同一個注單編號可以押進別的局：拿舊的那一筆來了結，局號不符是內容不合規定。
			allowed = []error{nil, ledger.ErrKeyConflict, ledger.ErrUnknownBet, ledger.ErrInvalid}
		case op < 14:
			err = b.CloseEscrow(ctx, rounds[r.n(len(rounds))])
		default:
			a := gm(fmt.Sprint("g", r.n(10)), p, []int64{500, -500, 3_000, -8_000}[r.n(4)])
			got, aerr := b.Adjust(ctx, a, nil)
			err = aerr
			allowed = []error{nil, ledger.ErrInsufficient, ledger.ErrKeyConflict, ledger.ErrNoAccount, ledger.ErrFull}
			now := b.Stats().EvictedPlayers
			if first, ok := seen[a]; ok {
				if !sameResult(aerr, first.err) || got != first.balance {
					t.Fatalf("%s：重送 GM 調整 %+v 得到 %d %v，第一次是 %d %v", what, a, got, aerr, first.balance, first.err)
				}
				if now > first.evicted {
					resent++
				}
			} else if !errors.Is(aerr, ledger.ErrFull) { // 滿了沒有留紀錄，不算第一次
				seen[a] = adjustOutcome{got, aerr, now}
				if aerr == nil {
					wantAdjusted += a.Amount
				}
			}
		}
		if !slices.ContainsFunc(allowed, func(w error) bool { return errors.Is(err, w) }) {
			t.Fatalf("%s：意外的結果 %v", what, err)
		}
		for _, q := range players {
			if w := b.balance(q); w < 0 {
				t.Fatalf("%s：%s 的餘額 %d 是負的", what, q, w)
			}
		}
		if got := b.adjusted(); got != wantAdjusted {
			t.Fatalf("%s：GM 調整的淨額 %d，第一次就生效的合計是 %d（重送又生效了？）", what, got, wantAdjusted)
		}
		b.conserved(players, rounds)
	}
	return churnStats{Stats: b.Stats(), resentAfterEviction: resent}
}

// sameResult 比較兩次的結果是不是同一種（nil 或同一個哨兵錯誤）。
func sameResult(a, b error) bool {
	for _, e := range []error{ledger.ErrInsufficient, ledger.ErrKeyConflict, ledger.ErrNoAccount, ledger.ErrLimit, ledger.ErrFull} {
		if errors.Is(a, e) || errors.Is(b, e) {
			return errors.Is(a, e) && errors.Is(b, e)
		}
	}
	return a == nil && b == nil
}
