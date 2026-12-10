package gameday

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
	"github.com/MiskaWu/realtime-arcade/platform/fairness"
)

// book 是一個 bot 自己記的總帳：開戶積分、每一注的扣款、依公開種子自己算出的結算。
// 伺服器每回報一次餘額（接受下注、個人結算、快照）就對一次；對不上記一筆，再改用伺服器的數字，
// 下一筆才是獨立的比對（不讓一個錯誤連帶後面每一筆都算錯）。
type book struct {
	bot     string
	opened  bool
	balance int64

	pending  map[string]*betRec // 送出、還沒有回覆
	accepted map[string]*betRec // 已接受、還沒結算
	settled  map[string]bool
	results  map[string]string          // 局 → 已處理的個人結算內容（重送同樣內容不算重複結算）
	commits  map[string][]byte          // 局 → 種子承諾
	seedBad  map[string]map[string]bool // 局 → 驗種子已記過的問題（公開結果與個人結算各驗一次，同一局只算一列）
	perRound map[string]int             // 局 → 自己被接受的注數（和伺服器日誌對）
	lastBet  map[string]*betRec
	conn     int // 第幾條連線（connected 時加一）

	t tally
}

// betRec 是一注。
type betRec struct {
	id     []byte
	round  string
	area   pb.Area
	amount uint32
	voided bool
	attack Attack // 不是空字串就是惡意輸入
	conn   int    // 送出時是第幾條連線
}

// tally 是一個 bot 的對帳計數；Run 結束時合進 Result。
type tally struct {
	rows, mismatched, dups, missServer, missBot, unverified, gaps, lost int
	diff, wagered, returned                                             uint64
	mal                                                                 MaliciousStats
	rejects                                                             map[string]int
	examples                                                            []Mismatch
}

func newBook(bot string) *book {
	return &book{
		bot: bot, pending: map[string]*betRec{}, accepted: map[string]*betRec{}, settled: map[string]bool{},
		results: map[string]string{}, commits: map[string][]byte{}, seedBad: map[string]map[string]bool{}, perRound: map[string]int{}, lastBet: map[string]*betRec{},
		t: tally{rejects: map[string]int{}},
	}
}

func key(id []byte) string { return hex.EncodeToString(id) }

func (b *book) example(k, what string, bot, server int64) {
	b.t.examples = append(b.t.examples, Mismatch{Bot: b.bot, Key: k, What: what, BotV: bot, Server: server})
}

// check 對一次餘額：對不上記一筆差額，改用伺服器的數字。
func (b *book) check(where string, server uint64) {
	b.t.rows++
	if s := int64(server); s != b.balance {
		b.t.mismatched++
		b.t.diff += uint64(max(s-b.balance, b.balance-s))
		b.example(where, "餘額對不上", b.balance, s)
		b.balance = s
	}
}

// connected 標記新的一條連線。
func (b *book) connected() { b.conn++ }

// sent 記一注已送出。
func (b *book) sent(r *betRec) {
	r.conn = b.conn
	b.pending[key(r.id)] = r
}

func (b *book) roundOpened(round string, commit []byte) {
	if round != "" && len(commit) > 0 {
		b.commits[round] = commit
	}
}

// snapshot 處理（重）連線後的快照：開戶積分、漏看的上一局結算、本局自己的注，最後對餘額。
func (b *book) snapshot(s *pb.TableSnapshot) {
	if !b.opened {
		b.opened = true
		b.balance = ledger.NewPlayerGrant
	}
	b.roundOpened(s.GetRoundId(), s.GetSeedCommit())
	if lr := s.GetLastResult(); lr != nil {
		b.myResult(lr)
	}
	inSnap := map[string]bool{}
	for _, bet := range s.GetMyBets() {
		k := key(bet.GetBetId())
		inSnap[k] = true
		if bet.GetState() != pb.BetState_BET_STATE_ACCEPTED || b.accepted[k] != nil || b.settled[k] {
			continue
		}
		if p := b.pending[k]; p != nil { // 斷線前送出、斷線時被接受：補扣款，記一次缺口
			b.t.gaps++
			b.accept(k, p, bet.GetAmount())
			continue
		}
		b.t.missBot++
		b.example(s.GetRoundId()+"/"+k, "快照裡有 bot 沒送過的注", 0, int64(bet.GetAmount()))
	}
	for k, p := range b.pending { // 本局送出卻不在快照裡：沒送到，沒扣積分（table.md §9）
		if p.round == s.GetRoundId() && !inSnap[k] {
			delete(b.pending, k)
		}
	}
	b.check("快照/"+s.GetRoundId(), s.GetBalance())
}

func (b *book) accept(k string, r *betRec, amount uint32) {
	delete(b.pending, k)
	b.accepted[k] = r
	b.perRound[r.round]++
	b.lastBet[r.round] = r
	b.balance -= int64(amount)
}

func (b *book) betAccepted(a *pb.BetAccepted) {
	k := key(a.GetBet().GetBetId())
	p := b.pending[k]
	switch {
	case p != nil && p.attack != "":
		delete(b.pending, k)
		if p.attack == AttackDupBetID && a.GetResent() {
			b.t.mal.Rejected++ // 冪等：回「重送」、沒有再扣
		} else {
			b.t.mal.Accepted++
			b.accept(k, p, a.GetBet().GetAmount())
		}
	case p != nil:
		b.accept(k, p, a.GetBet().GetAmount())
		p.voided = a.GetVoided()
	case b.accepted[k] != nil || b.settled[k]:
		if !a.GetResent() {
			b.t.dups++
			b.example(a.GetRoundId()+"/"+k, "同一注被接受兩次", 1, 2)
		}
	default:
		b.t.missBot++
		b.example(a.GetRoundId()+"/"+k, "伺服器接受了 bot 沒送過的注", 0, int64(a.GetBet().GetAmount()))
	}
	b.check("接受/"+a.GetRoundId()+"/"+k, a.GetBalance())
}

func (b *book) betRejected(r *pb.BetRejected) {
	k := key(r.GetBetId())
	p := b.pending[k]
	if p == nil {
		return // 重送被拒：狀態不變（§5）
	}
	delete(b.pending, k)
	if p.attack != "" {
		b.t.mal.Rejected++
		return
	}
	b.t.rejects[r.GetReason().String()]++
}

// roundResult 驗種子承諾，並用種子自己算勝方，和伺服器說的勝方比。
func (b *book) roundResult(r *pb.RoundResult) {
	b.verifySeed(r.GetRoundId(), r.GetSeed(), r.GetWinner())
}

func (b *book) verifySeed(round string, seed []byte, winner pb.Area) (rules.Outcome, bool) {
	if len(seed) != len(fairness.Seed{}) {
		b.seedProblem(round, "種子長度不對", int64(len(fairness.Seed{})), int64(len(seed)))
		return 0, false
	}
	var s fairness.Seed
	copy(s[:], seed)
	if c, ok := b.commits[round]; !ok { // 規格 §5.4 第 1 步：沒有下注前收到的承諾，種子就驗不了
		b.seedProblem(round, "沒收到這一局的開局承諾（開局與快照都沒帶），揭露的種子沒有東西可比", 0, 0)
	} else if sum := sha256.Sum256(seed); !bytes.Equal(sum[:], c) {
		b.seedProblem(round, "種子和開局承諾不符", 0, 0)
	}
	o := sim.Resolve(sim.Deal(&s)).Outcome
	if winner != pb.Area_AREA_UNSPECIFIED && pb.Area(o) != winner {
		b.seedProblem(round, "伺服器的勝方和種子算出的不同", int64(o), int64(winner))
	}
	return o, true
}

// myResult 結算自己在這一局的每一注：用種子算出應拿回多少，和伺服器每一注的回報比，最後對結算後的餘額。
func (b *book) myResult(m *pb.MyResult) {
	round := m.GetRoundId()
	sig := fmt.Sprint(m.GetVoided(), m.GetReturns(), m.GetBalance())
	if prev, ok := b.results[round]; ok {
		if prev != sig {
			b.t.dups++
			b.example(round, "同一局的個人結算來了兩份不同的", 0, 0)
		}
		return // 同樣內容的重送（快照的上一局結果）不算重複結算
	}
	b.results[round] = sig
	var outcome rules.Outcome
	if !m.GetVoided() {
		o, ok := b.verifySeed(round, m.GetSeed(), m.GetWinner())
		if !ok {
			return
		}
		outcome = o
	}
	seen := map[string]bool{}
	for _, ret := range m.GetReturns() {
		k := key(ret.GetBetId())
		if seen[k] {
			b.t.dups++
			b.example(round+"/"+k, "個人結算裡同一注出現兩次", 1, 2)
			continue
		}
		seen[k] = true
		r := b.accepted[k]
		if p := b.pending[k]; r == nil && p != nil && p.round == round {
			if p.conn == b.conn { // 連線沒斷：伺服器接受了卻沒回（每一注都要回接受或拒絕），不是補帳
				b.t.lost++
				b.example(round+"/"+k, "連線沒斷，卻沒收到這一注的接受回覆", int64(p.amount), int64(ret.GetAmount()))
			} else { // 斷線時被接受又結算：補上
				b.t.gaps++
			}
			r = p
			b.accept(k, r, ret.GetAmount())
		}
		if r == nil {
			b.t.missBot++
			b.example(round+"/"+k, "結算了 bot 沒有的注", 0, int64(ret.GetReturned()))
			continue
		}
		b.settle(k, r, ret, m.GetVoided(), outcome)
	}
	for k, r := range b.accepted {
		if r.round == round && !seen[k] {
			b.t.missServer++
			b.example(round+"/"+k, "已接受的注沒有結算", int64(r.amount), 0)
			delete(b.accepted, k)
		}
	}
	b.check("結算/"+round, m.GetBalance())
}

func (b *book) settle(k string, r *betRec, ret *pb.BetReturn, voided bool, o rules.Outcome) {
	delete(b.accepted, k)
	b.settled[k] = true
	b.t.rows++
	want := int64(r.amount)
	if !voided && !r.voided {
		st, err := sim.Settle(rules.Area(r.area), int64(r.amount), o)
		if err != nil {
			b.t.mismatched++
			b.example(r.round+"/"+k, "這一注沒辦法結算："+err.Error(), 0, 0)
			return
		}
		want = st.Return()
		b.t.wagered += uint64(r.amount)
		b.t.returned += uint64(ret.GetReturned())
	}
	got := int64(ret.GetReturned())
	if got != want || ret.GetAmount() != r.amount || ret.GetArea() != r.area {
		b.t.mismatched++
		b.t.diff += uint64(max(got-want, want-got))
		b.example(r.round+"/"+k, fmt.Sprintf("押 %s %d：應拿回 %d，伺服器回報 %s %d 拿回 %d", r.area, r.amount, want, ret.GetArea(), ret.GetAmount(), got), want, got)
	}
	// 這一注的錯已經記了；餘額照伺服器回報的拿回數加，接下來的餘額比對只驗帳本有沒有照它自己的回報入帳，同一個錯不算兩次。
	b.balance += got
}

// unsettled 結清到最後都沒結算的注：bot 沒辦法對，算沒對到。
func (b *book) unsettled() {
	b.t.unverified += len(b.accepted)
	for k, r := range b.accepted {
		b.example(r.round+"/"+k, "演練結束時還沒結算", int64(r.amount), 0)
	}
}

// seedProblem 記驗種子的一個問題：同一局只算一列對不上，同一個問題只留一個例子（公開結果與個人結算都會驗同一局）。
func (b *book) seedProblem(round, what string, bot, server int64) {
	seen := b.seedBad[round]
	if seen == nil {
		seen = map[string]bool{}
		b.seedBad[round] = seen
		b.t.mismatched++
	}
	if !seen[what] {
		seen[what] = true
		b.example(round, what, bot, server)
	}
}
