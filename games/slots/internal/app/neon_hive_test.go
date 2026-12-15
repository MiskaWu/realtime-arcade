package app

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// vectorFair 是伺服器用的 fairness，只把 server_seed 換成規格的測試種子（第 i 個位元組是 i）。
type vectorFair struct{ fairness }

func (vectorFair) NewSeed() [32]byte {
	var s [32]byte
	for i := range s {
		s[i] = byte(i)
	}
	return s
}

// hiveStep 是 neon-hive §10 連續局裡有花蜜或滿格的一局：線注、局前、花蜜數、局後、付出與路數贏分（積分）。
type hiveStep struct {
	nonce                  int
	bet                    int64
	beforeCells            int
	beforeBanked           int64
	drops                  int
	afterCells             int
	afterBanked, paid, win int64
}

// neon-hive §10 的連續局（驗收 H6）：測試種子、玩家種子 player-seed-01，從空蜂巢開始，線注在第 20 局從 1 改成 5，
// 第 37 局滿格。資料檔載入後走伺服器的結算與種子轉接（真實開獎、收集條和扣注派彩同一個寫入），
// 每一局的花蜜數、局前、局後、付出與總贏分都和規格相同；沒列在表裡的局沒有花蜜，局前等於局後。
func TestNeonHiveChainVectors(t *testing.T) {
	t.Parallel()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	tl, err := engine.Load(titles.FS, "neon-hive", reg)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) }
	c := settle.Config{
		Effective: tl.Default.ID, LineBets: tl.LineBets, Fair: vectorFair{}, Store: settle.NewMemory(1 << 20), Now: now,
		Stamp: func() (time.Time, func()) { return now(), func() {} },
	}
	for _, v := range tl.Versions {
		c.Versions = append(c.Versions, settle.Version{ID: v.ID, RTP: v.RTP.String(), Combo: settle.Combo{Hash: v.Hash, Rules: sim.RulesVersion}})
		c.Machines = append(c.Machines, v.Machine)
	}
	svc, err := settle.New(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	st, err := svc.Open(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(st.Account.Pending.Commit[:]); got != "be5f0ef4c8fe82c2d6549fffbf36fd8c72d697bd625580c98e277c7212c410f2" {
		t.Fatalf("承諾 %s", got)
	}
	acc, err := svc.Activate(ctx, "p", "player-seed-01", st.Account.Pending.Commit)
	if err != nil {
		t.Fatal(err)
	}
	steps := map[int]hiveStep{}
	for _, s := range []hiveStep{
		{2, 1, 0, 0, 1, 1, 8, 0, 6},
		{4, 1, 1, 8, 1, 2, 16, 0, 0},
		{8, 1, 2, 16, 1, 3, 24, 0, 0},
		{12, 1, 3, 24, 1, 4, 32, 0, 0},
		{13, 1, 4, 32, 2, 6, 48, 0, 0},
		{15, 1, 6, 48, 1, 7, 56, 0, 0},
		{20, 5, 7, 56, 1, 8, 96, 0, 40},
		{21, 5, 8, 96, 2, 10, 176, 0, 215},
		{24, 5, 10, 176, 1, 11, 216, 0, 0},
		{27, 5, 11, 216, 1, 12, 256, 0, 40},
		{29, 5, 12, 256, 2, 14, 336, 0, 0},
		{30, 5, 14, 336, 3, 17, 456, 0, 0},
		{31, 5, 17, 456, 1, 18, 496, 0, 55},
		{37, 5, 18, 496, 1, 0, 0, 536, 40},
		{39, 5, 0, 0, 2, 2, 80, 0, 0},
	} {
		steps[s.nonce] = s
	}
	// 沒有花蜜的局的路數贏分（積分）；其餘是 0。
	wins := map[int]int64{0: 8, 6: 8, 10: 6, 11: 3, 17: 27, 22: 40, 26: 40, 32: 20, 33: 1075, 36: 650}
	prev := settle.Meter{}
	for n := range 40 {
		bet := int64(1)
		if n >= 20 {
			bet = 5
		}
		id := fmt.Sprintf("00000000-0000-4000-8000-%012x", n)
		r, spinErr := svc.Spin(ctx, "p", settle.SpinRequest{RoundID: id, Title: "neon-hive", LineBet: bet, Commit: acc.Active.Commit})
		if spinErr != nil {
			t.Fatalf("第 %d 局：%v", n, spinErr)
		}
		s, ok := steps[n]
		if !ok {
			s = hiveStep{nonce: n, bet: bet, beforeCells: prev.Cells, beforeBanked: prev.Banked, afterCells: prev.Cells, afterBanked: prev.Banked, win: wins[n]}
		}
		drops := strings.Count(strings.Join(r.Window, " "), "NECTAR")
		before := settle.Meter{Cells: s.beforeCells, Banked: s.beforeBanked, Last: prev.Last}
		after := settle.Meter{Cells: s.afterCells, Banked: s.afterBanked, Last: r.ID}
		switch {
		case r.Nonce != uint64(n) || s.bet != bet:
			t.Fatalf("第 %d 局的序號 %d、表上的線注 %d", n, r.Nonce, s.bet)
		case r.MeterBefore == nil || *r.MeterBefore != before || r.MeterAfter == nil || *r.MeterAfter != after:
			t.Errorf("第 %d 局：局前 %+v、局後 %+v，應為 %+v、%+v", n, r.MeterBefore, r.MeterAfter, before, after)
		case r.MeterDrops != s.drops || drops != s.drops || r.MeterPaid != s.paid || r.TotalWin != s.win+s.paid:
			t.Errorf("第 %d 局：花蜜 %d（盤面 %d）、付出 %d、總贏分 %d，應為 %d、%d、%d", n, r.MeterDrops, drops, r.MeterPaid, r.TotalWin, s.drops, s.paid, s.win+s.paid)
		}
		if r.MeterAfter != nil {
			prev = *r.MeterAfter
		}
		if acked, ackErr := svc.Ack(ctx, "p", id); ackErr != nil || !acked {
			t.Fatalf("第 %d 局確認：%v、%v", n, acked, ackErr)
		}
	}
	// 第 37 局（§4.2 的例子）：盤面與路數，滿格付出的 536 = 7 格 × 8 + 12 格 × 40。
	r, err := svc.Spin(ctx, "p", settle.SpinRequest{RoundID: "00000000-0000-4000-8000-000000000025", Title: "neon-hive", LineBet: 5, Commit: acc.Active.Commit})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Trim(fmt.Sprint(r.Stops), "[]"); got != "9 27 12 21 14" || len(r.Wins) != 1 || r.Wins[0].Symbol != "KING" || r.Wins[0].Count != 4 || r.Wins[0].Amount != 40 {
		t.Errorf("重送第 37 局：停點 %s、贏分 %+v", got, r.Wins)
	}
}
