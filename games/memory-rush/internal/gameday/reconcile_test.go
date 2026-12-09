package gameday

import (
	"io"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

const (
	pA = "00000000-0000-4000-8000-00000000000a"
	pB = "00000000-0000-4000-8000-00000000000b"
	m1 = "10000000-0000-4000-8000-000000000001"
	m2 = "10000000-0000-4000-8000-000000000002"
)

func rec(player, match string, seat uint8, chips, wagered, paid uint64) SeatRecord {
	return SeatRecord{
		Bot: "bot-" + player[len(player)-1:], PlayerID: player, MatchID: match, Seat: seat,
		Chips: chips, Wagered: wagered, PaidOut: paid, ResultChips: chips, Complete: true,
	}
}

func row(player, match string, seat uint8, chips, wagered, paid uint64) store.PlayerSeat {
	return store.PlayerSeat{MatchID: match, MatchPlayer: store.MatchPlayer{Seat: seat, PlayerID: player, Chips: chips, Wagered: wagered, PaidOut: paid}}
}

// 對帳表格：每一種差異都要被算到正確的欄位，而且一筆對不上就判定不通過（不能被其他對得上的列稀釋）。
func TestReconcile(t *testing.T) {
	ok := []SeatRecord{rec(pA, m1, 1, 990, 30, 20), rec(pB, m1, 2, 1010, 10, 20), rec(pA, m2, 0, 1000, 0, 0)}
	okRows := []store.PlayerSeat{row(pA, m1, 1, 990, 30, 20), row(pB, m1, 2, 1010, 10, 20), row(pA, m2, 0, 1000, 0, 0)}
	cases := []struct {
		name    string
		bot     []SeatRecord
		server  []store.PlayerSeat
		check   func(r *Result) bool
		pass    bool
		verdict string
	}{
		{
			name: "全部對得上", bot: ok, server: okRows, pass: true,
			check: func(r *Result) bool { return r.Rows == 3 && r.Rounds == 2 && r.Wagered == 40 && r.Returned == 40 },
		},
		{
			name: "派彩差 5", bot: ok, server: []store.PlayerSeat{okRows[0], row(pB, m1, 2, 1010, 10, 25), okRows[2]},
			// 只改派彩、籌碼沒跟著變，伺服器那一列也不守恆：兩件事各留一個例子
			check: func(r *Result) bool {
				return r.Mismatched == 1 && r.DiffPoints == 5 && r.Unconserved == 1 && len(r.Examples) == 2
			},
			verdict: "1 對不上的列",
		},
		{
			name: "同一局同一位玩家有兩列：重複結算", bot: ok, server: append(append([]store.PlayerSeat{}, okRows...), row(pA, m1, 3, 990, 30, 20)),
			check: func(r *Result) bool { return r.Duplicates == 1 }, verdict: "1 重複結算",
		},
		{
			name: "伺服器沒落庫", bot: ok, server: okRows[:2],
			check: func(r *Result) bool { return r.MissingOnServer == 1 && r.Rows == 3 }, verdict: "1 伺服器少記",
		},
		{
			name: "伺服器多一列 bot 沒記的", bot: ok[:2], server: okRows,
			check: func(r *Result) bool { return r.MissingOnBot == 1 }, verdict: "1 bot 少記",
		},
		{
			name: "座位不同也算對不上", bot: ok, server: []store.PlayerSeat{row(pA, m1, 0, 990, 30, 20), okRows[1], okRows[2]},
			check: func(r *Result) bool { return r.Mismatched == 1 && r.DiffPoints == 0 }, verdict: "1 對不上的列",
		},
		{
			name: "bot 的帳和伺服器的局終訊息不同", bot: []SeatRecord{func() SeatRecord { r := ok[0]; r.ResultChips = 1000; return r }(), ok[1], ok[2]}, server: okRows,
			check: func(r *Result) bool { return r.Mismatched == 1 && r.DiffPoints == 10 }, verdict: "1 對不上的列",
		},
		{
			name: "沒打完的局不算對過，伺服器那一列也不算 bot 少記", bot: []SeatRecord{ok[0], ok[1], func() SeatRecord { r := ok[2]; r.Complete = false; return r }()}, server: okRows,
			check: func(r *Result) bool { return r.Unverified == 1 && r.MissingOnBot == 0 && r.Rows == 2 }, verdict: "1 沒打完",
		},
		{
			// 規格 §10 定理 1 的每座位版本：籌碼 + 在途押注 + 已結算押注 − 派彩 = 開局籌碼。bot 照抄了伺服器的錯，兩邊相等也要抓到。
			name: "伺服器的列不守恆（bot 照抄）", bot: []SeatRecord{rec(pA, m1, 1, 995, 30, 20), ok[1], ok[2]},
			server: []store.PlayerSeat{row(pA, m1, 1, 995, 30, 20), okRows[1], okRows[2]},
			check:  func(r *Result) bool { return r.Unconserved == 2 && r.Mismatched == 0 }, verdict: "2 不守恆的列",
		},
		{
			name: "bot 沒對到的伺服器列也查守恆", bot: ok[:2], server: append(okRows[:2:2], row(pA, m2, 0, 1001, 0, 0)),
			check: func(r *Result) bool { return r.Unconserved == 1 && r.MissingOnBot == 1 }, verdict: "1 不守恆的列",
		},
		{
			name: "bot 的帳把在途押注算進去才守恆", bot: []SeatRecord{func() SeatRecord { r := rec(pA, m1, 1, 980, 30, 20); r.InFlight = 10; return r }(), ok[1], ok[2]},
			server: []store.PlayerSeat{row(pA, m1, 1, 980, 30, 20), okRows[1], okRows[2]},
			check:  func(r *Result) bool { return r.Unconserved == 1 && r.Mismatched == 0 }, verdict: "1 不守恆的列",
		},
		{name: "一列都沒有不算通過", check: func(r *Result) bool { return r.Rows == 0 }, verdict: "一列都沒有對到"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &Result{Game: GameID}
			Reconcile(r, c.bot, c.server)
			r.finish()
			if !c.check(r) {
				t.Errorf("數字不符：%+v", r)
			}
			if r.OK != c.pass {
				t.Errorf("判定應為 %v，實際 %v（%s）", c.pass, r.OK, r.Verdict)
			}
			if c.verdict != "" && !strings.Contains(r.Verdict, c.verdict) {
				t.Errorf("結論沒寫出「%s」：%s", c.verdict, r.Verdict)
			}
		})
	}
}

// 惡意輸入被接受、bot 有錯誤，就算帳全對也不通過。
func TestFinishFailsOnAcceptedAttackOrErrors(t *testing.T) {
	for _, mod := range []func(r *Result){
		func(r *Result) { r.Malicious.Accepted = 1 },
		func(r *Result) { r.Errors = map[string]int{"join: HTTP 503": 1} },
	} {
		r := &Result{Game: GameID}
		Reconcile(r, []SeatRecord{rec(pA, m1, 1, 990, 30, 20)}, []store.PlayerSeat{row(pA, m1, 1, 990, 30, 20)})
		mod(r)
		r.finish()
		if r.OK {
			t.Errorf("應不通過：%s", r.Verdict)
		}
	}
}

func TestCountServerErrors(t *testing.T) {
	log := "not json\n{\"level\":\"INFO\",\"msg\":\"房間開始\"}\n{\"level\":\"ERROR\",\"msg\":\"落庫失敗\"}\n{\"level\":\"ERROR\",\"msg\":\"落庫失敗\"}\n"
	r := &Result{Errors: map[string]int{}}
	if err := countServerErrors(r, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(log)), nil }); err != nil {
		t.Fatal(err)
	}
	if len(r.Errors) != 1 || r.Errors["server: 落庫失敗"] != 2 {
		t.Fatalf("要記兩筆落庫失敗，得到 %v", r.Errors)
	}
}
