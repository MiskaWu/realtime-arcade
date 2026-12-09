package sim

import (
	"errors"
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// 結算的輸入不合規則。牌桌在收注時就擋掉了，走到這裡代表程式有錯。
var (
	ErrStake   = errors.New("押注不是押注單位的正整數倍")
	ErrArea    = errors.New("不是合法的押注區")
	ErrOutcome = errors.New("不是合法的結果")
)

// Kind 是帳本交易的種類（§6）。零值不是合法的種類。
type Kind uint8

// 交易的五種種類。
const (
	KindBet    Kind = iota + 1 // 押注
	KindLose                   // 輸
	KindPush                   // 和局退注
	KindPayout                 // 派彩
	KindRefund                 // 純退款（作廢）
)

// NumKinds 是種類的個數。
const NumKinds = int(KindRefund)

// Settlement 是一注的了結：結算或作廢退款。
type Settlement struct {
	Kind  Kind
	Stake int64 // 本金
	Win   int64 // 贏得的積分，不含本金；只有派彩不是 0
}

// Return 是回報（含本金）。
func (s Settlement) Return() int64 {
	if s.Kind == KindLose {
		return 0
	}
	return s.Stake + s.Win
}

// Settle 照本局結果結算一注（§4）。
func Settle(area rules.Area, stake int64, o rules.Outcome) (Settlement, error) {
	if err := checkStake(stake); err != nil {
		return Settlement{}, err
	}
	if rules.Limit(area) == 0 {
		return Settlement{}, fmt.Errorf("結算區 %d：%w", area, ErrArea)
	}
	p, ok := rules.PayoutFor(area, o)
	if !ok {
		return Settlement{}, fmt.Errorf("結算結果 %d：%w", o, ErrOutcome)
	}
	s := Settlement{Stake: stake}
	switch p.Num {
	case 0:
		s.Kind = KindLose
	case p.Den:
		s.Kind = KindPush
	default:
		s.Kind = KindPayout
		s.Win = stake*p.Num/p.Den - stake
	}
	return s, nil
}

// Refund 是作廢局的一注：純退款。
func Refund(stake int64) (Settlement, error) {
	if err := checkStake(stake); err != nil {
		return Settlement{}, err
	}
	return Settlement{Kind: KindRefund, Stake: stake}, nil
}

func checkStake(stake int64) error {
	if stake <= 0 || stake%rules.Unit != 0 {
		return fmt.Errorf("押注 %d：%w", stake, ErrStake)
	}
	return nil
}

// Account 是帳戶（§6）。
type Account uint8

// 本遊戲的三種帳戶。
const (
	Wallet Account = iota // W[p]：玩家的積分
	Escrow                // E[r]：一局的託管
	House                 // H：莊家
)

// NumAccounts 是帳戶的種數。
const NumAccounts = int(House) + 1

// Entry 是一筆分錄：從 From 移 Amount 積分到 To。
type Entry struct {
	From, To Account
	Amount   int64
}

// BetEntries 是注被接受的分錄。
func BetEntries(stake int64) []Entry {
	return []Entry{{From: Wallet, To: Escrow, Amount: stake}}
}

// Entries 是這筆了結的分錄（§6）。
func (s Settlement) Entries() []Entry {
	if s.Kind == KindLose {
		return []Entry{{From: Escrow, To: House, Amount: s.Stake}}
	}
	entries := []Entry{{From: Escrow, To: Wallet, Amount: s.Stake}}
	if s.Win > 0 {
		entries = append(entries, Entry{From: House, To: Wallet, Amount: s.Win})
	}
	return entries
}
