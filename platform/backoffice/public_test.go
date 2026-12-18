package backoffice_test

// SPEC §11 的 L3 斷言，逐條一個測試（驗收 BO5）。資料由契約替身提供，後台照真的流程查詢與判斷。

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
)

func at(minutesAfterOpen int64) int64 { return openAlign + minutesAfterOpen*minuteMs }

// 開關預設是關閉：沒有設定過的遊戲沒有任何列，也不向遊戲查詢統計。
func TestPublicDefaultClosed(t *testing.T) {
	h := newHarness(t, false)
	h.cfg.Public = backoffice.PublicConfig{}
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	g := gameOf(t, h.build())
	if g.Status != backoffice.StatusClosed {
		t.Errorf("狀態應該是 StatusClosed，得到 %v", g.Status)
	}
	if d := drillsOf(&backoffice.View{Games: []backoffice.GameView{g}}); len(d) != 0 {
		t.Errorf("開關關閉時不應該有任何演練列，得到 %v", d)
	}
	if _, q := h.fake.Calls(); q != 0 {
		t.Errorf("開關關閉時不應該查詢統計，查了 %d 次", q)
	}
}

// 真人、補位 bot（drill_id 空字串）的數字不出現；「1 位真人加 3 個補位 bot 同房」。
func TestPublicNoHumanOrFillRows(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(humanRec(at(5), 777001, 700001))
	for i := range int64(3) {
		h.fake.Add(fillRec(at(5), 777010+i, 700010+i))
	}
	h.fake.Add(drillRec(at(6), "d1", 5000, 4800))
	v := h.build()
	if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
		t.Fatalf("只應該有演練 d1，得到 %v", got)
	}
	for _, rv := range v.Games[0].Ranges {
		for _, d := range rv.Drills {
			if d.WagerTotal != 5000 || d.PayoutTotal != 4800 {
				t.Errorf("d1 的押注與派彩應該是 5000、4800，得到 %d、%d（混進了真人或補位 bot）", d.WagerTotal, d.PayoutTotal)
			}
		}
	}
	for _, rk := range backoffice.Ranges {
		_, _, body := render(t, v, "/ops/?range="+string(rk))
		if rk == backoffice.RangeAll { // 資料在開放後幾分鐘，近 24 小時與近 7 天的範圍看不到它
			mustContain(t, body, "演練 d1")
		}
		for _, n := range []int64{777001, 700001, 777010, 777011, 777012, 700010} {
			mustNotContain(t, body, formatInt(n), strconv.FormatInt(n, 10))
		}
	}
}

// 「1 位真人加 1 個演練 bot（d1）同房」，開關關閉時沒有 d1。
func TestPublicHumanWithDrillBotWhenClosed(t *testing.T) {
	h := newHarness(t, false)
	h.fake.Add(humanRec(at(5), 300, 200), drillRec(at(5), "d1", 400, 380))
	v := h.build()
	if got := drillsOf(v); len(got) != 0 {
		t.Errorf("開關關閉時不應該有任何列，得到 %v", got)
	}
	_, _, body := render(t, v, "/ops/")
	mustNotContain(t, body, "d1")
}

// 開放前與真人同房的演練 d0 不公開；開放後下一分鐘才開始、資料延續到下一個整點之後的 d1 照常出現。
func TestPublicPreOpenDrillExcluded(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(humanRec(openAlign-2*hourMs, 50, 40), drillRec(openAlign-2*hourMs, "d0", 60, 50))
	h.fake.Add(drillRec(at(30), "d0", 70, 60))
	// d1：開放時刻（10:00:30）之後的下一分鐘 10:01 開始，延續到 11:30。
	h.fake.Add(drillRec(openAlign, "d1", 100, 95), drillRec(openAlign+89*minuteMs, "d1", 100, 97))
	v := h.build()
	if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
		t.Fatalf("應該只有 d1，得到 %v", got)
	}
}

// 開放後才開始、但有一筆資料來自允許清單以外版本的演練 d2，整次不公開。
func TestPublicDrillWithUnlistedBuildExcluded(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d2", 100, 90))
	bad := drillRec(at(20), "d2", 100, 90)
	bad.Dims.BuildVersion = "b9"
	h.fake.Add(bad, drillRec(at(10), "d1", 100, 90))
	if got := drillsOf(h.build()); !slices.Equal(got, []string{"d1"}) {
		t.Fatalf("d2 有清單以外的版本，應該只有 d1，得到 %v", got)
	}
}

// 開放時刻 400 天前有資料、開放後又用同一個編號的演練 d3 不公開（開放前的判斷分段查到 366 天以前）。
func TestPublicDrillIDReused400DaysEarlier(t *testing.T) {
	h := newHarness(t, true)
	h.cfg.LaunchDay = "2025-10-01"
	h.fake.Add(drillRec(openAlign-400*dayMs, "d3", 10, 9), drillRec(at(10), "d3", 100, 90), drillRec(at(10), "d1", 100, 90))
	v := h.build()
	if g := gameOf(t, v); g.Status != backoffice.StatusOK {
		t.Fatalf("狀態應該是 OK（判斷要分段查，不能送出超過 366 天的範圍），得到 %v", g.Status)
	}
	if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
		t.Fatalf("d3 開放前用過，應該只有 d1，得到 %v", got)
	}
	for _, r := range h.fake.Requests() {
		if r.GetToUnixMs()-r.GetFromUnixMs() > statsfake.AllRangeLimitMs {
			t.Errorf("送出超過 366 天的範圍：%d～%d", r.GetFromUnixMs(), r.GetToUnixMs())
		}
	}
}

// d5 先在允許的版本上跑，之後一段在清單以外的版本，而且那一段晚於 C：看不到 C 之後的資料；C 越過那一段之後整次不公開。
func TestPublicNothingAfterC(t *testing.T) {
	h := newHarness(t, true)
	c := at(120)
	h.fake.SetCompleteUntil(c)
	h.fake.Add(drillRec(at(10), "d5", 1000, 950))
	late := drillRec(at(150), "d5", 333333, 222222)
	late.Dims.BuildVersion = "b9"
	h.fake.Add(late)
	v := h.build()
	if got := drillsOf(v); !slices.Equal(got, []string{"d5"}) {
		t.Fatalf("C 之前 d5 只有允許的版本，應該公開，得到 %v", got)
	}
	for rk, rv := range v.Games[0].Ranges {
		if rv.ToUnixMs > c {
			t.Errorf("範圍 %s 的終點 %d 晚於 C %d", rk, rv.ToUnixMs, c)
		}
		for _, d := range rv.Drills {
			if d.WagerTotal != 1000 {
				t.Errorf("範圍 %s 的 d5 押注應該只有 C 之前的 1000，得到 %d", rk, d.WagerTotal)
			}
		}
	}
	_, _, body := render(t, v, "/ops/?range=all")
	mustNotContain(t, body, formatInt(333333), "333333")

	h.fake.SetCompleteUntil(at(200))
	if got := drillsOf(h.build()); len(got) != 0 {
		t.Fatalf("C 越過清單以外版本的那一段之後，d5 整次不公開，得到 %v", got)
	}
}

// C 不晚於開放時刻（含遊戲回 0：不提供界線）時，那款遊戲沒有任何列。
func TestPublicCNotAfterOpen(t *testing.T) {
	for _, c := range []int64{0, openAlign, openAlign - minuteMs, openedAt.UnixMilli()} {
		h := newHarness(t, true)
		h.fake.SetCompleteUntil(c)
		h.fake.Add(drillRec(at(10), "d1", 100, 90))
		v := h.build()
		if g := gameOf(t, v); g.Status != backoffice.StatusNotYet {
			t.Errorf("C=%d：狀態應該是 StatusNotYet，得到 %v", c, g.Status)
		}
		if got := drillsOf(v); len(got) != 0 {
			t.Errorf("C=%d：不應該有任何列，得到 %v", c, got)
		}
	}
}

// 判斷用的任何一個查詢回 503 或 TOO_MANY_ROWS 時沒有任何列；上線日晚於開放時刻、上線日之前有資料時是設定錯誤。
func TestPublicJudgmentErrors(t *testing.T) {
	unavailable := &statsapi.Error{HTTPStatus: http.StatusServiceUnavailable, Code: opsv1.ErrorCode_ERROR_CODE_UNAVAILABLE}
	tooMany := &statsapi.Error{HTTPStatus: http.StatusBadRequest, Code: opsv1.ErrorCode_ERROR_CODE_TOO_MANY_ROWS}
	cases := []struct {
		name   string
		setup  func(h *harness)
		status backoffice.GameStatus
	}{
		{"第一個判斷查詢回 503", func(h *harness) {
			h.fake.FailWhen(func(n int, _ *opsv1.QueryStatsRequest) error {
				if n == 0 {
					return unavailable
				}
				return nil
			})
		}, backoffice.StatusUnavailable},
		{"每一個判斷查詢都可能失敗：版本查詢回 TOO_MANY_ROWS", func(h *harness) {
			h.fake.FailWhen(func(_ int, r *opsv1.QueryStatsRequest) error {
				if slices.Contains(r.GetGroupBy(), opsv1.Dimension_DIMENSION_BUILD_VERSION) {
					return tooMany
				}
				return nil
			})
		}, backoffice.StatusUnavailable},
		{"網路錯誤", func(h *harness) {
			h.fake.FailWhen(func(int, *opsv1.QueryStatsRequest) error { return errors.New("連不上") })
		}, backoffice.StatusUnavailable},
		{"上線日晚於開放時刻", func(h *harness) { h.cfg.LaunchDay = "2026-12-06" }, backoffice.StatusConfigError},
		{"上線日之前有資料", func(h *harness) { h.fake.Add(drillRec(launchMs-3*dayMs, "dx", 1, 1)) }, backoffice.StatusConfigError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, true)
			h.fake.Add(drillRec(at(10), "d1", 100, 90))
			tc.setup(h)
			v := h.build()
			if g := gameOf(t, v); g.Status != tc.status {
				t.Errorf("狀態應該是 %v，得到 %v", tc.status, g.Status)
			}
			if got := drillsOf(v); len(got) != 0 {
				t.Errorf("不應該有任何列，得到 %v", got)
			}
		})
	}
}

// 允許清單填入不合 SPEC §3 格式的版本、dev 或 unknown 時，設定被拒收；連線與遊戲的欄位不合也拒收。
func TestConfigRejectsBadValues(t *testing.T) {
	base := "link:\n  project: arcade-next\n  port: 9100\n  bundle_file: /run/secrets/svc\ngames:\n" +
		"  - id: memory-rush\n    launch_day: \"2026-12-01\"\n" +
		"    public:\n      enabled: true\n      opened_at: 2026-12-05T10:00:30+08:00\n      allowed_builds: [%s]\n"
	if _, err := backoffice.ParseConfig([]byte(sprintf(base, `"v1.2.3"`)), "prod"); err != nil {
		t.Fatalf("合格的設定被拒收：%v", err)
	}
	for _, bad := range []string{`"v 1"`, `"b/1"`, `""`, `"` + longString(65) + `"`, `"版本一"`, `"dev"`, `"unknown"`} {
		if _, err := backoffice.ParseConfig([]byte(sprintf(base, bad)), "prod"); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("允許清單 %s 應該被拒收，得到 %v", bad, err)
		}
	}
	others := map[string][2]string{
		"遊戲代號不合格式":         {"id: memory-rush\n", "id: Memory_Rush\n"},
		"開了開關卻沒有開放時刻":      {"opened_at: 2026-12-05T10:00:30+08:00\n", ""},
		"專案名稱不合格式":         {"project: arcade-next\n", "project: Arcade_Next\n"},
		"沒有埠":              {"port: 9100\n", "port: 0\n"},
		"憑據不是絕對路徑":         {"bundle_file: /run/secrets/svc\n", "bundle_file: secrets/svc\n"},
		"舊的明文位址欄位（不認得的欄位）": {"launch_day:", "stats_url: http://memory-rush:9100\n    launch_day:"},
	}
	for name, r := range others {
		cfg := replaceOnce(sprintf(base, `"v1"`), r[0], r[1])
		if _, err := backoffice.ParseConfig([]byte(cfg), "prod"); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("%s：應該被拒收，得到 %v", name, err)
		}
	}
}

// 驗收 BR3：上線日自檢只看演練的列（SPEC §11）：上線日之前只有補位 bot 與真人的資料時照常判斷；有演練列時是設定錯誤。
func TestPublicSelfCheckIgnoresFillBots(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(fillRec(launchMs-3*dayMs, 10, 9), humanRec(launchMs-2*dayMs, 10, 9), drillRec(at(10), "d1", 100, 90))
	v := h.build()
	if g := gameOf(t, v); g.Status != backoffice.StatusOK {
		t.Fatalf("上線日之前只有補位 bot 與真人時照常判斷，得到 %v", g.Status)
	}
	if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
		t.Errorf("應該公開 d1，得到 %v", got)
	}
}

// 驗收 BR2：後台白名單的每一個查詢形狀（判斷與顯示）都通過 opsmetrics 的 backoffice 範圍檢查（SPEC §11 L3：直接拿白名單逐一
// 呼叫範圍檢查，不靠遊戲替身）；而且一次刷新實際送出的查詢，分組都在白名單裡。
func TestEveryQueryShapeInBackofficeScope(t *testing.T) {
	shapes := backoffice.QueryShapes()
	if len(shapes) < 4 {
		t.Fatalf("白名單至少有開放前、自檢、版本、經濟、營運幾種形狀，得到 %d 種", len(shapes))
	}
	for name, req := range shapes {
		if err := opsmetrics.CheckScope(svclink.ScopeBackoffice(), req); err != nil {
			t.Errorf("白名單的形狀 %s 不在 backoffice 範圍內：%v", name, err)
		}
	}
	h := newHarness(t, true)
	h.fake.Add(drillRec(launchMs+dayMs, "d0", 1, 1), drillRec(at(10), "d1", 100, 90))
	h.build()
	for _, r := range h.fake.Requests() {
		if err := opsmetrics.CheckScope(svclink.ScopeBackoffice(), r); err != nil {
			t.Errorf("送出的查詢不在 backoffice 範圍內：%v（%v）", err, r)
		}
		found := false
		for _, s := range shapes {
			if slices.Equal(s.GetGroupBy(), r.GetGroupBy()) && proto.Equal(s.GetFilter(), r.GetFilter()) && s.GetBucket() == r.GetBucket() {
				found = true
			}
		}
		if !found {
			t.Errorf("送出的查詢形狀不在白名單裡：%v", r)
		}
	}
}

// 驗收 BR5（裁決 D-2026-12-11-D-01 條件 8）：用本次部署的版本時，頁面照實寫明只顯示整次都跑在這一版上的演練；
// 一次演練有任何資料來自別的版本就整次不公開。手填清單的頁面不出現這句。
func TestPublicDeployedBuildOnly(t *testing.T) {
	h := newHarness(t, true)
	h.cfg.Public.AllowedBuilds = []string{"sha-1a2b3c4"}
	h.cfg.Public.AllowDeployedBuild = true
	mixed := drillRec(at(12), "d2", 5, 5)
	mixed.Dims.BuildVersion = "sha-0000000"
	h.fake.Add(redeploy(drillRec(at(10), "d1", 100, 90)), redeploy(drillRec(at(11), "d2", 100, 90)), mixed)
	v := h.build()
	if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
		t.Fatalf("只公開整次都在本次部署版本上的 d1，得到 %v", got)
	}
	_, _, body := render(t, v, "/ops/?range=all")
	mustContain(t, body, "只顯示整次都跑在目前部署版本（sha-1a2b3c4）上的演練；每次部署新版本，就從新版本的演練重新累計。")

	manual := newHarness(t, true)
	manual.fake.Add(drillRec(at(10), "d1", 100, 90))
	_, _, body = render(t, manual.build(), "/ops/?range=all")
	mustNotContain(t, body, "目前部署版本")
}

func redeploy(r statsfake.Record) statsfake.Record {
	r.Dims.BuildVersion = "sha-1a2b3c4"
	return r
}

// 縱深防禦：已經上公開頁面的演練 d4，補寫一筆早於開放時刻的資料後，下一次重算就沒有 d4。
func TestPublicRecheckAfterPublished(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d4", 100, 90))
	if got := drillsOf(h.build()); !slices.Equal(got, []string{"d4"}) {
		t.Fatalf("補寫前 d4 應該公開，得到 %v", got)
	}
	h.fake.Add(statsfake.Record{
		AtUnixMs: openAlign - 30*minuteMs,
		Dims:     &opsv1.Dimensions{GameId: gameID, PlayerKind: opsv1.PlayerKind_PLAYER_KIND_BOT, DrillId: "d4", BuildVersion: "b1"},
		Ops:      &opsv1.OperationsValues{OnlineSampleSum: 1, OnlinePeak: 1},
	})
	if got := drillsOf(h.build()); len(got) != 0 {
		t.Fatalf("補寫開放前的在線取樣之後，d4 不應該公開，得到 %v", got)
	}
}

// 同一次刷新的判斷與顯示之間，補寫一筆早於 C、來自清單以外版本的資料：第二次判斷不通過，這次沒有那次演練的列。
func TestPublicSecondJudgmentWithinRefresh(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 100, 90), drillRec(at(10), "d6", 100, 90))
	injected := false
	h.fake.BeforeQuery(func(_ int, r *opsv1.QueryStatsRequest) {
		if !injected && slices.Contains(r.GetGroupBy(), opsv1.Dimension_DIMENSION_RTP_VERSION) {
			injected = true
			bad := drillRec(at(20), "d1", 5, 5)
			bad.Dims.BuildVersion = "b9"
			h.fake.Add(bad)
		}
	})
	v := h.build()
	if !injected {
		t.Fatal("沒有送出顯示用的查詢")
	}
	if got := drillsOf(v); !slices.Equal(got, []string{"d6"}) {
		t.Fatalf("第二次判斷看到 d1 有清單以外的版本，這次應該只有 d6，得到 %v", got)
	}
}

// 顯示用的每一個查詢起點不早於開放時刻、終點不晚於 C；起點早於開放時刻的只有判斷用的查詢，而且它們的終點不晚於開放時刻。
func TestPublicDisplayQueriesWithinOpenAndC(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	h.build()
	reqs := h.fake.Requests()
	if len(reqs) == 0 {
		t.Fatal("沒有任何查詢")
	}
	display := 0
	for _, r := range reqs {
		from, to := r.GetFromUnixMs(), r.GetToUnixMs()
		if r.GetFilter().GetPlayerKind() != opsv1.PlayerKind_PLAYER_KIND_BOT {
			t.Errorf("每個查詢都要過濾 player_kind = BOT：%v", r)
		}
		if r.GetBucket() != opsv1.Bucket_BUCKET_ALL {
			t.Errorf("公開頁只用 BUCKET_ALL：%v", r)
		}
		if slices.Contains(r.GetGroupBy(), opsv1.Dimension_DIMENSION_RTP_VERSION) || isOpsDisplay(r) {
			display++
			if from < openAlign || to > defaultC {
				t.Errorf("顯示查詢 %d～%d 超出 [開放 %d, C %d]", from, to, openAlign, defaultC)
			}
			continue
		}
		if from < openAlign && to > openAlign {
			t.Errorf("判斷查詢 %d～%d 跨過開放時刻", from, to)
		}
	}
	if display == 0 {
		t.Error("沒有顯示用的查詢")
	}
}

// 公開頁只顯示演練列用到的（RTP 版本, 下注種類）；只有真人押過的組合看不到（SPEC §11「Describe 的內容」）。
func TestPublicDescribeCombosOnlyFromDrillRows(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(humanRec(at(5), 10, 9), drillRec(at(6), "d1", 100, 90))
	_, _, body := render(t, h.build(), "/ops/?range=all")
	mustContain(t, body, "r1")
	mustNotContain(t, body, "r-human-only", "blue")
}

// isOpsDisplay：顯示在線與局數用的查詢，依演練分組、不分版本。
func isOpsDisplay(r *opsv1.QueryStatsRequest) bool {
	return slices.Equal(r.GetGroupBy(), []opsv1.Dimension{opsv1.Dimension_DIMENSION_DRILL_ID}) && r.GetFromUnixMs() >= openAlign
}

// C 取 C0 與版本查詢界線的較小值：版本查詢回 0（不提供界線）時 C 是 0，那款是「尚無已完成的資料」，
// 不送任何顯示查詢（SPEC §11「C 的順序」；回 0 不算倒退，見 SPEC §4）。
func TestPublicCTakesVersionQueryBoundary(t *testing.T) {
	h := newHarness(t, true)
	h.fake.Add(drillRec(at(10), "d1", 100, 90))
	h.fake.BeforeQuery(func(_ int, r *opsv1.QueryStatsRequest) {
		if slices.Contains(r.GetGroupBy(), opsv1.Dimension_DIMENSION_BUILD_VERSION) {
			h.fake.SetCompleteUntil(0)
		}
	})
	v := h.build()
	if got := gameOf(t, v).Status; got != backoffice.StatusNotYet {
		t.Fatalf("版本查詢不提供界線時狀態應該是「尚無已完成的資料」，得到 %v", got)
	}
	for _, r := range h.fake.Requests() {
		if slices.Contains(r.GetGroupBy(), opsv1.Dimension_DIMENSION_RTP_VERSION) || isOpsDisplay(r) {
			t.Fatalf("C 是 0 時不應該送顯示查詢，卻送了 %v", r)
		}
	}
}

// 遊戲給的文字一律限長度再顯示（SPEC §10 D 列；ADR-0006「類 B 的影響範圍」：冒充遊戲的一方能回任意文字），跳脫由範本做。
// 演練編號不合 SPEC §3 格式（[a-z0-9-]{1,40}）的列不公開。
func TestGameTextLimited(t *testing.T) {
	page := func(n int) string {
		h := newHarness(t, true)
		huge := strings.Repeat("長", n)
		d := describe()
		d.DisplayName = huge
		d.MetricSources[0].Description, d.MetricSources[0].Query = huge, huge
		d.TheoreticalRtps[0].MathReportPath = huge
		h.fake.SetDescribe(d)
		h.fake.Add(drillRec(at(10), "d1", 100, 90), drillRec(at(10), strings.Repeat("x", 41), 100, 90), drillRec(at(10), "D_UP", 100, 90))
		v := h.build()
		if got := drillsOf(v); !slices.Equal(got, []string{"d1"}) {
			t.Fatalf("只公開格式合規則的 d1，得到 %v", got)
		}
		_, _, body := render(t, v, "/ops/?range=all")
		return body
	}
	// 長度有上限：遊戲回五萬字和回剛好超過上限的字，頁面一樣長。
	if a, b := strings.Count(page(50_000), "長"), strings.Count(page(2001), "長"); a != b || a == 0 {
		t.Errorf("遊戲給的長文字沒有限長度：五萬字時頁面有 %d 個字，2001 字時 %d 個", a, b)
	}
}
