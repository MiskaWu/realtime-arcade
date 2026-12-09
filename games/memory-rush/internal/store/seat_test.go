package store

import (
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/gen/sqlc"
)

// 落庫的分數與籌碼不會是負數；讀到負數代表資料壞了，對帳要看到錯誤，不能夾成 0 讓兩邊看起來相等。
func TestSeatFromRowRejectsNegative(t *testing.T) {
	good := sqlc.SeatsByPlayersRow{Seat: 2, Score: 5, Chips: 990, Wagered: 30, PaidOut: 20}
	s, err := seatFromRow(good)
	if err != nil || s.Seat != 2 || s.Score != 5 || s.Chips != 990 || s.Wagered != 30 || s.PaidOut != 20 {
		t.Fatalf("正常的列要原樣轉出：%+v %v", s, err)
	}
	for _, mod := range []func(r *sqlc.SeatsByPlayersRow){
		func(r *sqlc.SeatsByPlayersRow) { r.Score = -1 },
		func(r *sqlc.SeatsByPlayersRow) { r.Chips = -1 },
		func(r *sqlc.SeatsByPlayersRow) { r.Wagered = -1 },
		func(r *sqlc.SeatsByPlayersRow) { r.PaidOut = -1 },
		func(r *sqlc.SeatsByPlayersRow) { r.Seat = -1 },
	} {
		r := good
		mod(&r)
		if _, err := seatFromRow(r); err == nil || !strings.Contains(err.Error(), "負") {
			t.Errorf("負數要回錯誤：%+v → %v", r, err)
		}
	}
}
