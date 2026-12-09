package gameday

import (
	"fmt"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// SeatRecord 是 bot 自己記的一局帳（只看自己座位的事件）。Chips、Wagered、PaidOut 是 bot 從事件算出來的；
// ResultChips 是伺服器局終訊息（RoundResult）給的籌碼，另一個伺服器視角。
type SeatRecord struct {
	Bot, Population, PlayerID, MatchID string
	Seat                               uint8

	Chips, Wagered, PaidOut uint64
	Fired, Refunded         uint64 // 只供參考：開火與退款不落庫
	ResultChips             uint64
	Complete                bool // 收到 RoundResult：沒收到的局 bot 的帳不完整，不拿來對
	ReconnectRebases        int  // 重連後新連線的第一則快照和自己的帳不同、改用快照的次數（斷線期間漏看的事件）
	SnapshotRebases         int  // 同一條連線上（含開局）快照和自己的帳不同、改用快照的次數：每一次都是對不上
	SnapshotDiff            uint64
	SnapshotChecks          int        // 比過的快照則數
	InFlight                uint64     // 局終時 bot 記得還在飛的押注
	Examples                []Mismatch // 快照對不上的例子
}

type seatKey struct{ player, match string }

// Reconcile 把 bot 的帳和伺服器落庫的座位逐局逐座位比對，結果累加進 r。
// 一局一位玩家在伺服器只能有一列；比對籌碼、押注、派彩與座位，另外比 bot 的帳和局終訊息的籌碼。
// 兩邊的每一列各自還要守恆（game-rules §10 定理 1 的每座位版本）：籌碼 + 在途押注 + 已結算押注 − 派彩 = 開局籌碼；
// 守恆只抓得到「不守恆」的錯（例如派彩記進籌碼卻沒記進派彩）：bot 從快照補帳時照抄了這種錯、兩邊相等，靠這一條抓。
// 伺服器一致多付（事件、快照、落庫都照多付的數字記）仍然守恆，這裡抓不到；要依規則重算每一發的派彩才抓得到，還沒做。
func Reconcile(r *Result, bot []SeatRecord, server []store.PlayerSeat) {
	rows := map[seatKey][]store.PlayerSeat{}
	for _, s := range server {
		k := seatKey{s.PlayerID, s.MatchID}
		rows[k] = append(rows[k], s)
		r.conserved("", s.MatchID+"/座位 "+strconv.FormatUint(uint64(s.Seat), 10), "伺服器的列", s.Chips, 0, s.Wagered, s.PaidOut)
	}
	seen := map[seatKey]bool{}
	rounds := map[string]bool{}
	for i := range bot {
		b := &bot[i]
		k := seatKey{b.PlayerID, b.MatchID}
		seen[k] = true
		rounds[b.MatchID] = true
		r.GapRebases += b.ReconnectRebases
		r.SnapshotChecks += b.SnapshotChecks
		r.SnapshotRebases += b.SnapshotRebases
		r.Mismatched += b.SnapshotRebases
		r.DiffPoints += b.SnapshotDiff
		r.Examples = append(r.Examples, b.Examples...)
		if !b.Complete {
			r.Unverified++
			continue
		}
		r.Rows++
		r.Wagered += b.Wagered
		r.Returned += b.PaidOut
		key := b.MatchID + "/座位 " + strconv.FormatUint(uint64(b.Seat), 10)
		r.conserved(b.Bot, key, "bot 的帳", b.Chips, b.InFlight, b.Wagered, b.PaidOut)
		if b.ResultChips != b.Chips {
			r.mismatch(b.Bot, key, "bot 的籌碼與局終訊息不同", b.Chips, b.ResultChips)
			continue
		}
		got := rows[k]
		switch {
		case len(got) == 0:
			r.MissingOnServer++
			r.Examples = append(r.Examples, Mismatch{Bot: b.Bot, Key: key, What: "伺服器沒有這一列"})
			continue
		case len(got) > 1:
			r.Duplicates += len(got) - 1
			r.Examples = append(r.Examples, Mismatch{Bot: b.Bot, Key: key, What: "伺服器有不只一列", Server: int64(len(got))})
		}
		s := got[0]
		d := absDiff(b.Chips, s.Chips) + absDiff(b.Wagered, s.Wagered) + absDiff(b.PaidOut, s.PaidOut)
		if d > 0 || b.Seat != s.Seat {
			r.Mismatched++
			r.DiffPoints += d
			r.Examples = append(r.Examples, Mismatch{
				Bot: b.Bot, Key: key, BotV: int64(b.Chips) - int64(b.Wagered) + int64(b.PaidOut),
				Server: int64(s.Chips) - int64(s.Wagered) + int64(s.PaidOut),
				What:   fmt.Sprintf("bot 籌碼 %d 押注 %d 派彩 %d 座位 %d；伺服器 %d %d %d 座位 %d", b.Chips, b.Wagered, b.PaidOut, b.Seat, s.Chips, s.Wagered, s.PaidOut, s.Seat),
			})
		}
	}
	for k := range rows {
		if !seen[k] {
			r.MissingOnBot++
			r.Examples = append(r.Examples, Mismatch{Key: k.match, What: "伺服器有、bot 沒記：玩家 " + k.player})
		}
	}
	r.Rounds += len(rounds)
}

func (r *Result) mismatch(bot, key, what string, b, s uint64) {
	r.Mismatched++
	r.DiffPoints += absDiff(b, s)
	r.Examples = append(r.Examples, Mismatch{Bot: bot, Key: key, What: what, BotV: int64(b), Server: int64(s)})
}

// conserved 查一列守恆；不守恆記一列與例子（例子的兩個值是算出來的總和與開局籌碼）。
func (r *Result) conserved(bot, key, who string, chips, inFlight, wagered, paid uint64) {
	total := int64(chips) + int64(inFlight) + int64(wagered) - int64(paid)
	if total == rules.StartingChips {
		return
	}
	r.Unconserved++
	r.Examples = append(r.Examples, Mismatch{
		Bot: bot, Key: key, BotV: total, Server: rules.StartingChips,
		What: fmt.Sprintf("%s不守恆：籌碼 %d + 在途 %d + 押注 %d − 派彩 %d = %d，應為 %d", who, chips, inFlight, wagered, paid, total, rules.StartingChips),
	})
}

func absDiff(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return b - a
}
