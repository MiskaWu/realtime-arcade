package backoffice_test

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsfake"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// siteYAML 是一份合格的預備站設定；%s 換成 slots 的 public 區塊。
const siteYAML = `link:
  project: arcade-next
  port: 9100
  bundle_file: /run/secrets/svc
games:
  - id: slots
    name: 老虎機
    launch_day: "2026-12-01"
    public:
%s
  - id: baccarat
    launch_day: "2026-12-01"
`

const openDeployed = "      enabled: true\n      opened_at: 2026-12-05T10:00:30+08:00\n      allow_deployed_build: true"

func parse(t *testing.T, public, stage string) (*backoffice.Config, error) {
	t.Helper()
	return backoffice.ParseConfig([]byte(sprintf(siteYAML, public)), stage)
}

// 驗收 BR5、BR18（裁決 D-2026-12-11-D-01 條件 1、3、4，D-2026-12-18-D-01）：允許本次部署的版本只有會部署的兩個環境（next、prod）的設定能寫；
// 用了它就要有合格式的 MR_BUILD_VERSION（dev、unknown、空字串都不行），不能和手填清單並用；
// 合格時允許的版本就是那一個值。
func TestDeployedBuild(t *testing.T) {
	c, err := parse(t, openDeployed, backoffice.StageNext)
	if err != nil {
		t.Fatalf("預備站的設定應該收：%v", err)
	}
	for _, bad := range []string{"", "dev", "unknown", "sha-12345", "sha-1234567x", "v1.2.3", "sha-ABCDEF0"} {
		if aerr := c.ApplyDeployedBuild(bad); !errors.Is(aerr, backoffice.ErrConfig) {
			t.Errorf("MR_BUILD_VERSION=%q 應該不啟動，得到 %v", bad, aerr)
		}
	}
	if err = c.ApplyDeployedBuild("sha-1a2b3c4"); err != nil {
		t.Fatalf("合格的版本被拒收：%v", err)
	}
	if got := c.Games[0].Public.AllowedBuilds; !slices.Equal(got, []string{"sha-1a2b3c4"}) {
		t.Errorf("允許的版本應該只有本次部署的版本，得到 %v", got)
	}
	if got := c.Games[1].Public.AllowedBuilds; len(got) != 0 {
		t.Errorf("沒寫 allow_deployed_build 的遊戲不受影響，得到 %v", got)
	}

	if _, err = parse(t, openDeployed, backoffice.StageProd); err != nil {
		t.Errorf("正式站的設定也能用本次部署的版本，得到 %v", err)
	}
	for _, stage := range []string{"", "staging", "dev"} {
		if _, err = parse(t, openDeployed, stage); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("環境 %q 的設定帶 allow_deployed_build 應該不啟動，得到 %v", stage, err)
		}
	}
	if _, err = parse(t, openDeployed+"\n      allowed_builds: [sha-0000000]", backoffice.StageNext); !errors.Is(err, backoffice.ErrConfig) {
		t.Errorf("同一款兩種寫法並用應該不啟動，得到 %v", err)
	}

	// 沒有任何一款用這個寫法時，版本不影響啟動（手填清單照舊）。
	manual, err := parse(t, "      enabled: true\n      opened_at: 2026-12-05T10:00:30+08:00\n      allowed_builds: [v1.2.3]", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if err := manual.ApplyDeployedBuild(""); err != nil || !slices.Equal(manual.Games[0].Public.AllowedBuilds, []string{"v1.2.3"}) {
		t.Errorf("手填清單不受 MR_BUILD_VERSION 影響，得到 %v %v", manual.Games[0].Public.AllowedBuilds, err)
	}
}

// siteProjects 是每個會部署的環境與它的專案（deploy/ci/services.sh env-of）：有一份站台設定的環境恰好是這幾個。
var siteProjects = map[string]string{backoffice.StageNext: "arcade-next", backoffice.StageProd: "arcade"}

// 驗收 BR4、BR5、BR18：內嵌的站台設定是預備站與正式站各一份，每一份都照它的環境解析得過；
// 遊戲代號對得上 games/<id>；兩個環境的三款都用本次部署的版本，各連自己專案的遊戲。
func TestSiteConfigs(t *testing.T) {
	if got, want := backoffice.SiteStages(), slices.Sorted(maps.Keys(siteProjects)); !slices.Equal(got, want) {
		t.Fatalf("內嵌的站台設定應該是 %v，得到 %v", want, got)
	}
	for stage, project := range siteProjects {
		c, err := backoffice.Site(stage)
		if err != nil {
			t.Fatalf("%s 的設定解析失敗：%v", stage, err)
		}
		if c.Link.Project != project || c.Link.Port != 9100 || c.Link.BundleFile != "/run/secrets/svc" {
			t.Errorf("%s 的連線設定不對（專案應該是 %s）：%+v", stage, project, c.Link)
		}
		ids := make([]string, 0, len(c.Games))
		for _, g := range c.Games {
			ids = append(ids, g.ID)
			if _, err := os.Stat(filepath.Join("..", "..", "games", g.ID)); err != nil {
				t.Errorf("遊戲 %s 不在 games/ 底下：%v", g.ID, err)
			}
			if !g.Public.AllowDeployedBuild || len(g.Public.AllowedBuilds) != 0 {
				t.Errorf("%s 的 %s 應該用本次部署的版本、不手填清單：%+v", stage, g.ID, g.Public)
			}
			// 老虎機、百家樂的統計只在記憶體裡（裁決 D-2026-12-11-D-02）；搶記憶體落庫
			if want := g.ID != "memory-rush"; g.MemoryStore != want {
				t.Errorf("%s 的 %s 的 memory_store 應該是 %v", stage, g.ID, want)
			}
		}
		if !slices.Equal(ids, []string{"memory-rush", "slots", "baccarat"}) {
			t.Errorf("%s 應該列三款，得到 %v", stage, ids)
		}
	}
	for _, bad := range []string{"", "../next", "staging"} {
		if _, err := backoffice.Site(bad); !errors.Is(err, backoffice.ErrConfig) {
			t.Errorf("環境 %q 沒有站台設定，應該不啟動，得到 %v", bad, err)
		}
	}
}

// isolationRule 是 RULES.md 裡「演練與真人不同房」那一條：同一行要指向一個測試（反引號裡的 TestXxx，
// conformance 會查它存在），而且不是「待建」。
var isolationRow = regexp.MustCompile("演練與真人不同房.*`Test[A-Za-z0-9_]+`")

func hasIsolationRule(rules string) bool {
	for line := range strings.SplitSeq(rules, "\n") {
		if isolationRow.MatchString(line) && !strings.Contains(line, "待建") {
			return true
		}
	}
	return false
}

// 驗收 BR5（裁決 D-2026-12-11-D-01 條件 5）：站台設定裡打開公開開關的遊戲，RULES.md 要有「演練與真人不同房」一條、
// 指向存在的測試（存在與否由 conformance 查）。設定與它部署出去的版本都過了這條必要檢查，才算開放的前提成立（SPEC §11）。
func TestSiteOpenGamesHaveIsolationRule(t *testing.T) {
	if !hasIsolationRule("| 演練與真人不同房：同時排隊永遠不同房 | … | `TestDrillNeverMeetsHumans` |") {
		t.Fatal("判斷式認不出合格的條目")
	}
	for _, bad := range []string{
		"| 演練與真人不同房 | … | 待建 `TestDrillNeverMeetsHumans` |",
		"| 演練與真人不同房 | … | 之後補 |",
		"| 補位 bot | … | `TestFill` |",
	} {
		if hasIsolationRule(bad) {
			t.Errorf("不合格的條目被當成合格：%s", bad)
		}
	}
	for _, stage := range backoffice.SiteStages() {
		c, err := backoffice.Site(stage)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range c.Games {
			if !g.Public.Enabled {
				continue
			}
			raw, err := os.ReadFile(filepath.Join("..", "..", "games", g.ID, "RULES.md"))
			if err != nil {
				t.Fatalf("%s 的 RULES.md 讀不到：%v", g.ID, err)
			}
			if !hasIsolationRule(string(raw)) {
				t.Errorf("站台 %s 打開了 %s 的公開開關，但它的 RULES.md 沒有指向測試的「演練與真人不同房」條目（SPEC §11）", stage, g.ID)
			}
			// 裁決 D-2026-12-11-D-02 條件 1：記憶體儲存的遊戲要在規章寫明
			if g.MemoryStore && !strings.Contains(string(raw), "記憶體儲存") {
				t.Errorf("站台 %s 打開了 %s 的公開開關、設定標記憶體儲存，但它的 RULES.md 沒寫「記憶體儲存」與界線的做法（SPEC §4）", stage, g.ID)
			}
		}
	}
}

// 驗收 BR1：依設定為打開開關的遊戲建立經 svclink 的用戶端：出示 backoffice.<專案>.internal、只認 <遊戲>.<專案>.internal、
// 位子別名依序是 <專案>-<遊戲>-a、-b，營運金鑰讀 MR_OPS_KEY_<遊戲>。開關關閉的遊戲不連；一款都沒打開時不讀憑據。
func TestLinkClientsFromConfig(t *testing.T) {
	ca := svclinktest.NewCA(t)
	key := strings.Repeat("k", opsmetrics.MinKeyBytes)
	f := statsfake.New(&opsv1.DescribeResponse{GameId: "slots", DisplayName: "老虎機", InterfaceVersion: statsapi.InterfaceVersion})
	keys, err := opsmetrics.NewKeys([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	s, err := svclink.NewServer(svclink.ServerConfig{
		Bundle: ca.Bundle(t, "slots.arcade-next.internal", svclink.RoleServer), Addr: netip.MustParseAddrPort("127.0.0.1:0"),
		Edge: netip.MustParsePrefix("127.0.0.0/24"), Caller: "backoffice.arcade-next.internal", Scope: svclink.ScopeBackoffice(),
		Slot: "a", PerSource: 8, Now: svclinktest.Now,
	}, opsmetrics.NewShell(f.Backend(), slog.New(slog.DiscardHandler)).Routes(keys)...)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	ap := netip.MustParseAddrPort(addr.String())

	var asked []string
	env := backoffice.LinkEnv{
		ReadFile: func(p string) ([]byte, error) {
			if p != "/run/secrets/svc" {
				return nil, os.ErrNotExist
			}
			return ca.PEM(t, "backoffice.arcade-next.internal", svclink.RoleClient), nil
		},
		Getenv: func(k string) string {
			if k == "MR_OPS_KEY_SLOTS" {
				return key
			}
			return ""
		},
		Now: svclinktest.Now,
		Resolve: func(_ context.Context, host string, port uint16) ([]netip.AddrPort, error) {
			asked = append(asked, host)
			if port != 9100 {
				t.Errorf("埠應該是設定的 9100，得到 %d", port)
			}
			if host == "arcade-next-slots-a" {
				return []netip.AddrPort{ap}, nil
			}
			return nil, errors.New("查無此名")
		},
	}
	c, err := parse(t, openDeployed, backoffice.StageNext)
	if err != nil {
		t.Fatal(err)
	}
	clients, notAfter, err := backoffice.Clients(c, env)
	if err != nil {
		t.Fatalf("建用戶端失敗：%v", err)
	}
	// 驗收 d-cert-expiry CE2：讀了憑據就回它的到期時刻（葉憑證與 CA 較早的那個），健康回應帶出去
	if want := ca.Bundle(t, "backoffice.arcade-next.internal", svclink.RoleClient).Expiry(); !notAfter.Equal(want) {
		t.Errorf("憑據的到期時刻應該是 %v，得到 %v", want, notAfter)
	}
	if len(clients) != 1 || clients["slots"] == nil {
		t.Fatalf("只有打開開關的老虎機要連，得到 %v", clients)
	}
	desc, err := clients["slots"].Describe(t.Context(), &opsv1.DescribeRequest{InterfaceVersion: statsapi.InterfaceVersion})
	if err != nil || desc.GetDisplayName() != "老虎機" {
		t.Fatalf("經 svclink 呼叫老虎機失敗：%v %v", desc, err)
	}
	if len(asked) == 0 || asked[0] != "arcade-next-slots-a" {
		t.Errorf("先找位子 a 的別名，得到 %v", asked)
	}

	noKey := env
	noKey.Getenv = func(string) string { return "" }
	if _, _, err = backoffice.Clients(c, noKey); !errors.Is(err, backoffice.ErrConfig) {
		t.Errorf("沒有營運金鑰應該不啟動，得到 %v", err)
	}
	wrongID := env
	wrongID.ReadFile = func(string) ([]byte, error) { return ca.PEM(t, "gm.arcade-next.internal", svclink.RoleClient), nil }
	if _, _, err = backoffice.Clients(c, wrongID); err == nil {
		t.Error("憑據的身分不是 backoffice 應該不啟動")
	}
	closed, err := parse(t, "      enabled: false", backoffice.StageNext)
	if err != nil {
		t.Fatal(err)
	}
	noFile := env
	noFile.ReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if cl, na, err := backoffice.Clients(closed, noFile); err != nil || len(cl) != 0 || !na.IsZero() {
		t.Errorf("一款都沒打開時不讀憑據、不連任何遊戲、沒有到期時刻，得到 %v %v %v", cl, na, err)
	}
}

// 驗收 BR13、BR18（ADR-0006、裁決 D-2026-12-15-D-01、D-2026-12-18-D-01）：每個環境的站台設定打開公開開關的遊戲，就是部署的依環境設定
// （deploy/bundle/vars.tsv、secrets.tsv）在那個環境接上統計連線的遊戲：遊戲開了統計監聽（MR_STATS_PORT），營運後台掛了它的營運金鑰。
// 後台只對打開的那幾款讀憑據與營運金鑰；部署多接一款是多開一個沒人問的監聽，少接一款是後台啟動就失敗（找不到金鑰）。
// 部署包只讀那兩張表（部署的 job 沒有 Go，不解析這份 YAML），所以兩邊由這條綁住；統計監聽的埠和站台設定的 link.port 一樣。
func TestSiteStatsLinkMatchesDeploy(t *testing.T) {
	for stage := range siteProjects {
		t.Run(stage, func(t *testing.T) {
			c, err := backoffice.Site(stage)
			if err != nil {
				t.Fatal(err)
			}
			var open, listening, keyed []string
			for _, g := range c.Games {
				if g.Public.Enabled {
					open = append(open, g.ID)
				}
			}
			if len(open) == 0 {
				t.Fatal("站台設定沒有打開任何一款，這條測試的前提不成立")
			}
			for _, f := range tsvRows(t, "vars.tsv") {
				if f[0] != stage || f[2] != "MR_STATS_PORT" {
					continue
				}
				listening = append(listening, f[1])
				if f[3] != strconv.FormatUint(uint64(c.Link.Port), 10) {
					t.Errorf("%s 的統計監聽開在 %s，站台設定的 link.port 是 %d：兩邊要一樣", f[1], f[3], c.Link.Port)
				}
			}
			for _, f := range tsvRows(t, "secrets.tsv") {
				if f[0] == stage && f[1] == "backoffice" && strings.HasPrefix(f[2], "ops_key_") {
					keyed = append(keyed, strings.ReplaceAll(strings.TrimPrefix(f[2], "ops_key_"), "_", "-"))
				}
			}
			for _, s := range [][]string{open, listening, keyed} {
				slices.Sort(s)
			}
			if !slices.Equal(open, listening) || !slices.Equal(open, keyed) {
				t.Errorf("站台設定打開的是 %v；依環境的設定裡開了統計監聽的是 %v、營運後台掛了營運金鑰的是 %v：三邊要一樣", open, listening, keyed)
			}
		})
	}
}

// tsvRows 讀 deploy/bundle/ 底下一張依環境的設定表，跳過說明與空行，每列以 tab 分欄。
func tsvRows(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "bundle", name)) //nolint:gosec // 只讀 repo 裡的兩張表，檔名是測試裡的常數
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			t.Fatalf("%s 的這一列欄位不夠：%q", name, line)
		}
		rows = append(rows, f)
	}
	return rows
}
