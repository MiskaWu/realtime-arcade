package opsstats

import (
	"math"
	"math/big"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// specKind 是 game-rules 裡一種目標的數值，全部從規格的 Markdown 讀出，不經過 rules.go。
type specKind struct {
	name     string   // §5 的名稱
	payout   int64    // §5「擊殺時派彩」的倍數（翻新貨取真品）
	killPPM  int64    // §5 擊殺門檻
	fake     bool     // §5 擊殺時派彩寫了「假貨 0」
	variance *big.Rat // §10 變異數表
	betType  string   // §15 bet_type 依 kind 順序
}

// 驗收 T11 的推導：Describe 的理論 RTP 與變異數要等於從 game-rules 的賠率表（§5、§7）算出來的值，
// 也要等於 §10 的變異數表。派彩只有兩種結果（機率 p 拿 M 倍、否則 0），所以 RTP = M·p、Var = M²·p − RTP²；
// 翻新貨的 p 再乘上不是假貨的機率（§7）。全程用有理數，與 §10 的表逐位相等，不留容許誤差。
func TestTheoryFromSpec(t *testing.T) {
	kinds, fakePPM := readSpec(t)
	want := map[string]specKind{}
	for _, k := range kinds {
		p := big.NewRat(k.killPPM, 1_000_000)
		if k.fake {
			p.Mul(p, big.NewRat(1_000_000-fakePPM, 1_000_000))
		}
		m := big.NewRat(k.payout, 1)
		rtp := new(big.Rat).Mul(m, p)
		v := new(big.Rat).Mul(new(big.Rat).Mul(m, m), p)
		v.Sub(v, new(big.Rat).Mul(rtp, rtp))
		t.Logf("%s：M = %d，p = %s，RTP = M·p = %s，Var = M²·p − RTP² = %s（§10 表 %s）",
			k.name, k.payout, p.FloatString(4), rtp.FloatString(4), v.FloatString(4), k.variance.FloatString(4))
		if rtp.Cmp(big.NewRat(96, 100)) != 0 {
			t.Errorf("%s：從賠率表算出的 RTP 是 %s，§10 定理 3 說是 0.96", k.name, rtp.RatString())
		}
		if v.Cmp(k.variance) != 0 {
			t.Errorf("%s：從賠率表算出的變異數是 %s，§10 的表寫 %s", k.name, v.FloatString(6), k.variance.FloatString(6))
		}
		k.variance = v
		want[k.betType] = k
	}

	d := NewService(amountStore(t), "b1", noon).Describe()
	if len(d.GetTheoreticalRtps()) != len(want) {
		t.Fatalf("Describe 有 %d 列理論 RTP，規格有 %d 種目標", len(d.GetTheoreticalRtps()), len(want))
	}
	for _, r := range d.GetTheoreticalRtps() {
		k, ok := want[r.GetBetType()]
		if !ok {
			t.Errorf("Describe 的 bet_type %q 不在 §15 的清單", r.GetBetType())
			continue
		}
		v, _ := k.variance.Float64()
		if math.Abs(r.GetRtp()-0.96) > 1e-12 || r.PayoutVariancePerUnit == nil || math.Abs(r.GetPayoutVariancePerUnit()-v) > 1e-12 {
			t.Errorf("%s（%s）：Describe 回 RTP %v、變異數 %v，從規格推導是 0.96、%v", k.name, r.GetBetType(), r.GetRtp(), r.GetPayoutVariancePerUnit(), v)
		}
	}
}

var (
	reTimes   = regexp.MustCompile(`(\d+) × bet`)
	reFake    = regexp.MustCompile("`fake = ppm\\(prf\\(FAKE, target_id\\)\\) < ([0-9 ]+)`")
	reBetType = regexp.MustCompile("`([a-z-]+)`")
)

// readSpec 讀 game-rules.md：§5 目標表、§7 假貨門檻、§10 變異數表、§15 的 bet_type。
func readSpec(t *testing.T) (kinds []specKind, fakePPM int64) {
	t.Helper()
	raw, err := os.ReadFile("../../docs/spec/game-rules.md")
	if err != nil {
		t.Fatal(err)
	}
	sections := map[string][]string{}
	var cur string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "## ") {
			cur = strings.Fields(line)[1] // 「5.」「10.」
			continue
		}
		sections[cur] = append(sections[cur], line)
	}
	num := func(s string) int64 {
		n, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(s), " ", ""), 10, 64)
		if err != nil {
			t.Fatalf("規格的數字 %q 讀不出來：%v", s, err)
		}
		return n
	}
	for _, line := range sections["5."] {
		c := cells(line)
		if len(c) < 5 || c[0] != strconv.Itoa(len(kinds)+1) {
			continue
		}
		m := reTimes.FindStringSubmatch(c[4])
		if m == nil {
			t.Fatalf("§5 %s 的擊殺時派彩 %q 讀不出倍數", c[1], c[4])
		}
		kinds = append(kinds, specKind{name: c[1], payout: num(m[1]), killPPM: num(c[3]), fake: strings.Contains(c[4], "假貨 0")})
	}
	if len(kinds) != 5 {
		t.Fatalf("§5 讀到 %d 種目標，應該是 5 種", len(kinds))
	}
	for _, line := range sections["7."] {
		if m := reFake.FindStringSubmatch(line); m != nil {
			fakePPM = num(m[1])
		}
	}
	if fakePPM == 0 {
		t.Fatal("§7 讀不到假貨門檻")
	}
	// §10 的名稱要和 §5 完全相等：前綴比對會讓「顯示卡」同時對到別的名稱，表寫錯列也看不出來。
	rows := make([]int, len(kinds))
	for _, line := range sections["10."] {
		c := cells(line)
		if len(c) != 2 {
			continue
		}
		v, ok := new(big.Rat).SetString(c[1])
		if !ok {
			continue // 表頭與分隔線
		}
		matched := false
		for i := range kinds {
			if kinds[i].name == c[0] {
				kinds[i].variance = v
				rows[i]++
				matched = true
			}
		}
		if !matched {
			t.Fatalf("§10 變異數表的 %q 對不到 §5 的任何目標", c[0])
		}
	}
	for i, n := range rows {
		if n != 1 {
			t.Fatalf("%s 在 §10 變異數表對到 %d 列，應該剛好 1 列", kinds[i].name, n)
		}
	}
	for _, line := range sections["15."] {
		if c := cells(line); len(c) == 2 && c[0] == "`bet_type`" {
			for i, m := range reBetType.FindAllStringSubmatch(c[1], -1) {
				if i < len(kinds) {
					kinds[i].betType = m[1]
				}
			}
		}
	}
	for _, k := range kinds {
		if k.betType == "" {
			t.Fatalf("%s：§15 的 bet_type 沒讀到", k.name)
		}
	}
	return kinds, fakePPM
}

// cells 把 Markdown 表格的一列拆成去掉空白的儲存格；不是表格列就回 nil。
func cells(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
		return nil
	}
	parts := strings.Split(strings.Trim(line, "|"), "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
