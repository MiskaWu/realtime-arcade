package gameday

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// startBalance 是開戶發放（game-rules §16：每位玩家一次 5,000 積分）。
const startBalance = 5000

// historyLimit 是 History 一次最多讀幾局，也是記憶體儲存替每位玩家留的局紀錄數（game-rules §9、§16）。
// 更早的局只剩局號與分錄加總，逐局對帳只能對最近這幾局；更早的由逐局的餘額接續、序號連號與最後餘額涵蓋。
const historyLimit = 50

// roundRec 是 bot 記的一局：送出的參數，以及伺服器回的整筆紀錄（驗算與逐欄比對用）。
type roundRec struct {
	id      string
	lineBet int64
	round   *pb.Round
	checked bool // 已依揭露的種子驗算過
}

// book 是一個 bot 的總帳：開戶 5,000，每局扣總押注、加贏分。每次伺服器回報（SpinResult、Rejected 附帶的餘額、
// Welcome）都和它對；對不上記一筆差額，之後改用伺服器的數字繼續（一筆錯不讓後面每一筆都跟著錯）。
type book struct {
	bot     string
	balance int64
	units   int64 // 總押注 = 線注 × units（Welcome 的 bet_units）
	opened  bool
	rounds  map[string]*roundRec
	order   []string          // 局號，照結算順序
	nonces  map[string]uint64 // 承諾 → 這個種子期下一局應有的序號
	t       tally
}

// tally 是一個 bot 的對帳數字，Run 最後合併成 Result。
type tally struct {
	rows, mismatched, dups, missServer, missBot, unverified int
	diff, wagered, returned                                 uint64
	mal                                                     MaliciousStats
	examples                                                []Mismatch
}

// ErrLedger 是 bot 的帳和伺服器回報的對不上（記成一筆差異，不中止）。
var ErrLedger = errors.New("帳對不上")

func newBook(bot string) *book {
	return &book{bot: bot, rounds: map[string]*roundRec{}, nonces: map[string]uint64{}}
}

func (b *book) example(k, what string, bot, server int64) {
	b.t.examples = append(b.t.examples, Mismatch{Bot: b.bot, Key: k, What: what, BotV: bot, Server: server})
}

// mismatch 記一列對不上；差額記絕對值。
func (b *book) mismatch(k, what string, bot, server int64) {
	b.t.mismatched++
	b.t.diff += uint64(max(bot-server, server-bot))
	b.example(k, what, bot, server)
}

// welcome 記下線數；第一次進場核對開戶的 5,000。重連時的餘額要等處理完未確認的局再對（connect）。
func (b *book) welcome(w *pb.Welcome) {
	b.units = w.GetBetUnits()
	if !b.opened {
		b.opened = true
		b.balance = startBalance
		if w.GetBalance() != startBalance {
			b.mismatch("開戶", "第一次進場的餘額不是開戶的 5,000", startBalance, w.GetBalance())
			b.balance = w.GetBalance()
		}
	}
}

// balanceCheck 對一次餘額（重連的 Welcome、帶帳戶的 Rejected）。
func (b *book) balanceCheck(where string, server int64) {
	if server != b.balance {
		b.mismatch(where, "伺服器回報的餘額和自己記的不同", b.balance, server)
		b.balance = server
	}
}

// activated 記下新種子期的序號起點（ActivateSeed 之後、或 Welcome 已有啟用的種子期）。
func (b *book) activated(a *pb.ActiveSeed) {
	if a.GetCommit() == "" {
		return
	}
	if _, ok := b.nonces[a.GetCommit()]; !ok {
		b.nonces[a.GetCommit()] = a.GetNextNonce()
	}
}

// settle 收一局的結果。id、線注、承諾是 bot 送出的；回 true 代表是新的一局（要送 Ack），false 是同一局的重送結果。
// 新的一局：結算前餘額要等於自己記的、總押注要是線注 × units、贏分加總要等於總贏分、結算後 = 前 − 押 + 贏，
// 序號要接著這個種子期的上一局（中間有缺號 = 伺服器替這個玩家結算了 bot 不知道的局）。
// 重送：每個欄位都要和第一次回的相同，餘額不動（定理 3：同一局號最多結算一次）。
func (b *book) settle(id string, lineBet int64, commit string, r *pb.Round) bool {
	if old, ok := b.rounds[id]; ok {
		b.sameRound(id, old.round, r)
		return false
	}
	b.t.rows++
	rowBad := false
	bad := func(what string, bot, server int64) {
		if !rowBad {
			b.t.mismatched++
			rowBad = true
		}
		b.t.diff += uint64(max(bot-server, server-bot))
		b.example(id, what, bot, server)
	}
	if r.GetRoundId() != id || r.GetLineBet() != lineBet || r.GetCommit() != commit {
		bad("回的不是送出的這一局（局號、線注或承諾不同）", lineBet, r.GetLineBet())
	}
	bet := lineBet * b.units
	var won int64
	for _, w := range r.GetWins() {
		won += w.GetAmount()
	}
	if r.GetTotalBet() != bet {
		bad("總押注不是線注 × 線數", bet, r.GetTotalBet())
	}
	if won != r.GetTotalWin() {
		bad("各線贏分加總和總贏分不同", won, r.GetTotalWin())
	}
	if r.GetBalanceBefore() != b.balance {
		bad("結算前餘額和自己記的不同", b.balance, r.GetBalanceBefore())
	}
	if want := r.GetBalanceBefore() - r.GetTotalBet() + r.GetTotalWin(); r.GetBalanceAfter() != want {
		bad("結算後餘額不是前 − 押 + 贏", want, r.GetBalanceAfter())
	}
	if next, ok := b.nonces[r.GetCommit()]; !ok {
		bad("這一局的種子期 bot 沒有啟用過", 0, 1)
	} else if r.GetNonce() != next {
		bad("序號沒有接著上一局（中間有 bot 不知道的局，或重複用了序號）", int64(next), int64(r.GetNonce()))
	}
	b.nonces[r.GetCommit()] = r.GetNonce() + 1
	b.t.wagered += uint64(max(r.GetTotalBet(), 0))
	b.t.returned += uint64(max(r.GetTotalWin(), 0))
	b.balance = r.GetBalanceAfter()
	b.rounds[id] = &roundRec{id: id, lineBet: lineBet, round: r}
	b.order = append(b.order, id)
	return true
}

// sameRound 比對同一局號的兩份紀錄（重送拿回的、紀錄頁讀到的）：任何一欄不同都算重複結算。
func (b *book) sameRound(id string, want, got *pb.Round) {
	if d := diffRound(want, got); d != "" {
		b.t.dups++
		b.example(id, "同一局號拿回不同的紀錄："+d, want.GetBalanceAfter(), got.GetBalanceAfter())
	}
}

// diffRound 回第一個不同的欄位；相同回空字串。時間與 HistoryEntry 才有的欄位不比。
func diffRound(a, b *pb.Round) string {
	switch {
	case a.GetRoundId() != b.GetRoundId():
		return "round_id"
	case a.GetLineBet() != b.GetLineBet(), a.GetTotalBet() != b.GetTotalBet():
		return "押注"
	case a.GetCommit() != b.GetCommit(), a.GetClientSeed() != b.GetClientSeed(), a.GetNonce() != b.GetNonce():
		return "種子期或序號"
	case fmt.Sprint(a.GetStops()) != fmt.Sprint(b.GetStops()), fmt.Sprint(a.GetWindow()) != fmt.Sprint(b.GetWindow()):
		return "停點或盤面"
	case a.GetTotalWin() != b.GetTotalWin(), len(a.GetWins()) != len(b.GetWins()):
		return "贏分"
	case a.GetBalanceBefore() != b.GetBalanceBefore(), a.GetBalanceAfter() != b.GetBalanceAfter():
		return "結算前後餘額"
	}
	return ""
}

// history 和伺服器的局紀錄逐筆對（由新到舊、最多 historyLimit 局）：
// 伺服器有、bot 沒記的是 bot 少記（伺服器替玩家多結算了）；bot 最近的局伺服器沒有的是伺服器少記；同一局號出現兩次是重複結算。
func (b *book) history(entries []*pb.HistoryEntry) {
	seen := map[string]bool{}
	for _, e := range entries {
		r := e.GetRound()
		id := r.GetRoundId()
		if seen[id] {
			b.t.dups++
			b.example(id, "紀錄頁同一局號出現兩次", 1, 2)
			continue
		}
		seen[id] = true
		rec, ok := b.rounds[id]
		if !ok {
			b.t.missBot++
			b.example(id, "伺服器的紀錄有這一局，bot 沒有", 0, r.GetTotalBet())
			continue
		}
		b.sameRound(id, rec.round, r)
	}
	recent := b.order[max(len(b.order)-historyLimit, 0):]
	for _, id := range recent {
		if !seen[id] {
			b.t.missServer++
			b.example(id, "bot 最近的局，伺服器的紀錄沒有", b.rounds[id].round.GetTotalBet(), 0)
		}
	}
}

// verify 以揭露的伺服器種子驗算這個種子期的每一局（game-rules §9 第 1–4 步：承諾、停點、盤面、贏分）。
func (b *book) verify(commit, serverSeed string, cat *catalog) {
	raw, err := hex.DecodeString(serverSeed)
	if err != nil || len(raw) != len(fair.Seed{}) {
		b.mismatch(commit[:min(len(commit), 12)], "揭露的伺服器種子格式不對", 0, 0)
		return
	}
	var seed fair.Seed
	copy(seed[:], raw)
	for _, id := range b.order {
		rec := b.rounds[id]
		if rec.round.GetCommit() != commit || rec.checked {
			continue
		}
		rec.checked = true
		in, err := fairRound(rec.round)
		if err == nil {
			err = fair.Verify(seed, in, cat.machine)
		}
		if err != nil {
			b.t.mismatched++
			b.example(id, "依揭露的種子重算不符："+err.Error(), rec.round.GetTotalWin(), rec.round.GetTotalWin())
		}
	}
}

// unverified 數沒有驗算到的局（種子沒揭露，例如最後換種子失敗）。
func (b *book) unverified() {
	for _, id := range b.order {
		if !b.rounds[id].checked {
			b.t.unverified++
		}
	}
}

// fairRound 把協定的局紀錄轉成驗算的輸入。
func fairRound(r *pb.Round) (fair.Round, error) {
	v := r.GetVersion()
	hash, err := hex32(v.GetHash())
	if err != nil {
		return fair.Round{}, fmt.Errorf("版本雜湊: %w", err)
	}
	commit, err := hex32(r.GetCommit())
	if err != nil {
		return fair.Round{}, fmt.Errorf("承諾: %w", err)
	}
	out := fair.Round{
		Input:   fair.Input{ClientSeed: r.GetClientSeed(), Nonce: r.GetNonce(), LineBet: r.GetLineBet()},
		TitleID: r.GetTitleId(), VersionID: v.GetId(), VersionHash: hash, RulesVersion: v.GetRulesVersion(), Commit: commit,
		Window: r.GetWindow(), TotalBet: r.GetTotalBet(), TotalWin: r.GetTotalWin(),
	}
	for _, s := range r.GetStops() {
		out.Stops = append(out.Stops, int(s))
	}
	for _, w := range r.GetWins() {
		out.Wins = append(out.Wins, fair.Win{
			Line: int(w.GetLine()), Symbol: w.GetSymbol(), Count: int(w.GetCount()), Multiplier: w.GetMultiplier(), Amount: w.GetAmount(),
		})
	}
	return out, nil
}

func hex32(s string) ([32]byte, error) {
	var out [32]byte
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(out) {
		return out, fmt.Errorf("%s 不是 64 個十六進位字元: %w", strconv.Quote(s), ErrLedger)
	}
	copy(out[:], b)
	return out, nil
}
