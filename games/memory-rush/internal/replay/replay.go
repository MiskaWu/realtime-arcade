// Package replay 記錄與重跑一局（netcode §11）。同一支 Verify 用在 L2 黃金回歸、games/memory-rush/cmd/replay verify 與房間的事後稽核。
package replay

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime/debug"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

// ProtocolVersion 是本建置的協定語意版本（protocol.md §2）。
const ProtocolVersion = 1

// CheckpointInterval 是雜湊檢查點的間隔（tick）。
const CheckpointInterval = 20

// 驗證失敗的種類。
var (
	ErrRulesVersion = errors.New("重播的 rules_version 與目前的 sim 不同；規則改了請走 /spec-change 並重產黃金重播")
	ErrHeader       = errors.New("重播表頭不合法")
	ErrCommit       = errors.New("種子與承諾不符")
	ErrMismatch     = errors.New("狀態雜湊不符")
)

// MismatchError 指出第一個雜湊不符的 tick。
type MismatchError struct {
	Tick      uint32
	Want, Got uint64
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("tick %d 狀態雜湊不符：紀錄 %016x，重跑 %016x", e.Tick, e.Want, e.Got)
}

func (e *MismatchError) Unwrap() error { return ErrMismatch }

// SimBuild 回傳建置的 VCS 版本，沒有就回 "dev"。
func SimBuild() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 12 {
				return s.Value[:12]
			}
		}
	}
	return "dev"
}

// Recorder 在房間跑局的同時累積重播紀錄。
type Recorder struct {
	log *pb.ReplayLog
}

// NewRecorder 以種子與座位資訊建立紀錄器。
func NewRecorder(matchID string, seed prf.Seed, isBot [rules.Seats]bool, simBuild string) *Recorder {
	commit := prf.Commit(&seed)
	return &Recorder{log: &pb.ReplayLog{Header: &pb.ReplayHeader{
		MatchId: matchID, RulesVersion: rules.RulesVersion, ProtocolVersion: ProtocolVersion, SimBuild: simBuild,
		Seed: bytes.Clone(seed[:]), SeedCommit: commit[:], RoundTicks: rules.RoundTicks, SeatIsBot: isBot[:],
	}}}
}

// Inputs 記錄 tick 的輸入；inputs 必須是 Step 之後的順序（Step 會就地排序）。
func (r *Recorder) Inputs(tick uint32, inputs []sim.FireInput) {
	if len(inputs) == 0 {
		return
	}
	ti := &pb.TickInputs{Tick: tick, Fires: make([]*pb.FireInput, len(inputs))}
	for i, in := range inputs {
		ti.Fires[i] = &pb.FireInput{Seat: uint32(in.Seat), ClientSeq: in.ClientSeq, Angle: in.Angle, Bet: in.Bet}
	}
	r.log.Inputs = append(r.log.Inputs, ti)
}

// After 在每次 Step（以及 Begin）之後呼叫：tick 為 20 的倍數時記檢查點。
func (r *Recorder) After(s *sim.State) {
	if s.Tick%CheckpointInterval == 0 {
		r.log.Checkpoints = append(r.log.Checkpoints, &pb.HashCheckpoint{Tick: s.Tick, StateHash: s.Hash()})
	}
}

// Finish 寫入最終雜湊並回傳紀錄。
func (r *Recorder) Finish(s *sim.State) *pb.ReplayLog {
	r.log.FinalStateHash = s.Hash()
	return r.log
}

// Play 依紀錄重跑一局，每 tick 後呼叫 onTick（可為 nil），回傳最終狀態。不比對雜湊。
func Play(log *pb.ReplayLog, onTick func(*sim.State)) (*sim.State, error) {
	h := log.GetHeader()
	if h == nil || len(h.GetSeed()) != 32 || len(h.GetSeatIsBot()) != rules.Seats {
		return nil, fmt.Errorf("表頭缺欄位: %w", ErrHeader)
	}
	if h.GetRulesVersion() != rules.RulesVersion {
		return nil, fmt.Errorf("紀錄 %d、目前 %d: %w", h.GetRulesVersion(), rules.RulesVersion, ErrRulesVersion)
	}
	if h.GetRoundTicks() != rules.RoundTicks {
		return nil, fmt.Errorf("round_ticks=%d: %w", h.GetRoundTicks(), ErrHeader)
	}
	var seed prf.Seed
	copy(seed[:], h.GetSeed())
	if c := sha256.Sum256(seed[:]); !bytes.Equal(c[:], h.GetSeedCommit()) {
		return nil, ErrCommit
	}
	var isBot [rules.Seats]bool
	copy(isBot[:], h.GetSeatIsBot())
	s := sim.New(seed, isBot)
	if _, err := s.Begin(); err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	if onTick != nil {
		onTick(s)
	}
	inputs := log.GetInputs()
	buf := make([]sim.FireInput, 0, 16)
	next := 0
	var prevTick uint32
	for !s.Done() {
		buf = buf[:0]
		if next < len(inputs) && inputs[next].GetTick() == s.Tick {
			for _, f := range inputs[next].GetFires() {
				if f.GetSeat() >= rules.Seats {
					return nil, fmt.Errorf("tick %d 座位 %d: %w", s.Tick, f.GetSeat(), ErrHeader)
				}
				buf = append(buf, sim.FireInput{Seat: uint8(f.GetSeat()), ClientSeq: f.GetClientSeq(), Angle: f.GetAngle(), Bet: f.GetBet()})
			}
			next++
		} else if next < len(inputs) && (inputs[next].GetTick() < s.Tick || (next > 0 && inputs[next].GetTick() <= prevTick)) {
			return nil, fmt.Errorf("輸入 tick %d 沒有遞增: %w", inputs[next].GetTick(), ErrHeader)
		}
		prevTick = s.Tick
		if _, err := s.Step(buf); err != nil {
			return nil, fmt.Errorf("step %d: %w", s.Tick, err)
		}
		if onTick != nil {
			onTick(s)
		}
	}
	if next != len(inputs) {
		return nil, fmt.Errorf("有 %d 筆輸入落在局終之後: %w", len(inputs)-next, ErrHeader)
	}
	return s, nil
}

// Verify 重跑並比對每個檢查點與最終雜湊；回傳第一個不符之處。
func Verify(log *pb.ReplayLog) error {
	cps := log.GetCheckpoints()
	ci := 0
	var mismatch *MismatchError
	final, err := Play(log, func(s *sim.State) {
		if mismatch != nil || ci >= len(cps) || cps[ci].GetTick() != s.Tick {
			return
		}
		if got := s.Hash(); got != cps[ci].GetStateHash() {
			mismatch = &MismatchError{Tick: s.Tick, Want: cps[ci].GetStateHash(), Got: got}
		}
		ci++
	})
	if err != nil {
		return err
	}
	if mismatch != nil {
		return mismatch
	}
	if ci != len(cps) {
		return fmt.Errorf("有 %d 個檢查點沒有對到 tick: %w", len(cps)-ci, ErrHeader)
	}
	if got := final.Hash(); got != log.GetFinalStateHash() {
		return &MismatchError{Tick: final.Tick, Want: log.GetFinalStateHash(), Got: got}
	}
	return nil
}
