// Command replay 驗證與產生重播紀錄（netcode §11、docs/verification.md L2）。
//
//	replay verify <檔案…>     重跑每個 .replay.pb，比對檢查點與最終雜湊
//	replay record --out <目錄> 以固定種子與固定輸入產生 5 個黃金重播（只經 make golden-update）
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/proto"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/botai"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/replay"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/prf"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/sim/view"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/memoryrush/v1"
)

var errUsage = errors.New("用法：replay verify <檔案…> | replay record --out <目錄>")

func main() {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.ErrorContext(ctx, "replay 失敗", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "verify":
		return verify(ctx, logger, args[1:])
	case "record":
		fs := flag.NewFlagSet("record", flag.ContinueOnError)
		out := fs.String("out", "games/memory-rush/testdata/golden", "輸出目錄")
		if err := fs.Parse(args[1:]); err != nil {
			return fmt.Errorf("解析參數: %w", err)
		}
		return record(ctx, logger, *out)
	default:
		return errUsage
	}
}

func verify(ctx context.Context, logger *slog.Logger, files []string) error {
	if len(files) == 0 {
		return errUsage
	}
	failed := 0
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // 檔名來自命令列
		if err != nil {
			return fmt.Errorf("讀取 %s: %w", f, err)
		}
		var log pb.ReplayLog
		if err := proto.Unmarshal(b, &log); err != nil {
			return fmt.Errorf("解碼 %s: %w", f, err)
		}
		if err := replay.Verify(&log); err != nil {
			failed++
			logger.ErrorContext(ctx, "重播不符", "file", f, "err", err)
			continue
		}
		logger.InfoContext(ctx, "重播一致", "file", f, "checkpoints", len(log.GetCheckpoints()), "input_ticks", len(log.GetInputs()),
			"final_hash", fmt.Sprintf("%016x", log.GetFinalStateHash()))
	}
	if failed > 0 {
		return fmt.Errorf("%d/%d 個重播不符: %w", failed, len(files), replay.ErrMismatch)
	}
	return nil
}

// scenario 產生某 tick 的輸入。
type scenario struct {
	name  string
	isBot [rules.Seats]bool
	gen   func(s *sim.State) func(s *sim.State) []sim.FireInput
}

func seedOf(name string) prf.Seed { return sha256.Sum256([]byte("memoryrush-golden-" + name)) }

func botsFiring(cfg botai.Config, onlyBoss bool) func(*sim.State) func(*sim.State) []sim.FireInput {
	return func(*sim.State) func(*sim.State) []sim.FireInput {
		var bots [rules.Seats]*botai.Bot
		for i := range bots {
			bots[i] = botai.New(uint8(i), uint64(i)*7919+1, cfg)
		}
		var v view.View
		return func(s *sim.State) []sim.FireInput {
			var out []sim.FireInput
			for i, b := range bots {
				s.PublicView(uint8(i), &v)
				if onlyBoss {
					keep := v.Targets[:0]
					for _, t := range v.Targets {
						if t.Kind == view.KindGPUBoss {
							keep = append(keep, t)
						}
					}
					v.Targets = keep
				}
				if f, ok := b.Decide(&v); ok {
					out = append(out, sim.FireInput{Seat: uint8(i), ClientSeq: f.ClientSeq, Angle: f.Angle, Bet: f.Bet})
				}
			}
			return out
		}
	}
}

// rejectsHeavy 依固定的 splitmix 產生大量不合法輸入（舊序號、押注 3、角度越界、超速）。
func rejectsHeavy(*sim.State) func(*sim.State) []sim.FireInput {
	r := uint64(12345)
	next := func() uint64 {
		r += 0x9e3779b97f4a7c15
		z := r
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		return z ^ (z >> 31)
	}
	var seq [rules.Seats]uint32
	return func(*sim.State) []sim.FireInput {
		var out []sim.FireInput
		for seat := range uint8(rules.Seats) {
			if next()%3 != 0 {
				continue
			}
			for range 1 + next()%3 {
				seq[seat]++
				lo, hi := rules.AngleRange[seat][0], rules.AngleRange[seat][1]
				in := sim.FireInput{Seat: seat, ClientSeq: seq[seat], Angle: lo + uint32(next()%uint64(hi-lo+1)), Bet: []uint32{1, 2, 5}[next()%3]}
				switch next() % 6 {
				case 0:
					in.Bet = 3
				case 1:
					in.Angle = (hi + 1 + uint32(next()%300)) % rules.AngleUnits
				case 2:
					in.ClientSeq = seq[seat] - 1
				}
				out = append(out, in)
			}
		}
		return out
	}
}

func record(ctx context.Context, logger *slog.Logger, dir string) error {
	allIn := botai.Config{MinGap: 4, MaxGap: 4, Bet: 5, Jitter: 8}
	full := botai.Config{MinGap: 4, MaxGap: 4, Bet: 2, Jitter: 24}
	bossCfg := botai.Config{MinGap: 4, MaxGap: 5, Bet: 5, Jitter: 4}
	scenarios := []scenario{
		{name: "idle", isBot: [rules.Seats]bool{}, gen: func(*sim.State) func(*sim.State) []sim.FireInput {
			return func(*sim.State) []sim.FireInput { return nil }
		}},
		{name: "bots-full-speed", isBot: [rules.Seats]bool{true, true, true, true}, gen: botsFiring(full, false)},
		{name: "all-in-5", isBot: [rules.Seats]bool{false, false, true, true}, gen: botsFiring(allIn, false)},
		{name: "frequent-rejects", isBot: [rules.Seats]bool{false, true, false, true}, gen: rejectsHeavy},
		{name: "boss-focus", isBot: [rules.Seats]bool{true, false, false, false}, gen: botsFiring(bossCfg, true)},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // 版控內的資料目錄
		return fmt.Errorf("建立 %s: %w", dir, err)
	}
	for _, sc := range scenarios {
		seed := seedOf(sc.name)
		s := sim.New(seed, sc.isBot)
		if _, err := s.Begin(); err != nil {
			return fmt.Errorf("%s begin: %w", sc.name, err)
		}
		rec := replay.NewRecorder("golden-"+sc.name, seed, sc.isBot, "golden")
		rec.After(s)
		gen := sc.gen(s)
		var fired, rejected int
		for !s.Done() {
			in := gen(s)
			tick := s.Tick
			res, err := s.Step(in)
			if err != nil {
				return fmt.Errorf("%s step %d: %w", sc.name, tick, err)
			}
			rejected += len(res.Rejects)
			for _, e := range res.Events {
				if e.Type == sim.EvBulletFired {
					fired++
				}
			}
			rec.Inputs(tick, in)
			rec.After(s)
		}
		log := rec.Finish(s)
		if err := replay.Verify(log); err != nil {
			return fmt.Errorf("%s 剛產生就驗不過: %w", sc.name, err)
		}
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(log)
		if err != nil {
			return fmt.Errorf("%s marshal: %w", sc.name, err)
		}
		path := filepath.Join(dir, sc.name+".replay.pb")
		if err := os.WriteFile(path, b, 0o644); err != nil { //nolint:gosec // 版控內的資料檔
			return fmt.Errorf("寫入 %s: %w", path, err)
		}
		logger.InfoContext(ctx, "產生黃金重播", "file", path, "fired", fired, "rejected", rejected, "bytes", len(b),
			"final_hash", fmt.Sprintf("%016x", log.GetFinalStateHash()))
	}
	return nil
}
