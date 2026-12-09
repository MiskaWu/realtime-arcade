// Package rules 是 games/baccarat/docs/spec/game-rules.md 數值的程式版。規格是唯一來源：
// 改這裡之前先走 /spec-change（改規格、改這裡、重產測試向量），會改變「同種子同注單的結果或結算」時把 Version 加一。
package rules

// Version 是 rules_version（§10）。
const Version = 1

// 牌（§2）：每局全新八副。
const (
	Decks        = 8
	CardsPerDeck = 52
	CardsPerSuit = 13
	Cards        = Decks * CardsPerDeck
	MaxPipRank   = 9  // 這個 rank 以下點數就是 rank，以上（10、J、Q、K）是 0 點
	PointModulo  = 10 // 手牌點數 = 總和 mod 10
)

// 發牌與補牌（§3、§5.1）。
const (
	Positions         = 6 // deal 一律算出 6 個位置
	InitialCards      = 4 // 位置 0–3：閒、莊、閒、莊
	StreamDeal   byte = 1 // 發牌的 PRF stream；counter 是位置
	NaturalMin        = 8 // 任一方兩張不小於這個點數，雙方都不補
	DrawMax           = 5 // 閒兩張、或閒沒補時莊兩張，不超過這個點數就補
)

// bankerDraws 是閒補了 x 時莊補不補（§3 第 4 點）：第 B 個元素的第 x 個位元是 1 就補。B ≥ 8 是天生，走不到這張表。
var bankerDraws = [NaturalMin]uint16{
	0: 0b11_1111_1111,
	1: 0b11_1111_1111,
	2: 0b11_1111_1111,
	3: 0b10_1111_1111, // x ≠ 8
	4: 0b00_1111_1100, // x ∈ 2…7
	5: 0b00_1111_0000, // x ∈ 4…7
	6: 0b00_1100_0000, // x ∈ 6、7
	7: 0,
}

// BankerDraws 回報閒補的第三張是 x 點時，兩張 b 點的莊補不補。
func BankerDraws(b, x uint8) bool { return bankerDraws[b]>>x&1 == 1 }

// Outcome 是一局的結果。零值不是合法的結果。
type Outcome uint8

// 一局的三種結果。
const (
	PlayerWins Outcome = iota + 1
	BankerWins
	Tie
)

// NumOutcomes 是結果的種數。
const NumOutcomes = int(Tie)

// Area 是押注的區。零值不是合法的區。
type Area uint8

// 三個押注區。
const (
	AreaPlayer Area = iota + 1
	AreaBanker
	AreaTie
)

// NumAreas 是區數。
const NumAreas = int(AreaTie)

// Unit 是押注單位（§4）：每筆注是它的正整數倍，莊贏派 19/20 倍才恰為整數。它也是單筆最小的注。
const Unit = 20

// limits 是每位玩家、每局、每區的累計上限（§4）。
var limits = [NumAreas + 1]int64{AreaPlayer: 10_000, AreaBanker: 10_000, AreaTie: 2_000}

// Limit 回傳這一區的累計上限；不是合法的區回 0。
func Limit(a Area) int64 {
	if int(a) > NumAreas {
		return 0
	}
	return limits[a]
}

// Payout 是回報（含本金）對押注的倍數 Num／Den。
type Payout struct{ Num, Den int64 }

// payouts 是派彩表（§4）。
var payouts = [NumAreas + 1][NumOutcomes + 1]Payout{
	AreaPlayer: {PlayerWins: {2, 1}, BankerWins: {0, 1}, Tie: {1, 1}},
	AreaBanker: {PlayerWins: {0, 1}, BankerWins: {39, 20}, Tie: {1, 1}},
	AreaTie:    {PlayerWins: {0, 1}, BankerWins: {0, 1}, Tie: {9, 1}},
}

// PayoutFor 回傳這一區在這個結果下的倍數；區或結果不合法時 ok 為 false。
func PayoutFor(a Area, o Outcome) (p Payout, ok bool) {
	if a < AreaPlayer || a > AreaTie || o < PlayerWins || o > Tie {
		return Payout{}, false
	}
	return payouts[a][o], true
}

// Theory 是一區的理論值（§7.3）：RTP 的既約分數，與每單位押注淨輸贏的變異數。
// 變異數存成乘 10^12 後四捨五入的整數（sim 不用浮點）；要小數的一方自己除。
// 營運統計的 Describe 引用它；窮舉測試核對兩者（TestRTPExhaustive）。
type Theory struct {
	RTPNum, RTPDen int64
	VarianceE12    int64
}

var theories = [NumAreas + 1]Theory{
	AreaPlayer: {19283843717413, 19524993263685, 904_691_489_387},
	AreaBanker: {10732465128097, 10847218479825, 860_018_866_805},
	AreaTie:    {619306544887, 723147898655, 6_974_206_091_623},
}

// TheoryOf 回傳這一區的理論值；不是合法的區時 ok 為 false。
func TheoryOf(a Area) (t Theory, ok bool) {
	if a < AreaPlayer || a > AreaTie {
		return Theory{}, false
	}
	return theories[a], true
}
