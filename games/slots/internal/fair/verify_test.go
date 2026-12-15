package fair_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 誠實的局都通過驗算：三個版本、每種線注、有贏與沒贏的局。
func TestVerifyAcceptsHonestRounds(t *testing.T) {
	t.Parallel()
	cat := catalog(t)
	seed := vectorSeed()
	won := 0
	for _, tl := range cat.Titles() {
		for _, v := range tl.Versions {
			for nonce := range uint64(100) {
				r, err := fair.Play(v.Machine, seed, fair.Input{ClientSeed: vectorClient, Nonce: nonce, LineBet: tl.LineBets[nonce%uint64(len(tl.LineBets))]})
				if err != nil {
					t.Fatal(err)
				}
				if r.TotalWin > 0 {
					won++
				}
				if err := fair.Verify(seed, r, cat.Machine); err != nil {
					t.Errorf("%s 序號 %d 驗算失敗：%v", v.ID, nonce, err)
				}
			}
		}
	}
	if won < 50 {
		t.Errorf("只有 %d 局有贏分，測試沒有涵蓋贏分明細", won)
	}
}

// 規格 game-rules §9：任何欄位被改都驗算失敗，並指出不一致的欄位。
// 底本是 rtp96 序號 6901：五條線中獎、總贏分 208 倍，線注 5。
func TestVerifyDetectsTampering(t *testing.T) {
	t.Parallel()
	cat := catalog(t)
	seed := vectorSeed()
	base := func() fair.Round {
		r, err := fair.Play(neon(t, "rtp96"), seed, fair.Input{ClientSeed: vectorClient, Nonce: 6901, LineBet: 5})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	other := neon(t, "rtp94")
	bm, vm := bonusMachine(t), valueMachine(t)
	find := func(h [32]byte) (*sim.Machine, bool) {
		if h == bm.Hash() {
			return bm, true
		}
		if h == vm.Hash() {
			return vm, true
		}
		return cat.Machine(h)
	}
	bonusOf := func() (fair.Round, int) { return bonusRound(t, bm, seed, find) }
	bonus, w := bonusOf()
	valueOf := func() fair.Round { return valueRound(t, vm, seed, find) }
	otherSeed := seed
	otherSeed[31] ^= 1

	covered := make(map[string]bool)
	for _, tc := range []struct {
		field string // 改了 Round 的哪個欄位
		name  string
		edit  func(*fair.Round)
		want  []string // 至少要指出這些欄位
	}{
		{"ClientSeed", "換玩家種子", func(r *fair.Round) { r.ClientSeed = "player-seed-02" }, []string{"stops[0]"}},
		{"ClientSeed", "不合法的玩家種子", func(r *fair.Round) { r.ClientSeed = "" }, []string{"client_seed"}},
		{"Nonce", "換序號", func(r *fair.Round) { r.Nonce++ }, []string{"stops[1]"}},
		{"Nonce", "序號超過上限", func(r *fair.Round) { r.Nonce = fair.MaxNonce + 1 }, []string{"nonce"}},
		{"LineBet", "改小線注", func(r *fair.Round) { r.LineBet = 1 }, []string{"total_bet", "wins[0].amount", "total_win"}},
		{"LineBet", "改大線注", func(r *fair.Round) { r.LineBet = 10 }, []string{"total_bet", "wins[0].amount", "total_win"}},
		{"LineBet", "線注為 0", func(r *fair.Round) { r.LineBet = 0 }, []string{"line_bet"}},
		{"LineBet", "線注是負的", func(r *fair.Round) { r.LineBet = -5 }, []string{"line_bet"}},
		{"LineBet", "線注與總押注一起改", func(r *fair.Round) { r.LineBet, r.TotalBet = 10, 100 }, []string{"wins[0].amount", "wins[4].amount", "total_win"}},
		{"TitleID", "換款式", func(r *fair.Round) { r.TitleID = "other" }, []string{"title_id"}},
		{"VersionID", "換版本 id", func(r *fair.Round) { r.VersionID = "rtp94" }, []string{"version_id"}},
		{"VersionHash", "不存在的版本雜湊", func(r *fair.Round) { r.VersionHash[0] ^= 1 }, []string{"version_hash"}},
		{"VersionHash", "換成別的版本", func(r *fair.Round) { r.VersionHash = other.Hash() }, []string{"commit", "version_id"}},
		{"VersionHash", "整套換成別的版本", func(r *fair.Round) {
			// 伺服器看到 client_seed 之後換版本：其他欄位都照新版本算，只有承諾早就公開、改不了。
			commit := r.Commit
			swapped, err := fair.Play(other, seed, r.Input)
			if err != nil {
				t.Fatal(err)
			}
			*r = swapped
			r.Commit = commit
		}, []string{"commit"}},
		{"RulesVersion", "換規則版本", func(r *fair.Round) { r.RulesVersion = 2 }, []string{"rules_version"}},
		{"Commit", "換承諾", func(r *fair.Round) { r.Commit[7] ^= 0x80 }, []string{"commit"}},
		{"Stops", "改停點", func(r *fair.Round) { r.Stops[2]++ }, []string{"stops[2]"}},
		{"Stops", "少一個停點", func(r *fair.Round) { r.Stops = r.Stops[:4] }, []string{"stops"}},
		{"Window", "改盤面一格", func(r *fair.Round) { r.Window[14] = "SEVEN" }, []string{"window[14]"}},
		{"Window", "多一格盤面", func(r *fair.Round) { r.Window = append(r.Window, "SEVEN") }, []string{"window"}},
		{"Wins", "少一條線", func(r *fair.Round) { r.Wins = r.Wins[:4] }, []string{"wins"}},
		{"Wins", "多一條線", func(r *fair.Round) { r.Wins = append(r.Wins, r.Wins[0]) }, []string{"wins"}},
		{"Wins", "順序對調", func(r *fair.Round) { r.Wins[0], r.Wins[1] = r.Wins[1], r.Wins[0] }, []string{"wins[0].line", "wins[1].line"}},
		{"Wins.Line", "改線號", func(r *fair.Round) { r.Wins[0].Line = 3 }, []string{"wins[0].line"}},
		{"Wins.Symbol", "改符號（同分的 WILD 記成別的）", func(r *fair.Round) { r.Wins[3].Symbol = "GRAPE" }, []string{"wins[3].symbol"}},
		{"Wins.Count", "改連線數", func(r *fair.Round) { r.Wins[1].Count = 4 }, []string{"wins[1].count"}},
		{"Wins.Multiplier", "改倍數", func(r *fair.Round) { r.Wins[1].Multiplier++ }, []string{"wins[1].multiplier"}},
		{"Wins.Amount", "改贏分", func(r *fair.Round) { r.Wins[4].Amount-- }, []string{"wins[4].amount"}},
		{"TotalBet", "改總押注", func(r *fair.Round) { r.TotalBet++ }, []string{"total_bet"}},
		{"TotalWin", "改總贏分", func(r *fair.Round) { r.TotalWin = 0 }, []string{"total_win"}},
		{"TotalWin", "溢位也算得出來", func(r *fair.Round) { r.TotalWin = -r.TotalWin }, []string{"total_win"}},
		// 以下換成假的追加流程的局（bonusRound）：觸發後同一局再轉兩轉，第 w 轉有贏分。
		{"Subs", "少一轉", func(r *fair.Round) { *r, _ = bonusOf(); r.Subs = r.Subs[:1] }, []string{"subs"}},
		{"Subs", "沒觸發的局多一轉", func(r *fair.Round) { r.Subs = []fair.Sub{bonus.Subs[0]} }, []string{"subs"}},
		{"Subs.Index", "改轉次", func(r *fair.Round) { *r, _ = bonusOf(); r.Subs[1].Index = 9 }, []string{"subs[1].index"}},
		{"Subs.Stops", "改子局的停點", func(r *fair.Round) { *r, _ = bonusOf(); r.Subs[0].Stops[1] = (r.Subs[0].Stops[1] + 1) % 3 }, []string{"subs[0].stops[1]"}},
		{"Subs.Window", "改子局的盤面", func(r *fair.Round) { *r, _ = bonusOf(); r.Subs[0].Window[2] = flip(r.Subs[0].Window[2]) }, []string{"subs[0].window[2]"}},
		{"Subs.Wins", "子局贏分沒乘倍數", func(r *fair.Round) {
			*r, _ = bonusOf()
			r.Subs[w].Wins[0].Multiplier /= 3
			r.Subs[w].Wins[0].Amount /= 3
		}, []string{fmt.Sprintf("subs[%d].wins[0].multiplier", w), fmt.Sprintf("subs[%d].wins[0].amount", w)}},
		{"Subs.Wins", "藏掉子局的贏分", func(r *fair.Round) { *r, _ = bonusOf(); r.Subs[w].Wins = nil }, []string{fmt.Sprintf("subs[%d].wins", w)}},
		// 以下換成假的鎖定重轉的局（valueRound）：基本局記面額，之後兩轉子局只有面額（engine.md §5.6、§11）。
		{"Values", "改基本局的面額", func(r *fair.Round) { *r = valueOf(); r.Values[0]++ }, []string{"values[0]"}},
		{"Values", "沒觸發的局多了面額", func(r *fair.Round) { r.Values = make([]int64, len(r.Window)) }, []string{"values"}},
		{"Values", "藏掉基本局的面額", func(r *fair.Round) { *r = valueOf(); r.Values = nil }, []string{"values"}},
		{"Subs.Values", "改某一轉的面額", func(r *fair.Round) { *r = valueOf(); r.Subs[1].Values[2] = 7 }, []string{"subs[1].values[2]"}},
		{"Subs.Values", "藏掉某一轉的面額", func(r *fair.Round) { *r = valueOf(); r.Subs[0].Values = nil }, []string{"subs[0].values"}},
	} {
		r := base()
		tc.edit(&r)
		expectMismatch(t, tc.name, fair.Verify(seed, r, find), tc.want)
		covered[tc.field] = true
	}
	expectMismatch(t, "換伺服器種子", fair.Verify(otherSeed, base(), cat.Machine), []string{"commit", "stops[0]"})
	// 款式資料找錯了（回傳別的版本）也要抓到。
	expectMismatch(t, "找錯款式資料", fair.Verify(seed, base(), func([32]byte) (*sim.Machine, bool) { return other, true }), []string{"version_hash"})

	// 紀錄的每一個欄位都要在上面有反例；之後加欄位卻忘了驗算，會在這裡失敗。
	for _, f := range roundFields() {
		if !covered[f] {
			t.Errorf("欄位 %s 沒有竄改的反例", f)
		}
	}
	if err := fair.Verify(seed, base(), cat.Machine); err != nil {
		t.Errorf("對照：沒改的底本應該通過：%v", err)
	}
}

func roundFields() []string {
	var out []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[fair.Round]()) {
		if !f.Anonymous {
			out = append(out, f.Name)
		}
	}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[fair.Win]()) {
		out = append(out, "Wins."+f.Name)
	}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[fair.Sub]()) {
		out = append(out, "Subs."+f.Name)
	}
	return out
}

// tripleStep 是測試款式的判獎：三輪同符號付錢。
type tripleStep struct{}

func (tripleStep) Apply(s *sim.Spin) error {
	a := s.At(0, 0)
	if s.At(1, 0) == a && s.At(2, 0) == a {
		s.AddWin(sim.Win{Line: 1, Symbol: a, Count: 3, Multiplier: s.Title().Pays[a][3]})
	}
	return nil
}

// bonusStep 是假的追加流程（engine.md §5.5 第 3 步）：第 1 輪停在 BAR 時，接著同一個亂數序列再抽兩轉子局的停點，
// 子局三輪同符號付 3 倍。fair 不認得任何機制，只照 sim 的結果記錄與重算，所以用假的流程就能驗子局的每個欄位。
type bonusStep struct{}

func (bonusStep) Apply(s *sim.Spin) error {
	if s.At(0, 0) != 1 {
		return nil
	}
	strip := []sim.Symbol{0, 0, 1}
	for range 2 {
		stops, window := make([]int, 3), make([]sim.Symbol, 3)
		for reel := range 3 {
			v, err := s.Draw(uint64(len(strip)))
			if err != nil {
				return err
			}
			stops[reel], window[reel] = int(v), strip[v]
		}
		var wins []sim.Win
		if window[0] == window[1] && window[1] == window[2] {
			wins = append(wins, sim.Win{Symbol: window[0], Count: 3, Multiplier: 3 * s.Title().Pays[window[0]][3]})
		}
		s.AddSub(sim.Sub{Stops: stops, Window: window, Wins: wins})
	}
	return nil
}

func bonusMachine(tb testing.TB) *sim.Machine {
	tb.Helper()
	title := &sim.Title{
		ID: "test", Name: "測試", Reels: 3, Rows: 1,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "B", ID: "BAR", Kind: sim.Normal}},
		Pays:    [][]int64{{0, 0, 0, 8}, {0, 0, 0, 60}},
	}
	strip := []sim.Symbol{0, 0, 1}
	m, err := sim.NewMachine(sim.Config{Title: title, Version: "bonus", Hash: [32]byte{0xb0}, Strips: [][]sim.Symbol{strip, strip, strip}, Units: 10, Steps: []sim.Step{tripleStep{}, bonusStep{}}})
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// bonusRound 找第一個觸發、而且有一轉子局有贏分的序號；回傳那一局與有贏分的轉。
func bonusRound(tb testing.TB, m *sim.Machine, seed fair.Seed, find func([32]byte) (*sim.Machine, bool)) (fair.Round, int) {
	tb.Helper()
	for nonce := range uint64(200) {
		r, err := fair.Play(m, seed, fair.Input{ClientSeed: vectorClient, Nonce: nonce, LineBet: 5})
		if err != nil {
			tb.Fatal(err)
		}
		for w, s := range r.Subs {
			if len(s.Wins) > 0 {
				if len(r.Subs) != 2 || r.Subs[1].Index != 2 {
					tb.Fatalf("序號 %d：子局 %+v，應為兩轉、轉次 1 起", nonce, r.Subs)
				}
				var sum int64
				for _, x := range r.Wins {
					sum += x.Amount
				}
				for _, s := range r.Subs {
					for _, x := range s.Wins {
						sum += x.Amount
					}
				}
				if r.TotalWin != sum {
					tb.Fatalf("序號 %d：總贏分 %d，基本局加子局是 %d", nonce, r.TotalWin, sum)
				}
				if err := fair.Verify(seed, r, find); err != nil {
					tb.Fatalf("對照：沒改的子局底本應該通過：%v", err)
				}
				return r, w
			}
		}
	}
	tb.Fatal("200 局裡找不到觸發而且子局有贏分的局")
	return fair.Round{}, 0
}

func flip(id string) string {
	if id == "BAR" {
		return "ACE"
	}
	return "BAR"
}

func expectMismatch(tb testing.TB, name string, err error, want []string) {
	tb.Helper()
	var ve *fair.VerifyError
	if !errors.Is(err, fair.ErrVerify) || !errors.As(err, &ve) {
		tb.Errorf("%s：錯誤是 %v，應為驗算失敗", name, err)
		return
	}
	got := make([]string, len(ve.Mismatches))
	for i, m := range ve.Mismatches {
		got[i] = m.Field
		if m.Recorded == m.Computed {
			tb.Errorf("%s：%s 列成不一致，兩邊卻都是 %q", name, m.Field, m.Recorded)
		}
		if !strings.Contains(err.Error(), m.Field) {
			tb.Errorf("%s：錯誤訊息 %q 沒有指出 %s", name, err, m.Field)
		}
	}
	for _, f := range want {
		if !slices.Contains(got, f) {
			tb.Errorf("%s：指出 %v，應該包含 %s", name, got, f)
		}
	}
}

// valueStep 是假的鎖定重轉（engine.md §5.6）：第 1 輪停在 BAR 時，接著同一個亂數序列替每一格抽面額（0 = 空格）記在基本局，
// 再記兩轉只有面額的子局（第 2 轉把第 3 格補上 20），最後收一筆面額總和。fair 只照 sim 的結果記錄與重算，用假的流程就能驗面額的每個欄位。
type valueStep struct{}

func (valueStep) Apply(s *sim.Spin) error {
	if s.At(0, 0) != 1 {
		return nil
	}
	values := make([]int64, len(s.Window()))
	for i := range values {
		v, err := s.Draw(3)
		if err != nil {
			return err
		}
		values[i] = int64(v) * 10
	}
	values[0] = 30 // 觸發的那一格一定有面額
	s.SetValues(values)
	first := slices.Clone(values)
	second := slices.Clone(values)
	second[2] += 20
	s.AddSub(sim.Sub{Values: first})
	s.AddSub(sim.Sub{Values: second})
	var sum int64
	for _, v := range second {
		sum += v
	}
	s.AddWin(sim.Win{Symbol: 1, Count: 3, Multiplier: sum})
	return nil
}

func valueMachine(tb testing.TB) *sim.Machine {
	tb.Helper()
	title := &sim.Title{
		ID: "test", Name: "測試", Reels: 3, Rows: 1,
		Symbols: []sim.SymbolDef{{Code: "A", ID: "ACE", Kind: sim.Normal}, {Code: "B", ID: "BAR", Kind: sim.Normal}},
		Pays:    [][]int64{{0, 0, 0, 8}, {0, 0, 0, 60}},
	}
	strip := []sim.Symbol{0, 0, 1}
	m, err := sim.NewMachine(sim.Config{Title: title, Version: "value", Hash: [32]byte{0xc0}, Strips: [][]sim.Symbol{strip, strip, strip}, Units: 10, Steps: []sim.Step{tripleStep{}, valueStep{}}})
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// valueRound 找第一個觸發的序號；面額要照盤面對齊、子局轉次 1 起，而且沒改的底本要通過驗算。
func valueRound(tb testing.TB, m *sim.Machine, seed fair.Seed, find func([32]byte) (*sim.Machine, bool)) fair.Round {
	tb.Helper()
	for nonce := range uint64(200) {
		r, err := fair.Play(m, seed, fair.Input{ClientSeed: vectorClient, Nonce: nonce, LineBet: 5})
		if err != nil {
			tb.Fatal(err)
		}
		if r.Values == nil {
			continue
		}
		if len(r.Values) != len(r.Window) || len(r.Subs) != 2 || r.Subs[1].Index != 2 || r.Subs[1].Values[2] != r.Values[2]+20 || r.Subs[0].Stops != nil {
			tb.Fatalf("序號 %d：面額 %v、子局 %+v", nonce, r.Values, r.Subs)
		}
		if err := fair.Verify(seed, r, find); err != nil {
			tb.Fatalf("對照：沒改的面額底本應該通過：%v", err)
		}
		return r
	}
	tb.Fatal("200 局裡找不到觸發的局")
	return fair.Round{}
}
