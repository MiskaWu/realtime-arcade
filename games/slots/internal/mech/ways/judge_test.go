package ways

import (
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// window 把盤面（上／中／下三列，每列由第 1 輪到最後一輪）轉成 Spin.Window 的順序：第 1 輪由上到下，再第 2 輪…。
func window(tb testing.TB, t *sim.Title, board string) []sim.Symbol {
	tb.Helper()
	rows := strings.Split(board, "/")
	w := make([]sim.Symbol, t.Reels*len(rows))
	for row, line := range rows {
		for reel, s := range syms(tb, t, line) {
			w[reel*len(rows)+row] = s
		}
	}
	return w
}

// 連消要知道哪些格子中獎（engine.md §5.7 第 2 步）：成立的符號在它連到的那幾輪裡，是它或 wild 的格子；不同符號的聯集。
// 盤面同 TestWaysEvaluation 的 nonce 62：EMERALD 3 連、KING 與 QUEEN 4 連；第 5 輪沒有人連到，整輪不動。
func TestJudgeMarksHits(t *testing.T) {
	t.Parallel()
	q := neonQuarry(t)
	tt := q.Model
	j, ok := q.Mechanics[0].(mech.Judge)
	if !ok {
		t.Fatal("ways 沒有實作 mech.Judge")
	}
	w := window(t, tt, "Q J J A A / K W W Q D / E Q R K D")
	hit := make([]bool, len(w))
	prev := []sim.Win{{Line: 9}}
	wins := j.Judge(w, hit, prev)
	if want := evaluate(t, tt, q.Mechanics[0], "Q J J A A / K W W Q D / E Q R K D"); !slices.Equal(wins[1:], want) || wins[0] != prev[0] {
		t.Errorf("贏分 %v，要接在原本的 %v 後面、與 Apply 相同 %v", wins, prev, want)
	}
	// x 是中獎的格子，排法同盤面。
	if got, want := marks(hit, len(w)/tt.Reels), "x . . . . / x x x x . / x x . x ."; got != want {
		t.Errorf("中獎格子\n得到 %s\n要   %s", got, want)
	}
	// 沒有中獎：不付錢，中獎格子原樣不動（呼叫端先清，Judge 只設 true）。
	hit = []bool{true, false, false, false, false, false, false, false, false, false, false, false, false, false, false}
	if wins := j.Judge(window(t, tt, "R D A K B / Q D K R A / B J R E K"), hit, nil); len(wins) != 0 || !hit[0] || slices.Contains(hit[1:], true) {
		t.Errorf("沒中獎的盤面：贏分 %v、格子 %v", wins, hit)
	}
	// hit 可以是 nil：只要贏分（Apply 就是這樣用）。
	if wins := j.Judge(w, nil, nil); !slices.Equal(wins, evaluate(t, tt, q.Mechanics[0], "Q J J A A / K W W Q D / E Q R K D")) {
		t.Errorf("hit 是 nil：%v", wins)
	}
}

func marks(hit []bool, rows int) string {
	reels := len(hit) / rows
	lines := make([]string, rows)
	for row := range rows {
		cells := make([]string, reels)
		for reel := range reels {
			cells[reel] = "."
			if hit[reel*rows+row] {
				cells[reel] = "x"
			}
		}
		lines[row] = strings.Join(cells, " ")
	}
	return strings.Join(lines, " / ")
}
