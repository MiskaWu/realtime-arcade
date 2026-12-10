// 營運後台的本機展示：三款遊戲都用契約替身（statsfake），資料是寫死的演練數字，不連任何遊戲。
// 用來看版面、截圖與審查；不是正式環境的進入點（那是 cmd/backoffice）。
// 替身實作 statsapi.Synthetic，所以頁面自動走示範模式：頁首標「示範資料」（backoffice.DemoNotice）。
//
//	go run ./platform/backoffice/cmd/backoffice-demo -listen 127.0.0.1:18090
//	然後開 http://127.0.0.1:18090/ops/
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

const (
	minuteMs = int64(60_000)
	hourMs   = 60 * minuteMs
	dayMs    = 24 * hourMs
)

var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

func main() {
	listen := flag.String("listen", "127.0.0.1:18090", "監聽位址")
	flag.Parse()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger, *listen); err != nil {
		logger.ErrorContext(context.Background(), "展示結束", "err", err)
		os.Exit(1) // 進入點唯一的結束碼出口
	}
}

func run(logger *slog.Logger, listen string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	now := backoffice.RealNow()
	nowMs := now.UnixMilli()
	opened := now.Add(-74 * time.Hour)
	launch := now.Add(-10 * 24 * time.Hour).In(taipei).Format(time.DateOnly)
	c := nowMs - nowMs%minuteMs - 2*minuteMs
	open := opened.UnixMilli()
	openA := open - open%minuteMs + minuteMs

	games := []backoffice.GameConfig{
		{
			ID: "memory-rush", StatsURL: "demo", KeyEnv: "DEMO", LaunchDay: launch,
			Public: backoffice.PublicConfig{Enabled: true, OpenedAt: opened, AllowedBuilds: []string{"v0.9.2"}},
		},
		{
			ID: "slots", StatsURL: "demo", KeyEnv: "DEMO", LaunchDay: launch,
			Public: backoffice.PublicConfig{Enabled: true, OpenedAt: opened, AllowedBuilds: []string{"v0.3.0"}},
		},
		{ID: "baccarat", Name: "百家樂", StatsURL: "demo", KeyEnv: "DEMO", LaunchDay: launch},
	}

	mr := statsfake.New(describe("memory-rush", "搶記憶體", "v0.9.2", []*opsv1.TheoreticalRtp{
		theo("rtp-2", "near", 0.95, 0.9984), theo("rtp-2", "far", 0.95, 4.2),
	}))
	mr.SetCompleteUntil(c)
	hourly(mr, openA+hourMs, c, "e1-1207", "steady", "v0.9.2", "rtp-2", "near", 4000, 0.9512, 4000)
	hourly(mr, openA+hourMs, c, "e1-1207", "steady", "v0.9.2", "rtp-2", "far", 1500, 0.948, 1500)
	hourly(mr, c-20*hourMs, c, "e2-1209", "whale", "v0.9.2", "rtp-2", "near", 9000, 0.9493, 9000)
	// 真人與補位 bot：公開頁不得出現。
	hourly(mr, openA, c, "", "", "v0.9.2", "rtp-2", "near", 700, 0.9, 700)

	sl := statsfake.New(describe("slots", "老虎機", "v0.3.0", []*opsv1.TheoreticalRtp{
		theo("rtp-1", "base", 0.965, 31.5),
	}))
	sl.SetCompleteUntil(c)
	hourly(sl, openA+2*hourMs, c, "e1-1208", "steady", "v0.3.0", "rtp-1", "base", 3000, 0.99, 400)
	hourly(sl, c-6*hourMs, c, "e3-1209", "burst", "v0.3.0", "rtp-1", "base", 200, 1.4, 200)

	ba := statsfake.New(describe("baccarat", "百家樂", "v0.2.1", nil))

	dir, err := os.MkdirTemp("", "backoffice-demo-")
	if err != nil {
		return fmt.Errorf("暫存資料夾: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tracker, err := backoffice.OpenTracker(filepath.Join(dir, "state.json"))
	if err != nil {
		return fmt.Errorf("狀態檔: %w", err)
	}
	srv, err := backoffice.NewServer("/ops/", backoffice.RateConfig{PerMinute: 600, Burst: 100}, 0, backoffice.RealNow)
	if err != nil {
		return fmt.Errorf("公開頁: %w", err)
	}
	srv.Logger = logger
	ref := backoffice.NewRefresher(games, map[string]statsapi.Client{"memory-rush": mr, "slots": sl, "baccarat": ba}, tracker)
	ref.Logger = logger
	if err := backoffice.Run(ctx, logger, listen, srv, ref, 30*time.Second, backoffice.RealNow); err != nil {
		return fmt.Errorf("展示: %w", err)
	}
	return nil
}

func describe(id, name, build string, theos []*opsv1.TheoreticalRtp) *opsv1.DescribeResponse {
	return &opsv1.DescribeResponse{
		GameId: id, DisplayName: name, BuildVersion: build, InterfaceVersion: statsapi.InterfaceVersion,
		SettlementScope: opsv1.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER, TheoreticalRtps: theos,
		MetricSources: []*opsv1.MetricSource{
			{Field: "wager_total", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的押注合計（替身）", Query: "SELECT sum(wager) FROM settlements WHERE settled_at >= $1 AND settled_at < $2 …"},
			{Field: "payout_total", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的派彩合計（替身）", Query: "SELECT sum(payout) FROM settlements WHERE settled_at >= $1 AND settled_at < $2 …"},
			{Field: "event_wager_sq_sum", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "每個結算事件押注合計的平方和（替身）"},
			{Field: "rounds", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "有押注開出結果的局數（替身）"},
			{Field: "online_peak", Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣（替身）"},
			{Field: "online_sample_sum", Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣（替身）"},
		},
	}
}

func theo(rtp, bet string, r, variance float64) *opsv1.TheoreticalRtp {
	return &opsv1.TheoreticalRtp{
		RtpVersion: rtp, BetType: bet, Rtp: r, PayoutVariancePerUnit: proto.Float64(variance),
		MathReportPath: "docs/math-report.md（替身）",
	}
}

// hourly 從 from 到 to 每小時放一筆：押注 wager、派彩 wager×rtp、平方和 sq（每注 1 單位時等於押注）。
// drill 為空字串時是真人（展示「不會出現」）。
func hourly(f *statsfake.Fake, from, to int64, drill, cohort, build, rtp, bet string, wager int64, actual float64, sq int64) {
	kind := opsv1.PlayerKind_PLAYER_KIND_BOT
	if drill == "" {
		kind = opsv1.PlayerKind_PLAYER_KIND_HUMAN
	}
	// 在線與局數屬於演練、不屬於下注種類：同一次演練只在第一種下注放營運數字，免得替身相加後重複計算。
	key := fmt.Sprintf("%p/%s", f, drill)
	withOps := !opsAdded[key]
	opsAdded[key] = true
	for t := from; t < to; t += hourMs {
		var ops *opsv1.OperationsValues
		if withOps {
			ops = &opsv1.OperationsValues{Rounds: uint64(wager / 40), OnlinePeak: 4, OnlineSampleSum: 4 * 6 * 60, DistinctPlayers: 4}
		}
		f.Add(statsfake.Record{
			AtUnixMs: t,
			Dims: &opsv1.Dimensions{
				GameId: "demo", PlayerKind: kind, DrillId: drill, BotCohort: cohort,
				BuildVersion: build, RtpVersion: rtp, BetType: bet,
			},
			Econ: &opsv1.EconomyValues{
				WagerTotal: wager, PayoutTotal: int64(float64(wager) * actual),
				Settlements: uint64(wager), EventWagerSqSum: proto.Float64(float64(sq)), DistinctPlayers: 4,
			},
			Ops: ops,
		})
	}
}

var opsAdded = map[string]bool{}
