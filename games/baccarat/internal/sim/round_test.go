package sim

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
)

// game-rules §3 的補牌規則，手抄成表，不從實作推導。D 補、- 停。
var (
	// 兩張 0–7 點（8、9 是天生）：閒補不補；閒沒補時，莊補不補。兩者相同。
	specDrawRow = "DDDDDD--"
	// 閒補了第三張時：列是莊兩張 0–7 點，欄是閒第三張 0–9 點。
	specBankerDraws = [8]string{
		"DDDDDDDDDD", // 0：一律補
		"DDDDDDDDDD", // 1：一律補
		"DDDDDDDDDD", // 2：一律補
		"DDDDDDDD-D", // 3：x ≠ 8
		"--DDDDDD--", // 4：x ∈ 2…7
		"----DDDD--", // 5：x ∈ 4…7
		"------DD--", // 6：x ∈ 6、7
		"----------", // 7：不補
	}
)

// specResolve 照 §3 的文字與上面的表算，當作對照。
func specResolve(v [6]uint8) Result {
	p, b := (v[0]+v[2])%10, (v[1]+v[3])%10
	r := Result{Used: 4}
	if p < 8 && b < 8 {
		r.PlayerDrew = specDrawRow[p] == 'D'
		if r.PlayerDrew {
			r.Used = 5
			p = (p + v[4]) % 10
			if specBankerDraws[b][v[4]] == 'D' {
				r.BankerDrew = true
				r.Used = 6
				b = (b + v[5]) % 10
			}
		} else if specDrawRow[b] == 'D' {
			r.BankerDrew = true
			r.Used = 5
			b = (b + v[4]) % 10
		}
	}
	r.PlayerPoint, r.BankerPoint = p, b
	switch {
	case p > b:
		r.Outcome = rules.PlayerWins
	case p < b:
		r.Outcome = rules.BankerWins
	default:
		r.Outcome = rules.Tie
	}
	return r
}

// 補牌規則逐格：六個位置的點數全部 10^6 種組合，補不補、用掉幾張、點數、勝方都等於 §3 的表。
// 組合含沒用到的位置，所以也斷言沒用到的牌不影響結果（RTP 窮舉依賴這一點）。
func TestDrawRules(t *testing.T) {
	t.Parallel()
	var v [6]uint8
	for i := range 1_000_000 {
		for k, n := 0, i; k < 6; k, n = k+1, n/10 {
			v[k] = uint8(n % 10)
		}
		if got, want := ResolvePoints(v), specResolve(v); got != want {
			t.Fatalf("點數 %v：得到 %+v，規格是 %+v", v, got, want)
		}
	}
}
