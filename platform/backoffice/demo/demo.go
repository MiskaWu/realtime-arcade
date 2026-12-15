// Package demo 是營運後台的示範資料：三款遊戲都用契約替身（statsfake），數字是寫好的演練帳目，不連任何遊戲。
// 各遊戲的統計端點接上之前，部署出去的後台（cmd/server）與本機截圖都用它；替身實作 statsapi.Synthetic，
// 所以頁面自動走示範模式，頁首標「示範資料」。
package demo

import (
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
)

const (
	minuteMs = int64(60_000)
	hourMs   = 60 * minuteMs
)

var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// Setup 以 now 為準造三款遊戲的設定與替身：開放 74 小時前、上線 10 天前，資料一直到 now 前兩分鐘。
// 搶記憶體與老虎機公開中（老虎機有一次演練超出容許帶），百家樂開關關著。
func Setup(now time.Time) ([]backoffice.GameConfig, map[string]statsapi.Client) {
	nowMs := now.UnixMilli()
	opened := now.Add(-74 * time.Hour)
	launch := now.Add(-10 * 24 * time.Hour).In(taipei).Format(time.DateOnly)
	c := nowMs - nowMs%minuteMs - 2*minuteMs
	open := opened.UnixMilli()
	openA := open - open%minuteMs + minuteMs

	games := []backoffice.GameConfig{
		{
			ID: "memory-rush", LaunchDay: launch,
			Public: backoffice.PublicConfig{Enabled: true, OpenedAt: opened, AllowedBuilds: []string{"v0.9.2"}},
		},
		{
			ID: "slots", LaunchDay: launch,
			Public: backoffice.PublicConfig{Enabled: true, OpenedAt: opened, AllowedBuilds: []string{"v0.3.0"}},
		},
		{ID: "baccarat", Name: "百家樂", LaunchDay: launch},
	}

	b := builder{withOps: map[string]bool{}}
	mr := statsfake.New(describe("memory-rush", "搶記憶體", "v0.9.2", []*opsv1.TheoreticalRtp{
		theo("rtp-2", "near", 0.95, 0.9984), theo("rtp-2", "far", 0.95, 4.2),
	}))
	mr.SetCompleteUntil(c)
	b.hourly(mr, "mr", openA+hourMs, c, "e1-1207", "steady", "v0.9.2", "rtp-2", "near", 4000, 0.9512, 4000)
	b.hourly(mr, "mr", openA+hourMs, c, "e1-1207", "steady", "v0.9.2", "rtp-2", "far", 1500, 0.948, 1500)
	b.hourly(mr, "mr", c-20*hourMs, c, "e2-1209", "whale", "v0.9.2", "rtp-2", "near", 9000, 0.9493, 9000)
	// 真人與補位 bot：公開頁不得出現。
	b.hourly(mr, "mr", openA, c, "", "", "v0.9.2", "rtp-2", "near", 700, 0.9, 700)

	sl := statsfake.New(describe("slots", "老虎機", "v0.3.0", []*opsv1.TheoreticalRtp{
		theo("rtp-1", "base", 0.965, 31.5),
	}))
	sl.SetCompleteUntil(c)
	b.hourly(sl, "sl", openA+2*hourMs, c, "e1-1208", "steady", "v0.3.0", "rtp-1", "base", 3000, 0.99, 400)
	b.hourly(sl, "sl", c-6*hourMs, c, "e3-1209", "burst", "v0.3.0", "rtp-1", "base", 200, 1.4, 200)

	ba := statsfake.New(describe("baccarat", "百家樂", "v0.2.1", nil))

	return games, map[string]statsapi.Client{"memory-rush": mr, "slots": sl, "baccarat": ba}
}

func describe(id, name, build string, theos []*opsv1.TheoreticalRtp) *opsv1.DescribeResponse {
	return &opsv1.DescribeResponse{
		GameId: id, DisplayName: name, BuildVersion: build, InterfaceVersion: statsapi.InterfaceVersion,
		SettlementScope: opsv1.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER, TheoreticalRtps: theos,
		MetricSources: []*opsv1.MetricSource{
			{Field: opsmetrics.Key(&opsv1.EconomyValues{}, "wager_total"), Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的押注合計（替身）", Query: "SELECT sum(wager) FROM settlements WHERE settled_at >= $1 AND settled_at < $2 …"},
			{Field: opsmetrics.Key(&opsv1.EconomyValues{}, "payout_total"), Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的派彩合計（替身）", Query: "SELECT sum(payout) FROM settlements WHERE settled_at >= $1 AND settled_at < $2 …"},
			{Field: opsmetrics.Key(&opsv1.EconomyValues{}, "event_wager_sq_sum"), Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "每個結算事件押注合計的平方和（替身）"},
			{Field: opsmetrics.Key(&opsv1.OperationsValues{}, "rounds"), Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "有押注開出結果的局數（替身）"},
			{Field: opsmetrics.Key(&opsv1.OperationsValues{}, "online_peak"), Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣（替身）"},
			{Field: opsmetrics.Key(&opsv1.OperationsValues{}, "online_sample_sum"), Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣（替身）"},
		},
	}
}

func theo(rtp, bet string, r, variance float64) *opsv1.TheoreticalRtp {
	return &opsv1.TheoreticalRtp{
		RtpVersion: rtp, BetType: bet, Rtp: r, PayoutVariancePerUnit: proto.Float64(variance),
		MathReportPath: "docs/math-report.md（替身）",
	}
}

// builder 記住哪些演練已經放過營運數字：在線與局數屬於演練、不屬於下注種類，
// 同一次演練只在第一種下注放，免得替身相加後重複計算。
type builder struct{ withOps map[string]bool }

// hourly 從 from 到 to 每小時放一筆：押注 wager、派彩 wager×rtp、平方和 sq（每注 1 單位時等於押注）。
// drill 為空字串時是真人（展示「不會出現」）。game 只用來區分各款的演練編號。
func (b builder) hourly(f *statsfake.Fake, game string, from, to int64, drill, cohort, build, rtp, bet string, wager int64, actual float64, sq int64) {
	kind := opsv1.PlayerKind_PLAYER_KIND_BOT
	if drill == "" {
		kind = opsv1.PlayerKind_PLAYER_KIND_HUMAN
	}
	key := fmt.Sprintf("%s/%s", game, drill)
	withOps := !b.withOps[key]
	b.withOps[key] = true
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
