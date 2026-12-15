package sim

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

type dealVector struct {
	Seed        string   `json:"seed"`
	Commit      string   `json:"commit"`
	PRF         []string `json:"prf"`
	Cards       []Card   `json:"cards"`
	Used        uint8    `json:"used"`
	PlayerDrew  bool     `json:"player_drew"`
	BankerDrew  bool     `json:"banker_drew"`
	PlayerPoint uint8    `json:"player_point"`
	BankerPoint uint8    `json:"banker_point"`
	Outcome     string   `json:"outcome"`
	Returns     []int64  `json:"returns"`
}

// 共用的測試向量：期望值由 shared/gen_deal_vectors.py 從規格另寫一份算出，不從 Go 的實作推導；前端的驗算可以跑同一份。
// 承諾、PRF、6 個位置、補牌、勝方、三區的回報逐項相等。
func TestDealVectors(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../shared/testdata/deal_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		RulesVersion int          `json:"rules_version"`
		Stake        int64        `json:"stake"`
		Vectors      []dealVector `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.RulesVersion != rules.Version {
		t.Fatalf("向量是 rules_version %d，程式是 %d：規則改了要重產向量", file.RulesVersion, rules.Version)
	}
	outcomes := map[string]rules.Outcome{"player": rules.PlayerWins, "banker": rules.BankerWins, "tie": rules.Tie}
	seen := map[string]int{}
	for i, v := range file.Vectors {
		b, err := hex.DecodeString(v.Seed)
		if err != nil || len(b) != 32 || len(v.PRF) != rules.Positions || len(v.Returns) != rules.NumAreas {
			t.Fatalf("向量 %d 格式不對：%v", i, err)
		}
		seed := fairness.Seed(b)
		if commit := fairness.Commit(&seed); hex.EncodeToString(commit[:]) != v.Commit {
			t.Errorf("向量 %d：承諾 %x，應為 %s", i, commit, v.Commit)
		}
		for k, want := range v.PRF {
			if got := fairness.PRF(&seed, 1, uint64(k)); strconv.FormatUint(got, 10) != want {
				t.Errorf("向量 %d：PRF(%d) = %d，應為 %s", i, k, got, want)
			}
		}
		cards := Deal(&seed)
		if !slices.Equal(cards[:], v.Cards) {
			t.Errorf("向量 %d：牌 %v，應為 %v", i, cards, v.Cards)
		}
		want := Result{v.Used, v.PlayerDrew, v.BankerDrew, v.PlayerPoint, v.BankerPoint, outcomes[v.Outcome]}
		if got := Resolve(cards); got != want {
			t.Errorf("向量 %d：%+v，應為 %+v", i, got, want)
		}
		for a, ret := range v.Returns {
			s, err := Settle(rules.Area(a+1), file.Stake, want.Outcome)
			if err != nil || s.Return() != ret {
				t.Errorf("向量 %d 區 %d：回報 %d（%v），應為 %d", i, a+1, s.Return(), err, ret)
			}
		}
		seen[v.Outcome]++
		seen[fmt.Sprintf("閒補 %t 莊補 %t", v.PlayerDrew, v.BankerDrew)]++
	}
	if len(seen) != 7 { // 三種結果與四種補牌情形都要有
		t.Errorf("向量只涵蓋 %v", seen)
	}
}

// Deal 等於 §5.2 的虛擬碼（整副 416 張真的排開再交換），而且 6 張互不相同：固定種子加一個隨機種子，各 5,000 局。
func TestDealMatchesSpecShuffle(t *testing.T) {
	t.Parallel()
	for _, start := range append(fixedSeeds(4), randomSeed()) {
		r := rng(start)
		for range 5_000 {
			seed := r.seed()
			var a [416]Card
			for c := range a {
				a[c] = Card(c)
			}
			for i := range uint64(6) {
				j := i + fairness.Uniform(fairness.PRF(&seed, 1, i), 416-i)
				a[i], a[j] = a[j], a[i]
			}
			if got := Deal(&seed); !slices.Equal(got[:], a[:6]) {
				t.Fatalf("起始種子 %#x，局種子 %x：牌 %v，應為 %v", start, seed, got, a[:6])
			}
		}
	}
}

// game-rules §2：416 個編號依「副、花色、牌面」排列，0 點 128 張、1–9 點各 32 張。
func TestCardMapping(t *testing.T) {
	t.Parallel()
	var points [10]int
	for c := range Card(416) {
		// 期望值由規格的排列順序算：一副 52 張、一種花色 13 張，依序排下去。
		rest := int(c)
		deck, rest := rest/52, rest%52
		suit, rank := rest/13, rest%13+1
		point := rank
		if rank >= 10 {
			point = 0
		}
		if c.Deck() != deck || c.Suit() != suit || c.Rank() != rank || int(c.Point()) != point {
			t.Fatalf("牌 %d：副 %d 花色 %d 牌面 %d 點數 %d，應為 %d、%d、%d、%d", c, c.Deck(), c.Suit(), c.Rank(), c.Point(), deck, suit, rank, point)
		}
		points[c.Point()]++
	}
	if want := [10]int{128, 32, 32, 32, 32, 32, 32, 32, 32, 32}; points != want {
		t.Errorf("各點數張數 %v，應為 %v", points, want)
	}
}

// 憲法第 2 條：同種子同輸入同結果，發牌、補牌與三區的結算都算。make verify-l1 以 -count=20 -race 跑這一支；
// 平行的子測試以不同順序重算，有共用狀態時順序會改變結果，或被 race 偵測到。
func TestDeterminism(t *testing.T) {
	t.Parallel()
	type outcome struct {
		cards   [rules.Positions]Card
		result  Result
		returns [rules.NumAreas + 1]int64
	}
	play := func(seed fairness.Seed) (o outcome) {
		o.cards = Deal(&seed)
		o.result = Resolve(o.cards)
		for a := rules.AreaPlayer; a <= rules.AreaTie; a++ {
			s, err := Settle(a, 100, o.result.Outcome)
			if err != nil {
				panic(err) // 100 是合法的押注，三區都不該錯
			}
			o.returns[a] = s.Return()
		}
		return o
	}
	r := rng(7)
	seeds := make([]fairness.Seed, 500)
	want := make([]outcome, len(seeds))
	for i := range seeds {
		seeds[i] = r.seed()
		want[i] = play(seeds[i])
	}
	if want[0].cards == want[1].cards {
		t.Error("不同的種子得到同一副牌")
	}
	for step := range 4 {
		t.Run(strconv.Itoa(step), func(t *testing.T) {
			t.Parallel()
			for k := range seeds {
				i := (k*[]int{1, 3, 7, 9}[step] + step*101) % len(seeds) // 步長與 500 互質：順序不同、每個種子都輪到
				if got := play(seeds[i]); got != want[i] {
					t.Fatalf("種子 %x：第二次 %+v，第一次 %+v", seeds[i], got, want[i])
				}
			}
		})
	}
}
