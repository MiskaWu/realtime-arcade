package backoffice_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
)

const (
	gameID   = "memory-rush"
	minuteMs = int64(60_000)
	hourMs   = 60 * minuteMs
	dayMs    = 24 * hourMs
)

var taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// 上線日 2026-12-01；開關在 2026-12-05 10:00:30 打開，往後對齊到分鐘是 10:01。
var (
	launchMs  = time.Date(2026, 12, 1, 0, 0, 0, 0, taipei).UnixMilli()
	openedAt  = time.Date(2026, 12, 5, 10, 0, 30, 0, taipei)
	openAlign = time.Date(2026, 12, 5, 10, 1, 0, 0, taipei).UnixMilli()
	// 預設的完整界線：開放後第三天 12:00；現在時刻比它晚一點。
	defaultC = time.Date(2026, 12, 8, 12, 0, 0, 0, taipei).UnixMilli()
	nowT     = time.Date(2026, 12, 8, 12, 5, 0, 0, taipei)
)

func describe() *opsv1.DescribeResponse {
	return &opsv1.DescribeResponse{
		GameId:           gameID,
		DisplayName:      "搶記憶體",
		BuildVersion:     "b1",
		InterfaceVersion: statsapi.InterfaceVersion,
		SettlementScope:  opsv1.SettlementScope_SETTLEMENT_SCOPE_PER_WAGER,
		TheoreticalRtps: []*opsv1.TheoreticalRtp{
			{RtpVersion: "r1", BetType: "red", Rtp: 0.96, PayoutVariancePerUnit: proto.Float64(1.0), MathReportPath: "games/memory-rush/docs/math-report.md"},
			// 只有真人押過的組合：公開頁不得出現（SPEC §11「Describe 的內容」）。
			{RtpVersion: "r-human-only", BetType: "blue", Rtp: 0.95, PayoutVariancePerUnit: proto.Float64(2.0)},
		},
		MetricSources: []*opsv1.MetricSource{
			{Field: "EconomyValues.wager_total", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的押注合計", Query: "SELECT sum(wager) FROM settlements WHERE …"},
			{Field: "EconomyValues.payout_total", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "結算紀錄的派彩合計", Query: "SELECT sum(payout) FROM settlements WHERE …"},
			{Field: "OperationsValues.rounds", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "有押注開出結果的局數", Query: "SELECT count(DISTINCT match_id) …"},
			{Field: "OperationsValues.online_peak", Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣"},
			{Field: "OperationsValues.online_sample_sum", Kind: opsv1.SourceKind_SOURCE_KIND_SERVER_SAMPLE, Description: "每 10 秒的在線取樣"},
			{Field: "EconomyValues.event_wager_sq_sum", Kind: opsv1.SourceKind_SOURCE_KIND_STORE_QUERY, Description: "每個結算事件押注合計的平方和"},
		},
	}
}

func gameCfg(enabled bool) backoffice.GameConfig {
	return backoffice.GameConfig{
		ID: gameID, LaunchDay: "2026-12-01",
		Public: backoffice.PublicConfig{Enabled: enabled, OpenedAt: openedAt, AllowedBuilds: []string{"b1"}},
	}
}

func newFake() *statsfake.Fake {
	f := statsfake.New(describe())
	f.SetCompleteUntil(defaultC)
	return f
}

type rec struct {
	at                    int64
	kind                  opsv1.PlayerKind
	drill, cohort, build  string
	rtp, bet              string
	wager, payout, refund int64
	ret                   *int64 // 回報總額；nil 是不帶（等於派彩）
	settlements, rounds   uint64
	peak                  uint32
	sampleSum             uint64
	sqSum                 float64
}

func (r rec) record() statsfake.Record {
	d := &opsv1.Dimensions{
		GameId: gameID, PlayerKind: r.kind, DrillId: r.drill, BotCohort: r.cohort,
		BuildVersion: r.build, RtpVersion: r.rtp, BetType: r.bet,
	}
	return statsfake.Record{
		AtUnixMs: r.at, Dims: d,
		Econ: &opsv1.EconomyValues{
			WagerTotal: r.wager, PayoutTotal: r.payout, RefundTotal: r.refund,
			Settlements: r.settlements, DistinctPlayers: 1, EventWagerSqSum: proto.Float64(r.sqSum),
			ReturnTotal: r.ret,
		},
		Ops: &opsv1.OperationsValues{Rounds: r.rounds, OnlinePeak: r.peak, OnlineSampleSum: r.sampleSum, DistinctPlayers: 1},
	}
}

// drillRec 是一筆演練 bot 的資料，預設在允許的版本 b1。
func drillRec(at int64, drill string, wager, payout int64) statsfake.Record {
	return rec{
		at: at, kind: opsv1.PlayerKind_PLAYER_KIND_BOT, drill: drill, cohort: "steady", build: "b1",
		rtp: "r1", bet: "red", wager: wager, payout: payout, settlements: uint64(wager), rounds: 3, peak: 4, sampleSum: 24,
		sqSum: float64(wager),
	}.record()
}

func humanRec(at, wager, payout int64) statsfake.Record {
	return rec{
		at: at, kind: opsv1.PlayerKind_PLAYER_KIND_HUMAN, build: "b1", rtp: "r-human-only", bet: "blue",
		wager: wager, payout: payout, settlements: 1, rounds: 1, peak: 1, sampleSum: 6, sqSum: float64(wager * wager),
	}.record()
}

func fillRec(at, wager, payout int64) statsfake.Record {
	return rec{
		at: at, kind: opsv1.PlayerKind_PLAYER_KIND_BOT, cohort: "fill", build: "b1", rtp: "r1", bet: "red",
		wager: wager, payout: payout, settlements: 1, rounds: 1, peak: 3, sampleSum: 18, sqSum: float64(wager * wager),
	}.record()
}

type harness struct {
	t       *testing.T
	fake    *statsfake.Fake
	cfg     backoffice.GameConfig
	tracker *backoffice.Tracker
	state   string
}

func newHarness(t *testing.T, enabled bool) *harness {
	t.Helper()
	state := filepath.Join(t.TempDir(), "state.json")
	tr, err := backoffice.OpenTracker(state)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, fake: newFake(), cfg: gameCfg(enabled), tracker: tr, state: state}
}

// build 刷新一次。替身包成 liveClient，所以頁面走正式模式；示範模式的測試用 buildDemo。
func (h *harness) build() *backoffice.View {
	h.t.Helper()
	return h.buildWith(liveClient{h.fake})
}

// buildDemo 直接把替身交給後台，頁面走示範模式（cmd/server 與 demo 套件的接法）。
func (h *harness) buildDemo() *backoffice.View {
	h.t.Helper()
	return h.buildWith(h.fake)
}

func (h *harness) buildWith(c statsapi.Client) *backoffice.View {
	r := backoffice.NewRefresher([]backoffice.GameConfig{h.cfg}, map[string]statsapi.Client{gameID: c}, h.tracker)
	return r.Build(context.Background(), nowT)
}

// liveClient 只嵌入介面，替身「是示範資料」的標記不會傳上來：測試用它代表真的統計端點。
type liveClient struct{ statsapi.Client }

func gameOf(t *testing.T, v *backoffice.View) backoffice.GameView {
	t.Helper()
	if v == nil || len(v.Games) != 1 {
		t.Fatalf("View 應該剛好有一款遊戲，得到 %+v", v)
	}
	return v.Games[0]
}

// drillsOf 回傳所有時間範圍裡出現過的演練編號（排序、不重複）。
func drillsOf(v *backoffice.View) []string {
	var out []string
	for _, g := range v.Games {
		for _, rv := range g.Ranges {
			for _, d := range rv.Drills {
				if !slices.Contains(out, d.DrillID) {
					out = append(out, d.DrillID)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func render(t *testing.T, v *backoffice.View, target string) (int, http.Header, string) {
	t.Helper()
	s, err := backoffice.NewServer("/ops/", backoffice.RateConfig{PerMinute: 600, Burst: 600}, nil, func() time.Time { return nowT })
	if err != nil {
		t.Fatal(err)
	}
	s.SetView(v)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, rec.Result().Header, string(body)
}

func mustContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Errorf("頁面應該包含 %q", s)
		}
	}
}

func mustNotContain(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if strings.Contains(body, s) {
			t.Errorf("頁面不應該包含 %q", s)
		}
	}
}
