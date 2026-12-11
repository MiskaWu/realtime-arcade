package opsstats

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"net/http"
	"slices"
	"strconv"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/opsrec"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

// fillCohort 是補位 bot 的族群（SPEC §3 bot_cohort）。演練 bot 的族群照演練登入時給的（玩家的演練身分）。
const fillCohort = "fill"

// recKind 是一筆紀錄的種類。
type recKind uint8

const (
	recSettlement recKind = iota // 結算紀錄：命中開出結果（遊戲側）
	recRefund                    // 退款紀錄：子彈逾時或局終仍在飛（遊戲側）
	entWager                     // 押注分錄（帳本側）
	entPayout                    // 派彩分錄
	entLose                      // 輸的分錄：不進任何帳本值，只參與重複結算
	entRefund                    // 純退款分錄
)

// source 是 SPEC §6.2 的三種來源，順序就是同一時刻時的取用順序：遊戲側的紀錄、押注類分錄、結果類分錄。
func (k recKind) source() int {
	switch k {
	case recSettlement, recRefund:
		return 0
	case entWager:
		return 1
	case entPayout, entLose, entRefund:
	}
	return 2
}

// entryKinds 把落庫的分錄種類對到這裡的紀錄種類；不認得的種類當成結果類（照樣參與重複結算，不進帳本值）。
var entryKinds = map[opsrec.EntryKind]recKind{
	opsrec.EntryWager: entWager, opsrec.EntryPayout: entPayout, opsrec.EntryLose: entLose, opsrec.EntryRefund: entRefund,
}

// key 是一場之內的結算鍵。結算鍵是（玩家, （場次, 用戶端序號））；一位玩家一場只坐一個座位，而且一次只算一場，
// 所以場內用（座位, 用戶端序號）就夠。
type key struct {
	seat uint8
	seq  uint32
}

// rec 是一筆紀錄攤平後的樣子。
type rec struct {
	kind   recKind
	k      key
	at     int64
	order  int    // 讀回的順序：同一時刻時依它排序
	amount uint64 // 結算紀錄是押注，其他是金額
	payout uint64 // 只有結算紀錄有
	target string // 只有結算紀錄有
	build  string
}

func flatten(m *store.OpsMatch) []rec {
	out := make([]rec, 0, len(m.Settlements)+len(m.Refunds)+len(m.Ledger))
	for _, s := range m.Settlements {
		out = append(out, rec{kind: recSettlement, k: key{s.Seat, s.ClientSeq}, at: s.AtMS, amount: s.Bet, payout: s.Payout, target: s.Target, build: s.Build})
	}
	for _, r := range m.Refunds {
		out = append(out, rec{kind: recRefund, k: key{r.Seat, r.ClientSeq}, at: r.AtMS, amount: r.Amount, build: r.Build})
	}
	for _, e := range m.Ledger {
		k, ok := entryKinds[e.Kind]
		if !ok {
			k = entLose
		}
		out = append(out, rec{kind: k, k: key{e.Seat, e.ClientSeq}, at: e.AtMS, amount: e.Amount, build: e.Build})
	}
	for i := range out {
		out[i].order = i
	}
	return out
}

// placed 是一筆紀錄歸到的時刻與維度（SPEC §4 的歸屬時刻表）。
type placed struct {
	at    int64
	order int
	d     dims
}

type gkey struct {
	bucket int64
	d      dims
}

type econAcc struct {
	wager, payout, refund uint64
	settlements           uint64
	sq                    big.Int
	players               map[string]struct{}
}

type opsAcc struct {
	rounds, dups          uint64
	wager, payout, refund uint64
}

// acc 一場一場累加；記憶體只跟列數與下注玩家數有關，不跟範圍內的紀錄數有關（裁決 M-01 第 6 點 (e)）。
type acc struct {
	p    *plan
	econ map[gkey]*econAcc
	ops  map[gkey]*opsAcc
}

var errTooManyRows = &opsmetrics.Error{Status: http.StatusBadRequest, Code: pb.ErrorCode_ERROR_CODE_TOO_MANY_ROWS, Message: "列數超過上限，請縮小範圍或減少分組"}

func (a *acc) opsAt(at int64, d dims) *opsAcc {
	k := gkey{a.p.bucketOf(at), a.p.mask(d, true)}
	o := a.ops[k]
	if o == nil {
		o = &opsAcc{}
		a.ops[k] = o
	}
	return o
}

func (a *acc) econAt(at int64, d dims) *econAcc {
	k := gkey{a.p.bucketOf(at), a.p.mask(d, false)}
	e := a.econ[k]
	if e == nil {
		e = &econAcc{players: map[string]struct{}{}}
		a.econ[k] = e
	}
	return e
}

// addMatch 算一場（SPEC §4、§6.2、§6.3）。歸屬與第 k 次重複都在整場上算完，最後才套範圍與過濾（裁決 M-01 第 6 點 (b)）。
func (a *acc) addMatch(m *store.OpsMatch) error {
	p := a.p
	rtp := strconv.Itoa(m.RulesVersion)
	player := func(seat uint8) string {
		if int(seat) < len(m.PlayerIDs) && m.PlayerIDs[seat] != "" {
			return m.PlayerIDs[seat]
		}
		return "fill:" + m.ID + ":" + strconv.Itoa(int(seat)) // 補位 bot 沒有帳號：一場一個座位就是一位
	}
	dimsOf := func(r *rec, bet string) dims {
		d := dims{game: GameID, kind: pb.PlayerKind_PLAYER_KIND_HUMAN, rtp: rtp, build: r.build, bet: bet}
		switch {
		case int(r.k.seat) >= len(m.PlayerIDs) || m.PlayerIDs[r.k.seat] == "":
			d.kind, d.cohort = pb.PlayerKind_PLAYER_KIND_BOT, fillCohort
		case m.Drills[r.k.seat].Drill != "": // 演練登入的玩家：那個演練的 bot
			d.kind, d.drill, d.cohort = pb.PlayerKind_PLAYER_KIND_BOT, m.Drills[r.k.seat].Drill, m.Drills[r.k.seat].Cohort
		}
		return d
	}
	recs := flatten(m)
	earlier := func(a, b *rec) bool { return a.at < b.at || a.at == b.at && a.order < b.order }
	firstSet, firstRef := map[key]*rec{}, map[key]*rec{}
	for i := range recs {
		r := &recs[i]
		switch r.kind {
		case recSettlement:
			if cur := firstSet[r.k]; cur == nil || earlier(r, cur) {
				firstSet[r.k] = r
			}
		case recRefund:
			if cur := firstRef[r.k]; cur == nil || earlier(r, cur) {
				firstRef[r.k] = r
			}
		case entWager, entPayout, entLose, entRefund:
		}
	}
	// place 是 SPEC §4 與 §6.3：遊戲側的紀錄用自己的時刻與維度；押注分錄跟著同一鍵最早的結算紀錄（沒有就跟最早的退款紀錄）；
	// 結果類分錄跟著種類相符的那一筆（派彩對有派彩的結算、輸對沒派彩的結算、純退款對退款紀錄）。找不到或種類不符就是孤兒，用自己的。
	place := func(r *rec) placed {
		at := func(src *rec, bet string) placed { return placed{at: src.at, order: r.order, d: dimsOf(src, bet)} }
		s, f := firstSet[r.k], firstRef[r.k]
		switch r.kind {
		case recSettlement:
			return at(r, r.target)
		case recRefund:
			return at(r, "")
		case entWager:
			if s != nil {
				return at(s, s.target)
			}
			if f != nil {
				return at(f, "")
			}
		case entPayout:
			if s != nil && s.payout > 0 {
				return at(s, s.target)
			}
		case entLose:
			if s != nil && s.payout == 0 {
				return at(s, s.target)
			}
		case entRefund:
			if f != nil {
				return at(f, "")
			}
		}
		return at(r, "")
	}

	// 局數用每個座位最早的結算紀錄的維度：有押注開出結果的座位才算，一個座位一場只算一次。
	firstOfSeat := map[uint8]*rec{}
	for _, s := range firstSet {
		if cur := firstOfSeat[s.k.seat]; cur == nil || earlier(s, cur) {
			firstOfSeat[s.k.seat] = s
		}
	}
	roundDims := make([]dims, 0, len(firstOfSeat))
	for _, s := range firstOfSeat {
		roundDims = append(roundDims, dimsOf(s, s.target))
	}

	sources := map[key]*[3][]placed{}
	for i := range recs {
		r := &recs[i]
		pl := place(r)
		s := sources[r.k]
		if s == nil {
			s = &[3][]placed{}
			sources[r.k] = s
		}
		s[r.kind.source()] = append(s[r.kind.source()], pl)
		if !p.in(pl.at) {
			continue
		}
		opsOK := !p.noOps && p.match(pl.d, true)
		switch r.kind {
		case recSettlement:
			if p.match(pl.d, false) {
				e := a.econAt(pl.at, pl.d)
				e.wager += r.amount
				e.payout += r.payout
				e.settlements++
				var sq big.Int
				sq.SetUint64(r.amount)
				e.sq.Add(&e.sq, sq.Mul(&sq, &sq))
				e.players[player(r.k.seat)] = struct{}{}
			}
		case recRefund:
			if p.match(pl.d, false) {
				a.econAt(pl.at, pl.d).refund += r.amount
			}
		case entWager:
			if opsOK {
				a.opsAt(pl.at, pl.d).wager += r.amount
			}
		case entPayout:
			if opsOK {
				a.opsAt(pl.at, pl.d).payout += r.amount
			}
		case entRefund:
			if opsOK {
				a.opsAt(pl.at, pl.d).refund += r.amount
			}
		case entLose:
		}
	}
	if !p.noOps {
		a.countDuplicates(sources)
		a.countRound(m.EndedAtMS, roundDims)
	}
	if len(a.econ) > maxRows || len(a.ops) > maxRows {
		return errTooManyRows
	}
	return nil
}

// countRound 是 SPEC §6.4 的局數：這一場在每一列（有押注開出結果的玩家的維度）各算一次，歸到結束的時刻。
func (a *acc) countRound(endedAt int64, seats []dims) {
	if !a.p.in(endedAt) {
		return
	}
	seen := map[gkey]bool{}
	for _, d := range seats {
		if !a.p.match(d, true) {
			continue
		}
		k := gkey{a.p.bucketOf(endedAt), a.p.mask(d, true)}
		if !seen[k] {
			seen[k] = true
			a.opsAt(endedAt, d).rounds++
		}
	}
}

// countDuplicates 是 SPEC §6.2 第 3 點：一個鍵的第 k 次重複（k ≥ 2）在至少一種來源有 k 筆時存在，
// 歸到各來源第 k 筆裡時刻最早的那一筆；時刻相同依「遊戲側紀錄、押注類、結果類」取。每一種來源各自依（時刻, 讀回順序）排序。
func (a *acc) countDuplicates(keys map[key]*[3][]placed) {
	for _, s := range keys {
		n := 0
		for i := range s {
			n = max(n, len(s[i]))
		}
		if n < 2 {
			continue
		}
		for i := range s {
			slices.SortFunc(s[i], func(x, y placed) int { return cmp.Or(cmp.Compare(x.at, y.at), cmp.Compare(x.order, y.order)) })
		}
		for k := 2; k <= n; k++ {
			var best *placed
			for i := range s {
				if len(s[i]) >= k && (best == nil || s[i][k-1].at < best.at) {
					best = &s[i][k-1]
				}
			}
			if a.p.in(best.at) && a.p.match(best.d, true) {
				a.opsAt(best.at, best.d).dups++
			}
		}
	}
}

// boundaryRetryMS 是等不到完整界線時建議的重試間隔（SPEC §7 的 503，和外殼名額滿時相同）。
const boundaryRetryMS = 1000

// Reader 是統計要的落庫資料（*store.Postgres 與 *store.Memory 實作 store.OpsReader）。
type Reader interface {
	EachOpsMatch(ctx context.Context, fromMS, toMS int64, fn func(*store.OpsMatch) error) (int64, error)
}

// run 一場一場讀、一場一場算。同一個回應裡的資料與完整界線來自同一個讀取點（Reader 的保證，SPEC §4 性質 3）。
func run(ctx context.Context, r Reader, p *plan) (*pb.QueryStatsResponse, error) {
	a := &acc{p: p, econ: map[gkey]*econAcc{}, ops: map[gkey]*opsAcc{}}
	completeUntil, err := r.EachOpsMatch(ctx, p.from, p.to, a.addMatch)
	if err != nil {
		if errors.Is(err, errTooManyRows) {
			return nil, errTooManyRows
		}
		if errors.Is(err, store.ErrBusy) {
			return nil, &opsmetrics.Error{Status: http.StatusServiceUnavailable, Code: pb.ErrorCode_ERROR_CODE_UNAVAILABLE, Message: "完整界線忙碌中", RetryAfterMS: boundaryRetryMS}
		}
		return nil, err //nolint:wrapcheck // 呼叫端（Service.Query）包裝
	}
	return &pb.QueryStatsResponse{
		EconomyRows: economyRows(p, a.econ), OperationsRows: operationsRows(a.ops), Buckets: p.buckets(),
		// 完整界線（SPEC §4）：落庫版照 RULES.md「完整界線」的做法產生；記憶體儲存回 0（不提供界線）。
		CompleteUntilUnixMs: completeUntil,
	}, nil
}

func economyRows(p *plan, m map[gkey]*econAcc) []*pb.EconomyRow {
	out := make([]*pb.EconomyRow, 0, len(m))
	for _, k := range sortedKeys(m) {
		a := m[k]
		if a.wager == 0 && a.payout == 0 && a.settlements == 0 && a.refund == 0 {
			continue
		}
		v := &pb.EconomyValues{
			WagerTotal: int64(a.wager), PayoutTotal: int64(a.payout), Settlements: a.settlements,
			RefundTotal: int64(a.refund), DistinctPlayers: uint64(len(a.players)),
		}
		if p.single {
			f, _ := new(big.Float).SetInt(&a.sq).Float64()
			v.EventWagerSqSum = &f
		}
		out = append(out, &pb.EconomyRow{BucketStartUnixMs: k.bucket, Dimensions: k.d.proto(), Values: v})
	}
	return out
}

func operationsRows(m map[gkey]*opsAcc) []*pb.OperationsRow {
	out := make([]*pb.OperationsRow, 0, len(m))
	for _, k := range sortedKeys(m) {
		a := m[k]
		if a.rounds == 0 && a.dups == 0 && a.wager == 0 && a.payout == 0 && a.refund == 0 {
			continue
		}
		out = append(out, &pb.OperationsRow{BucketStartUnixMs: k.bucket, Dimensions: k.d.proto(), Values: &pb.OperationsValues{
			Rounds: a.rounds, DuplicateSettlements: proto.Uint64(a.dups),
			LedgerWagerTotal: proto.Int64(int64(a.wager)), LedgerPayoutTotal: proto.Int64(int64(a.payout)),
			LedgerRefundTotal: proto.Int64(int64(a.refund)),
		}})
	}
	return out
}

func sortedKeys[V any](m map[gkey]V) []gkey {
	keys := make([]gkey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b gkey) int { return cmp.Or(cmp.Compare(a.bucket, b.bucket), compareDims(a.d, b.d)) })
	return keys
}
