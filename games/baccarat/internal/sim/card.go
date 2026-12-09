package sim

import "github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"

// Card 是牌的編號，[0, 416)（§2）。
type Card uint16

// Deck 回傳第幾副，0–7。只用於區分，不影響規則。
func (c Card) Deck() int { return int(c) / rules.CardsPerDeck }

// Suit 回傳花色：0 黑桃、1 紅心、2 方塊、3 梅花。
func (c Card) Suit() int { return int(c) % rules.CardsPerDeck / rules.CardsPerSuit }

// Rank 回傳牌面：1 = A、2–10、11 = J、12 = Q、13 = K。
func (c Card) Rank() int { return int(c)%rules.CardsPerSuit + 1 }

// Point 回傳點數 0–9。
func (c Card) Point() uint8 {
	if r := c.Rank(); r <= rules.MaxPipRank {
		return uint8(r)
	}
	return 0
}
