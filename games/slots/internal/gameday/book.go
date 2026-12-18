package gameday

import (
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/fair"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/roundwin"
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
	bad     bool // 這一列已經算進對不上的列：之後再發現問題只加例子與差額，不重複算列
	// betOff、winOff：逐局核對時總押注、總贏分已經記過差額；依種子重算時同一筆錯不再算一次
	betOff, winOff bool
}

// epoch 是 bot 啟用的一個種子期。
type epoch struct {
	client string // bot 啟用這一期時送的玩家種子
	next   uint64 // 這一期下一局應有的序號
}

// book 是一個 bot 的總帳：開戶 5,000，每局扣總押注、加贏分。每次伺服器回報（SpinResult、Rejected 附帶的餘額、
// Welcome）都和它對；對不上記一筆差額，之後改用伺服器的數字繼續（一筆錯不讓後面每一筆都跟著錯）。
// 差額只算積分；局號、線注、承諾、玩家種子、序號對不上記成對不上的列，不加差額。
type book struct {
	bot     string
	balance int64
	units   int64 // 總押注 = 線注 × units（Welcome 的 bet_units）
	opened  bool
	rounds  map[string]*roundRec
	order   []string          // 局號，照結算順序
	epochs  map[string]*epoch // 承諾 → bot 啟用的種子期
	asks    map[string]string // 送出過的 ActivateSeed：期望的承諾 → 玩家種子（game-rules §2.3 的換種子紀錄）
	active  string            // 伺服器最近一次說還在用的種子期（Welcome、SeedActivated）：它的伺服器種子還不能揭露
	seeds   map[string]string // 承諾 → 拿來驗算過的伺服器種子：同一期前後揭露不同的種子要記
	leaked  map[string]bool   // 已經記過揭露前外洩的承諾
	t       tally
}

// tally 是一個 bot 的對帳數字，Run 最後合併成 Result。
type tally struct {
	rows, mismatched, dups, missServer, missBot, unverified, lost int
	diff, wagered, returned                                       uint64
	mal                                                           MaliciousStats
	examples                                                      []Mismatch
}

// ErrLedger 是 bot 的帳和伺服器回報的對不上（記成一筆差異，不中止）。
var ErrLedger = errors.New("帳對不上")

func newBook(bot string) *book {
	return &book{
		bot: bot, rounds: map[string]*roundRec{}, epochs: map[string]*epoch{}, asks: map[string]string{},
		seeds: map[string]string{}, leaked: map[string]bool{},
	}
}

func absDiff(a, b int64) uint64 { return uint64(max(a-b, b-a)) }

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

// asked 記下送出的 ActivateSeed：期望的承諾與玩家種子。送出前呼叫（回覆可能遺失，重連時要靠它核對）。
func (b *book) asked(commit, clientSeed string) { b.asks[commit] = clientSeed }

// seedState 核對伺服器說的已啟用種子期（SeedActivated、Welcome；game-rules §2.3 第 3 點、定理 4 前提 (d)），並記下序號起點：
//   - bot 已經登記的種子期：玩家種子要和 bot 啟用時送的相同。
//   - bot 要求過的承諾：玩家種子要等於送出的，相同才登記。
//   - bot 沒要求過的承諾不能變成已啟用；a 是 nil（伺服器說沒有已啟用的種子期）而 bot 已經啟用過，也不對。
//
// 對不上的種子期不登記：之後在那一期開的每一局都會記對不上。
func (b *book) seedState(where string, a *pb.ActiveSeed) {
	c := a.GetCommit()
	b.active = c
	if c == "" {
		if len(b.epochs) > 0 {
			b.mismatch(where, "bot 啟用過種子期，伺服器卻說沒有已啟用的種子期", 0, 0)
		}
		return
	}
	k := where + "/" + c[:min(len(c), 12)]
	if e, ok := b.epochs[c]; ok {
		if a.GetClientSeed() != e.client {
			b.mismatch(k, "已啟用種子期的玩家種子和 bot 啟用時送的不同", 0, 0)
		}
		return
	}
	switch s, ok := b.asks[c]; {
	case !ok:
		b.mismatch(k, "伺服器說已啟用的種子期不是 bot 要求啟用的", 0, 0)
	case a.GetClientSeed() != s:
		b.mismatch(k, "啟用的種子期玩家種子和 bot 送出的不同", 0, 0)
	default:
		b.epochs[c] = &epoch{client: s, next: a.GetNextNonce()}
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
	rec := &roundRec{id: id, lineBet: lineBet, round: r}
	bad := func(what string, bot, server int64, credits bool) {
		b.rowBad(rec)
		if credits {
			b.t.diff += absDiff(bot, server)
		}
		b.example(id, what, bot, server)
	}
	if r.GetRoundId() != id || r.GetLineBet() != lineBet || r.GetCommit() != commit {
		bad("回的不是送出的這一局（局號、線注或承諾不同）", lineBet, r.GetLineBet(), false)
	}
	bet := lineBet * b.units
	won := roundwin.Sum(r) // 基本局、追加流程的每一轉，再加收集條滿格的付出（game-rules §9.1–§9.4）
	if r.GetTotalBet() != bet {
		rec.betOff = true
		bad("總押注不是線注 × 線數", bet, r.GetTotalBet(), true)
	}
	if won != r.GetTotalWin() {
		rec.winOff = true
		bad("贏分明細加總（基本局、子局、收集條付出）和總贏分不同", won, r.GetTotalWin(), true)
	}
	if r.GetBalanceBefore() != b.balance {
		bad("結算前餘額和自己記的不同", b.balance, r.GetBalanceBefore(), true)
	}
	if want := r.GetBalanceBefore() - r.GetTotalBet() + r.GetTotalWin(); r.GetBalanceAfter() != want {
		bad("結算後餘額不是前 − 押 + 贏", want, r.GetBalanceAfter(), true)
	}
	if e, ok := b.epochs[r.GetCommit()]; !ok {
		bad("這一局的種子期 bot 沒有啟用過", 0, 0, false)
	} else {
		if r.GetClientSeed() != e.client {
			bad("這一局的玩家種子不是 bot 啟用這一期時送的那一個", 0, 0, false)
		}
		if r.GetNonce() != e.next {
			bad("序號沒有接著上一局（中間有 bot 不知道的局，或重複用了序號）", int64(e.next), int64(r.GetNonce()), false)
		}
		e.next = r.GetNonce() + 1
	}
	b.t.wagered += uint64(max(r.GetTotalBet(), 0))
	b.t.returned += uint64(max(roundReturn(r), 0))
	b.balance = r.GetBalanceAfter()
	b.rounds[id] = rec
	b.order = append(b.order, id)
	return true
}

// rowBad 把一列算進對不上的列；已經算過就不再算。
func (b *book) rowBad(rec *roundRec) {
	if !rec.bad {
		rec.bad = true
		b.t.mismatched++
	}
}

// sameRound 比對重送同一局號拿回的結果（重送、惡意重送）和第一次回的：任何一欄不同都是伺服器又結算了一次，算重複結算。
func (b *book) sameRound(id string, want, got *pb.Round) {
	if d := diffRound(want, got); d != "" {
		b.t.dups++
		b.example(id, "同一局號拿回不同的結果："+d, want.GetBalanceAfter(), got.GetBalanceAfter())
	}
}

// sameRecord 比對同一局後來讀到的紀錄（紀錄頁、未確認的局）和當初回的結果：任何一欄不同都是紀錄對不上（算列），
// 差額取積分欄位（總押注、總贏分、結算前後餘額）裡差最多的那一個。
func (b *book) sameRecord(where string, rec *roundRec, got *pb.Round) {
	want := rec.round
	d := diffRound(want, got)
	if d == "" {
		return
	}
	b.rowBad(rec)
	b.t.diff += max(absDiff(want.GetTotalBet(), got.GetTotalBet()), absDiff(want.GetTotalWin(), got.GetTotalWin()),
		absDiff(want.GetBalanceBefore(), got.GetBalanceBefore()), absDiff(want.GetBalanceAfter(), got.GetBalanceAfter()))
	b.example(rec.id, where+"和當初回的結果不同："+d, want.GetBalanceAfter(), got.GetBalanceAfter())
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
// 伺服器有、bot 沒記的是 bot 少記（伺服器替玩家多結算了）；bot 最近的局伺服器沒有的是伺服器少記；同一局號出現兩次是重複結算；
// 同一局的紀錄和當初回的結果不同是紀錄對不上。已結束的種子期，紀錄會帶那一期的伺服器種子：拿來驗算那一期
// （收尾換種子的回覆遺失時，那一期的種子只剩這裡拿得到）。還在用的種子期（伺服器最近一次說的 active）帶了種子是
// 揭露前外洩（game.proto HistoryEntry：還在用是空字串；拿到的人算得出這一期之後的每一局）：記一列，種子不拿來驗算。
func (b *book) history(entries []*pb.HistoryEntry, cat *catalog) {
	seen := map[string]bool{}
	revealed := map[string]string{}
	for _, e := range entries {
		r := e.GetRound()
		id := r.GetRoundId()
		if s, c := e.GetServerSeed(), r.GetCommit(); s != "" && c == b.active {
			if !b.leaked[c] {
				b.leaked[c] = true
				b.mismatch("紀錄頁/"+c[:min(len(c), 12)], "紀錄頁帶了還在用的種子期的伺服器種子（揭露前外洩）", 0, 0)
			}
		} else if s != "" {
			if old, ok := revealed[c]; ok && old != s {
				b.mismatch(id, "紀錄頁同一個種子期揭露了不同的伺服器種子", 0, 0)
			} else {
				revealed[c] = s
			}
		}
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
		b.sameRecord("紀錄頁的這一局", rec, r)
	}
	recent := b.order[max(len(b.order)-historyLimit, 0):]
	for _, id := range recent {
		if !seen[id] {
			b.t.missServer++
			b.example(id, "bot 最近的局，伺服器的紀錄沒有", b.rounds[id].round.GetTotalBet(), 0)
		}
	}
	if cat != nil {
		for _, c := range slices.Sorted(maps.Keys(revealed)) {
			b.verify(c, revealed[c], cat)
		}
	}
}

// verify 以揭露的伺服器種子驗算這個種子期的每一局（game-rules §9 第 1–4 步：承諾、停點、盤面、贏分）。
// 不符的局算一列對不上；差額是紀錄與重算的總押注、總贏分之差（逐局核對時已經記過差額的那一欄不再算），
// 例子的兩個值是重算的總贏分與紀錄的總贏分。重算不出來（款式或輸入不對）時重算值記 0、不加差額。
// 同一期之前已經用另一個種子驗算過：兩次揭露至少一次是錯的，記一列（局已經驗過也不跳過這個比對）。
func (b *book) verify(commit, serverSeed string, cat *catalog) {
	k := commit[:min(len(commit), 12)]
	raw, err := hex.DecodeString(serverSeed)
	if err != nil || len(raw) != len(fair.Seed{}) {
		b.mismatch(k, "揭露的伺服器種子格式不對", 0, 0)
		return
	}
	if old, ok := b.seeds[commit]; ok && old != serverSeed {
		b.mismatch(k, "同一個種子期前後揭露了不同的伺服器種子", 0, 0)
		return
	}
	b.seeds[commit] = serverSeed
	var seed fair.Seed
	copy(seed[:], raw)
	for _, id := range b.order {
		rec := b.rounds[id]
		if rec.round.GetCommit() != commit || rec.checked {
			continue
		}
		rec.checked = true
		in, err := fairRound(rec.round)
		if err != nil {
			b.rowBad(rec)
			b.example(id, "依揭露的種子重算不符："+err.Error(), 0, rec.round.GetTotalWin())
			continue
		}
		if err = fair.Verify(seed, in, cat.machine); err == nil {
			continue
		}
		b.rowBad(rec)
		var recomputed int64
		if m, ok := cat.machine(in.VersionHash); ok {
			if want, perr := fair.Play(m, seed, in.Input); perr == nil {
				recomputed = want.TotalWin
				if !rec.winOff {
					b.t.diff += absDiff(rec.round.GetTotalWin(), want.TotalWin)
				}
				if !rec.betOff {
					b.t.diff += absDiff(rec.round.GetTotalBet(), want.TotalBet)
				}
			}
		}
		b.example(id, "依揭露的種子重算不符："+err.Error(), recomputed, rec.round.GetTotalWin())
	}
}

// unacked 處理伺服器說還沒確認的局（Welcome 或 UNSEEN_RESULTS 附帶的）：是手上待決的那一局 p 就當成它的結果、回 true；
// 是已經記過的（確認在斷線時丟了）就逐欄比對；都不是就是伺服器替這個玩家結算了 bot 不知道的局。
func (b *book) unacked(u *pb.Round, p *pendingSpin) bool {
	id := u.GetRoundId()
	switch rec := b.rounds[id]; {
	case p != nil && id == p.id:
		b.settle(id, p.lineBet, p.commit, u)
		return true
	case rec != nil:
		b.sameRecord("未確認的這一局", rec, u)
	default:
		b.t.missBot++
		b.example(id, "伺服器說有一局沒確認，bot 沒有送過這一局", 0, u.GetTotalBet())
	}
	return false
}

// replayed 核對原樣重送上一局拿回的結果：要和第一次逐欄相同（餘額不動、沒有再結算），不同就是被接受。
func (b *book) replayed(orig *roundRec, r *pb.Round) {
	if diffRound(orig.round, r) != "" {
		b.t.mal.Accepted++
		b.sameRound(orig.id, orig.round, r)
		return
	}
	b.t.mal.Rejected++ // 沒有再結算：拿回的是原結果
}

// attackAccepted 是伺服器接受了不合法輸入（漏洞）：記下來，並照伺服器做的事記帳，讓後面的對帳不被這一筆拖著錯。
func (b *book) attackAccepted(kind Attack, r *pb.Round) {
	b.t.mal.Accepted++
	id := r.GetRoundId()
	b.example(id, "不合法輸入 "+string(kind)+" 被伺服器接受", 0, r.GetTotalBet())
	if old, ok := b.rounds[id]; ok {
		b.sameRound(id, old.round, r)
	} else {
		b.settle(id, r.GetLineBet(), r.GetCommit(), r)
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

// fairRound 把協定的局紀錄轉成驗算的輸入，含面額與每一轉（game-rules §9.1、§9.2）：少帶的話，有追加流程的局會被判成驗算不符。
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
		Stops: fairStops(r.GetStops()), Wins: fairWins(r.GetWins()), Values: r.GetValues(),
	}
	for _, s := range r.GetFreeSpins() {
		out.Subs = append(out.Subs, fair.Sub{
			Index: int(s.GetIndex()), Stops: fairStops(s.GetStops()), Window: s.GetWindow(), Wins: fairWins(s.GetWins()), Values: s.GetValues(),
		})
	}
	return out, nil
}

func fairStops(in []int32) []int {
	out := make([]int, 0, len(in))
	for _, s := range in {
		out = append(out, int(s))
	}
	return out
}

func fairWins(in []*pb.Win) []fair.Win {
	out := make([]fair.Win, 0, len(in))
	for _, w := range in {
		out = append(out, fair.Win{
			Line: int(w.GetLine()), Symbol: w.GetSymbol(), Count: int(w.GetCount()), Multiplier: w.GetMultiplier(), Amount: w.GetAmount(),
		})
	}
	return out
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

// roundReturn 是一局的回報（platform/opsmetrics/SPEC.md §6.1、engine.md §5.8），結果檔的 RTP 照它算，和數學報告的理論 RTP、
// 營運後台的實際 RTP 同一個口徑：總贏分加這一局收集條存量的變化（局後 − 局前），也就是判獎贏分加這一局存入的值。
// 總贏分含滿格的付出，付出是之前存入的值延後入帳；沒有收集條的款式兩邊都是空的，回報等於總贏分。
func roundReturn(r *pb.Round) int64 {
	return r.GetTotalWin() + r.GetMeterAfter().GetBanked() - r.GetMeterBefore().GetBanked()
}
