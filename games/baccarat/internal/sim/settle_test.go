package sim

import (
	"errors"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// game-rules §4 的派彩表與 §6 的種類，逐格；押注取 20 到上限的每一個合法值。結算只依這一注與本局結果。
func TestSettleTable(t *testing.T) {
	t.Parallel()
	type cell struct {
		kind Kind
		ret  func(a int64) int64
	}
	lose := cell{KindLose, func(int64) int64 { return 0 }}
	push := cell{KindPush, func(a int64) int64 { return a }}
	tests := []struct {
		name  string
		area  rules.Area
		limit int64
		want  [4]cell // 以結果為索引：閒勝、莊勝、和
	}{
		{"閒", rules.AreaPlayer, 10_000, [4]cell{1: {KindPayout, func(a int64) int64 { return 2 * a }}, 2: lose, 3: push}},
		{"莊", rules.AreaBanker, 10_000, [4]cell{1: lose, 2: {KindPayout, func(a int64) int64 { return a + 19*a/20 }}, 3: push}},
		{"和", rules.AreaTie, 2_000, [4]cell{1: lose, 2: lose, 3: {KindPayout, func(a int64) int64 { return 9 * a }}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := rules.Limit(tt.area); got != tt.limit {
				t.Errorf("每局累計上限 %d，應為 %d", got, tt.limit)
			}
			for o := rules.PlayerWins; o <= rules.Tie; o++ {
				want := tt.want[o]
				for a := int64(20); a <= tt.limit; a += 20 {
					s, err := Settle(tt.area, a, o)
					if err != nil || s.Kind != want.kind || s.Return() != want.ret(a) || s.Stake != a {
						t.Fatalf("結果 %d 押 %d：%+v 回報 %d（%v），應為種類 %d 回報 %d", o, a, s, s.Return(), err, want.kind, want.ret(a))
					}
				}
			}
		})
	}
	// 作廢退回一律是純退款，回報恰為本金。
	if s, err := Refund(100); err != nil || s != (Settlement{Kind: KindRefund, Stake: 100}) || s.Return() != 100 {
		t.Errorf("退 100：%+v，回報 %d（%v）", s, s.Return(), err)
	}
}

// 不合規則的輸入要回錯誤，不能算出一個看起來正常的結算。
func TestSettleRejects(t *testing.T) {
	t.Parallel()
	for _, a := range []int64{0, -20, 1, 19, 21, 30} {
		if _, err := Settle(rules.AreaBanker, a, rules.BankerWins); !errors.Is(err, ErrStake) {
			t.Errorf("結算押注 %d：錯誤 %v，應為 ErrStake", a, err)
		}
		if _, err := Refund(a); !errors.Is(err, ErrStake) {
			t.Errorf("退款 %d：錯誤 %v，應為 ErrStake", a, err)
		}
	}
	for _, bad := range []uint8{0, 4, 255} {
		if _, err := Settle(rules.Area(bad), 20, rules.Tie); !errors.Is(err, ErrArea) {
			t.Errorf("區 %d：錯誤 %v，應為 ErrArea", bad, err)
		}
		if _, err := Settle(rules.AreaTie, 20, rules.Outcome(bad)); !errors.Is(err, ErrOutcome) {
			t.Errorf("結果 %d：錯誤 %v，應為 ErrOutcome", bad, err)
		}
	}
}

// 帳本不變量（§6 定理 A–D）在分錄這一層：隨機的玩家、注、作廢與發牌，走真正的發牌、結算與分錄。任何時刻總和不變、
// 玩家與託管不為負；局結束時託管為 0；玩家的淨變化等於回報減押注。重複、亂序、重送、併發在 internal/ledger 的契約測試。
func TestLedgerInvariants(t *testing.T) {
	t.Parallel()
	for _, seed := range append(fixedSeeds(20), randomSeed()) {
		r := rng(seed)
		const players, start = 4, 3_000
		wallets := [players]int64{start, start, start, start}
		var escrow, house int64
		apply := func(p int, entries []Entry) {
			if len(entries) == 0 {
				t.Fatalf("種子 %#x：沒有分錄", seed)
			}
			accounts := [NumAccounts]*int64{Wallet: &wallets[p], Escrow: &escrow, House: &house}
			for _, e := range entries {
				*accounts[e.From] -= e.Amount
				*accounts[e.To] += e.Amount
			}
			sum := escrow + house
			for _, w := range wallets {
				sum += w
			}
			if sum != players*start || wallets[p] < 0 || escrow < 0 {
				t.Fatalf("種子 %#x：玩家 %v 託管 %d 莊家 %d，總和 %d 應為 %d", seed, wallets, escrow, house, sum, players*start)
			}
		}
		type bet struct {
			player int
			area   rules.Area
			stake  int64
		}
		for range 300 {
			want := wallets
			var bets []bet
			for range r.n(9) {
				b := bet{int(r.n(players)), rules.Area(1 + r.n(3)), int64(20 * (1 + r.n(50)))}
				if b.stake > wallets[b.player] {
					continue
				}
				apply(b.player, BetEntries(b.stake))
				want[b.player] -= b.stake
				bets = append(bets, b)
			}
			void, s := r.n(8) == 0, r.seed()
			outcome := Resolve(Deal(&s)).Outcome
			for _, b := range bets {
				settled, err := Settle(b.area, b.stake, outcome)
				if void {
					settled, err = Refund(b.stake)
				}
				if err != nil {
					t.Fatalf("種子 %#x：%+v：%v", seed, b, err)
				}
				apply(b.player, settled.Entries())
				want[b.player] += settled.Return()
			}
			if escrow != 0 || wallets != want {
				t.Fatalf("種子 %#x：局結束時託管 %d、玩家 %v，應為 0、%v", seed, escrow, wallets, want)
			}
		}
	}
}
