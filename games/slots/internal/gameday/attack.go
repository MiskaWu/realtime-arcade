package gameday

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/ids"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// errMalicious 是不合法輸入拿到的回覆和規格說的不同（被接受另外計數，這裡是拒絕的理由不對）。
var errMalicious = errors.New("不合法輸入的回覆和規格不同")

// garbage 是解不開的位元組：伺服器要以 INVALID_REQUEST 關線（platform/wsconn）。
var garbage = []byte("\xff\xff\xff\xffnot-a-protobuf")

// attackOnce 送一次不合法輸入並核對回覆（game-rules §6、§11.3）：
// 拒絕的理由要對；重送上一局要拿回同一個結果、不能再結算；已修剪的局號要回 ROUND_ID_CONFLICT，拿到結果就是被接受。
// 條件還不夠（還沒有上一局、還沒有被修剪的局）時不送、不計數。回 errConn 時 bot 重連。
func (b *bot) attackOnce(ctx context.Context, kind Attack) error {
	var (
		id     string
		msg    *pb.ClientMessage
		raw    []byte
		want   pb.RejectCode
		replay *roundRec
	)
	last := b.last()
	switch kind {
	case AttackBadLineBet:
		id, want = ids.UUID(), pb.RejectCode_REJECT_CODE_INVALID_REQUEST
		msg = b.spinMsg(id, b.badLineBet(), b.commit)
	case AttackBadRoundID:
		id, want = "not-a-round-id", pb.RejectCode_REJECT_CODE_INVALID_REQUEST
		msg = b.spinMsg(id, b.options[0], b.commit)
	case AttackBadCommit:
		id, want = ids.UUID(), pb.RejectCode_REJECT_CODE_SEED_COMMIT_MISMATCH
		msg = b.spinMsg(id, b.options[0], strings.Repeat("0", 64))
	case AttackConflict:
		other, ok := b.otherLineBet(last)
		if !ok {
			return nil
		}
		id, want = last.id, pb.RejectCode_REJECT_CODE_ROUND_ID_CONFLICT
		msg = b.spinMsg(id, other, last.round.GetCommit())
	case AttackReplay:
		if last == nil {
			return nil
		}
		id, replay = last.id, last
		msg = b.spinMsg(id, last.lineBet, last.round.GetCommit())
	case AttackTrimmedReplay:
		n := len(b.book.order) - historyLimit // 伺服器只留最近 historyLimit 局，更早的局號都已修剪
		if n <= 0 {
			return nil
		}
		old := b.book.rounds[b.book.order[b.rng.IntN(n)]]
		id, want = old.id, pb.RejectCode_REJECT_CODE_ROUND_ID_CONFLICT
		msg = b.spinMsg(id, old.lineBet, old.round.GetCommit())
	case AttackGarbage:
		raw = garbage
	case AttackUnseen:
		return nil // 要接在一局之後、確認之前，由 spin 處理
	}
	b.count(kind)
	if err := b.send(ctx, msg, raw); err != nil {
		return err
	}
	m, err := read(ctx, b.ws, false)
	if err != nil {
		return b.noReply(err)
	}
	if r := m.GetSpinResult(); r != nil {
		if replay != nil {
			return b.replayed(replay, r.GetRound())
		}
		return b.accepted(ctx, kind, r.GetRound())
	}
	rej := m.GetRejected()
	if rej == nil {
		return fmt.Errorf("%w: 回不合法輸入的不是 SpinResult 或 Rejected", errProtocol)
	}
	b.book.t.mal.Rejected++
	if rej.GetSeeds() != nil {
		b.book.balanceCheck("不合法輸入被拒時附帶的餘額", rej.GetBalance())
	}
	if replay != nil || rej.GetCode() != want {
		b.fail("malicious", fmt.Errorf("%w: %s 回 %s，規格是 %s", errMalicious, kind, rej.GetCode(), wantText(replay, want)))
	}
	return nil
}

// attackUnseen 在一局拿到結果、還沒確認時開新局：伺服器要回 UNSEEN_RESULTS 並附上那一局（game-rules §6 第 7 步）。
func (b *bot) attackUnseen(ctx context.Context, p *pendingSpin) error {
	b.count(AttackUnseen)
	id := ids.UUID()
	if err := b.send(ctx, b.spinMsg(id, p.lineBet, b.commit), nil); err != nil {
		return err
	}
	m, err := read(ctx, b.ws, false)
	if err != nil {
		return b.noReply(err)
	}
	if r := m.GetSpinResult(); r != nil {
		return b.accepted(ctx, AttackUnseen, r.GetRound())
	}
	rej := m.GetRejected()
	if rej == nil {
		return fmt.Errorf("%w: 回不合法輸入的不是 SpinResult 或 Rejected", errProtocol)
	}
	b.book.t.mal.Rejected++
	u := rej.GetUnseen()
	if rej.GetCode() != pb.RejectCode_REJECT_CODE_UNSEEN_RESULTS || u.GetRoundId() != p.id {
		b.fail("malicious", fmt.Errorf("%w: unseen 回 %s（附帶的局對不對：%t）", errMalicious, rej.GetCode(), u.GetRoundId() == p.id))
		return nil
	}
	b.book.sameRound(p.id, b.book.rounds[p.id].round, u)
	return nil
}

func (b *bot) count(kind Attack) {
	mal := &b.book.t.mal
	mal.Sent++
	if mal.Kinds == nil {
		mal.Kinds = map[string]int{}
	}
	mal.Kinds[string(kind)]++
}

// noReply 處理不合法輸入之後讀不到回覆：伺服器以 INVALID_REQUEST 關線算被關線，其他算沒有回覆。都要重連。
func (b *bot) noReply(err error) error {
	var ce *closedError
	if errors.As(err, &ce) && ce.code == closeInvalid {
		b.book.t.mal.Closed++
	} else {
		b.book.t.mal.Unanswered++
	}
	return err
}

// replayed 核對原樣重送上一局拿回的結果：要和第一次逐欄相同（餘額不動、沒有再結算），不同就是被接受。
func (b *bot) replayed(orig *roundRec, r *pb.Round) error {
	if diffRound(orig.round, r) != "" {
		b.book.t.mal.Accepted++
		b.book.sameRound(orig.id, orig.round, r)
		return nil
	}
	b.book.t.mal.Rejected++ // 沒有再結算：拿回的是原結果
	return nil
}

// accepted 是伺服器接受了不合法輸入（漏洞）：記下來，並照伺服器做的事記帳、確認，讓後面的對帳不被這一筆拖著錯。
func (b *bot) accepted(ctx context.Context, kind Attack, r *pb.Round) error {
	b.book.t.mal.Accepted++
	id := r.GetRoundId()
	b.book.example(id, "不合法輸入 "+string(kind)+" 被伺服器接受", 0, r.GetTotalBet())
	if old, ok := b.book.rounds[id]; ok {
		b.book.sameRound(id, old.round, r)
	} else {
		b.book.settle(id, r.GetLineBet(), r.GetCommit(), r)
	}
	return b.ack(ctx, id)
}

// last 是最近結算的一局；還沒有就是 nil。
func (b *bot) last() *roundRec {
	if len(b.book.order) == 0 {
		return nil
	}
	return b.book.rounds[b.book.order[len(b.book.order)-1]]
}

// badLineBet 是不在選項裡的最小正整數。
func (b *bot) badLineBet() int64 {
	v := int64(1)
	for slices.Contains(b.options, v) {
		v++
	}
	return v
}

// otherLineBet 是選項裡和那一局不同的線注；沒有那一局或只有一個選項時回 false。
func (b *bot) otherLineBet(r *roundRec) (int64, bool) {
	if r == nil {
		return 0, false
	}
	for _, v := range b.options {
		if v != r.lineBet {
			return v, true
		}
	}
	return 0, false
}

func wantText(replay *roundRec, want pb.RejectCode) string {
	if replay != nil {
		return "回原結果"
	}
	return want.String()
}
