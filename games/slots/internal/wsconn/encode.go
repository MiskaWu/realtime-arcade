package wsconn

import (
	"encoding/hex"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// codes 把結算的錯誤碼對到協定。
var codes = map[settle.Code]pb.RejectCode{
	settle.InvalidRequest:      pb.RejectCode_REJECT_CODE_INVALID_REQUEST,
	settle.RoundIDConflict:     pb.RejectCode_REJECT_CODE_ROUND_ID_CONFLICT,
	settle.TitleUnavailable:    pb.RejectCode_REJECT_CODE_TITLE_UNAVAILABLE,
	settle.SeedCommitMismatch:  pb.RejectCode_REJECT_CODE_SEED_COMMIT_MISMATCH,
	settle.SeedExhausted:       pb.RejectCode_REJECT_CODE_SEED_EXHAUSTED,
	settle.VersionChanged:      pb.RejectCode_REJECT_CODE_VERSION_CHANGED,
	settle.UnseenResults:       pb.RejectCode_REJECT_CODE_UNSEEN_RESULTS,
	settle.InsufficientCredits: pb.RejectCode_REJECT_CODE_INSUFFICIENT_CREDITS,
	settle.RateLimited:         pb.RejectCode_REJECT_CODE_RATE_LIMITED,
	settle.Unavailable:         pb.RejectCode_REJECT_CODE_UNAVAILABLE,
}

func hexOf(h [32]byte) string { return hex.EncodeToString(h[:]) }

// parseHash 解 64 個小寫十六進位字元。
func parseHash(s string) ([32]byte, bool) {
	var h [32]byte
	if len(s) != 2*len(h) {
		return h, false
	}
	if _, err := hex.Decode(h[:], []byte(s)); err != nil || hexOf(h) != s {
		return [32]byte{}, false
	}
	return h, true
}

func welcome(st settle.State, info settle.Info) *pb.Welcome {
	w := &pb.Welcome{
		Balance: st.Account.Balance, LineBetOptions: info.LineBets, BetUnits: info.Units,
		Effective: version(info.Effective), Seeds: seeds(&st.Account),
	}
	if st.Unacked != nil {
		w.Unacked = round(st.Unacked)
	}
	if info.Meter {
		w.Meter = meter(&st.Account.Meter)
	}
	return w
}

func version(v settle.Version) *pb.Version {
	return &pb.Version{Id: v.ID, Rtp: v.RTP, Hash: hexOf(v.Combo.Hash), RulesVersion: v.Combo.Rules}
}

// seeds 只放公開的部分：已啟用與待啟用種子期的 server_seed 不出伺服器。
func seeds(a *settle.Account) *pb.SeedState {
	s := &pb.SeedState{Pending: &pb.PendingSeed{Commit: hexOf(a.Pending.Commit), Version: version(a.Pending.Version)}}
	if e := a.Active; e != nil {
		s.Active = &pb.ActiveSeed{Commit: hexOf(e.Commit), ClientSeed: e.ClientSeed, Version: version(e.Version), NextNonce: e.NextNonce}
	}
	return s
}

func round(r *settle.Round) *pb.Round {
	out := &pb.Round{
		RoundId: r.ID, TitleId: r.Title, Version: version(r.Version), LineBet: r.LineBet, TotalBet: r.TotalBet,
		Commit: hexOf(r.Commit), ClientSeed: r.ClientSeed, Nonce: r.Nonce, Window: r.Window, TotalWin: r.TotalWin,
		BalanceBefore: r.BalanceBefore, BalanceAfter: r.BalanceAfter, TimeMs: r.At.UnixMilli(),
		Stops: stops(r.Stops), Wins: wins(r.Wins), Values: r.Values,
	}
	if r.MeterBefore != nil && r.MeterAfter != nil {
		out.MeterBefore, out.MeterAfter = meter(r.MeterBefore), meter(r.MeterAfter)
		out.MeterDrops, out.MeterPaid = int32(r.MeterDrops), r.MeterPaid
	}
	for _, s := range r.Subs {
		out.FreeSpins = append(out.FreeSpins, &pb.FreeSpin{Index: int32(s.Index), Stops: stops(s.Stops), Window: s.Window, Wins: wins(s.Wins), Values: s.Values})
	}
	return out
}

// meter 是收集條的協定形式（game-rules §9.4）。
func meter(m *settle.Meter) *pb.Meter {
	return &pb.Meter{Cells: int32(m.Cells), Banked: m.Banked, LastRoundId: m.Last}
}

func stops(s []int) []int32 {
	out := make([]int32, len(s))
	for i, v := range s {
		out[i] = int32(v)
	}
	return out
}

func wins(ws []settle.Win) []*pb.Win {
	out := make([]*pb.Win, len(ws))
	for i, w := range ws {
		out[i] = &pb.Win{Line: int32(w.Line), Symbol: w.Symbol, Count: int32(w.Count), Multiplier: w.Multiplier, Amount: w.Amount}
	}
	return out
}
