package fair_test

import (
	"errors"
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
	} {
		r := base()
		tc.edit(&r)
		expectMismatch(t, tc.name, fair.Verify(seed, r, cat.Machine), tc.want)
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
	return out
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
