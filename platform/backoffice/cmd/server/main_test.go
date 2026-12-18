package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/platform/backoffice"
	"github.com/MiskaWu/realtime-arcade/platform/opsmetrics"
	"github.com/MiskaWu/realtime-arcade/platform/svclink"
	"github.com/MiskaWu/realtime-arcade/platform/svclink/svclinktest"
)

// liveStages 是跑正式模式的環境。寫死兩個，不從內嵌的設定檔推：少了哪一份設定，這裡的測試要紅，不是少跑一輪。
var liveStages = []string{backoffice.StageNext, backoffice.StageProd}

// 監聽位址讀 MR_ADDR（部署單元給 0.0.0.0:8080）；沒設時只聽本機，免得本機試跑時對外開埠。
func TestListenAddr(t *testing.T) {
	cases := map[string]string{"0.0.0.0:8080": "0.0.0.0:8080", "": "127.0.0.1:8080"}
	for env, want := range cases {
		got := listenAddr(func(k string) string {
			if k == "MR_ADDR" {
				return env
			}
			return ""
		})
		if got != want {
			t.Errorf("MR_ADDR=%q 時應該聽 %q，得到 %q", env, want, got)
		}
	}
}

// 信任的代理讀 MR_TRUSTED_PROXIES（部署單元給 edge-caddy 的固定位址）；格式不對就不啟動。
func TestTrustedProxies(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "MR_TRUSTED_PROXIES" {
				return v
			}
			return ""
		}
	}
	got, err := trustedProxies(env("172.30.0.2"))
	if err != nil || len(got) != 1 || got[0].String() != "172.30.0.2" {
		t.Fatalf("MR_TRUSTED_PROXIES=172.30.0.2 應該讀到一個位址，得到 %v %v", got, err)
	}
	if got, err := trustedProxies(env("")); err != nil || len(got) != 0 {
		t.Errorf("沒設時是不在代理後面，得到 %v %v", got, err)
	}
	if _, err := trustedProxies(env("edge-caddy")); err == nil {
		t.Error("寫成名稱應該拒收")
	}
}

// 接線（L-604）：組好的服務真的把 MR_TRUSTED_PROXIES 交給限流。從 edge 連進來、帶不同 X-Real-IP 的訪客各自一桶；
// 讀了變數卻沒傳下去時，所有人都算成 edge 一個來源，第二位訪客會跟著拿 429。
func TestAppLimitsPerVisitorBehindEdge(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), hostOf(func(k string) string {
		if k == "MR_TRUSTED_PROXIES" {
			return "172.30.0.2"
		}
		return ""
	}), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hit := func(realIP string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, base, nil)
		req.RemoteAddr = "172.30.0.2:40000"
		req.Header.Set("X-Real-IP", realIP)
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec.Code
	}
	limited := false
	for range 1000 {
		if hit("203.0.113.7") == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("同一位訪客連打 1000 次都沒被限流")
	}
	if c := hit("203.0.113.8"); c == http.StatusTooManyRequests {
		t.Errorf("edge 帶來的另一位訪客要有自己的桶，得到 %d", c)
	}
}

func envOf(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }

// hostOf 是只有環境變數的主機：沒有任何檔案（讀內部連線的憑據會失敗），時鐘是 svclinktest 的固定時刻。
func hostOf(getenv func(string) string) backoffice.LinkEnv {
	return backoffice.LinkEnv{
		Getenv:   getenv,
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
		Now:      svclinktest.Now,
	}
}

// page 刷新一次後取公開頁的內容。
func page(t *testing.T, a app) string {
	t.Helper()
	a.srv.SetView(a.ref.Build(t.Context(), backoffice.RealNow()))
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, base, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("公開頁應該是 200，得到 %d", rec.Code)
	}
	b, _ := io.ReadAll(rec.Result().Body)
	return string(b)
}

// 驗收 BR4、BR18：MR_STAGE 選模式。next 與 prod 各讀內嵌的站台設定、跑正式模式（ADR-0006 決策 5）；示範資料只剩沒設 MR_STAGE
// （本機看畫面）；其他值不啟動。兩個環境都要有合格式的 MR_BUILD_VERSION（裁決 D-2026-12-11-D-01、D-2026-12-18-D-01）。
func TestStageSelectsMode(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(nil)), t.TempDir())
	if err != nil {
		t.Fatalf("沒設 MR_STAGE 應該啟動示範模式：%v", err)
	}
	if body := page(t, a); !strings.Contains(body, backoffice.DemoNotice) {
		t.Error("沒設 MR_STAGE 應該是示範模式，頁面沒有示範標示")
	}
	for _, stage := range []string{"staging", "next "} {
		if _, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(map[string]string{"MR_STAGE": stage, "MR_BUILD_VERSION": "sha-1a2b3c4"})), t.TempDir()); err == nil {
			t.Errorf("MR_STAGE=%q 不是認得的環境，應該不啟動", stage)
		}
	}
	for _, stage := range liveStages {
		for _, v := range []string{"", "dev", "unknown", "v1.0.1"} {
			// 訊息要講是版本的問題：這裡的主機沒有憑據檔，只看「不啟動」的話，版本沒擋下也會因為憑據而失敗
			_, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(map[string]string{"MR_STAGE": stage, "MR_BUILD_VERSION": v})), t.TempDir())
			if !errors.Is(err, backoffice.ErrConfig) || !strings.Contains(err.Error(), "MR_BUILD_VERSION") {
				t.Errorf("%s 的 MR_BUILD_VERSION=%q 應該不啟動，得到 %v", stage, v, err)
			}
		}
	}
}

// 驗收 BR4、BR18：預備站與正式站的正式模式都沒有示範標示；沒有任何數字：沒打開的一款顯示「檢查中」，打開了但連不到的顯示「暫停顯示」；
// 頁面寫明只顯示目前部署版本上的演練（SPEC §11「本次部署的版本」）。
// 驗收 BR13、BR15、BR16、BR18：站台設定打開的每一款，後台都讀部署掛的內部連線憑據與那款的營運金鑰（部署的依環境設定 deploy/bundle/secrets.tsv）；
// 少了任何一樣就不啟動，不會默默少問一款。這裡連不到任何一款（名稱查不到），頁面照舊沒有數字。
// 打開了哪幾款照站台設定（sites/<環境>.yaml）讀，不寫死：多開一款不必改這裡，少給它的金鑰照樣擋。
func TestLiveModeHasNoDemoLabel(t *testing.T) {
	for _, stage := range liveStages {
		t.Run(stage, func(t *testing.T) { liveMode(t, stage) })
	}
}

func liveMode(t *testing.T, stage string) {
	t.Helper()
	site, err := backoffice.Site(stage)
	if err != nil {
		t.Fatal(err)
	}
	host, env, open := liveHost(t, stage, svclinktest.NewCA(t).PEM(t, backofficeID(site), svclink.RoleClient))

	noFile := host
	noFile.ReadFile = hostOf(envOf(env)).ReadFile
	if _, noFileErr := newApp(slog.New(slog.DiscardHandler), noFile, t.TempDir()); noFileErr == nil {
		t.Errorf("打開了 %v 卻沒有內部連線的憑據，應該不啟動", open)
	}
	for _, id := range open { // 每款各少一把：其他款的金鑰都在，只缺這一款的也要擋
		missing := maps.Clone(env)
		delete(missing, backoffice.OpsKeyEnv(id))
		noKey := hostOf(envOf(missing))
		noKey.ReadFile = host.ReadFile
		if _, noKeyErr := newApp(slog.New(slog.DiscardHandler), noKey, t.TempDir()); !errors.Is(noKeyErr, backoffice.ErrConfig) {
			t.Errorf("打開了 %s 卻沒有它的營運金鑰（%s），應該不啟動，得到 %v", id, backoffice.OpsKeyEnv(id), noKeyErr)
		}
	}

	a, err := newApp(slog.New(slog.DiscardHandler), host, t.TempDir())
	if err != nil {
		t.Fatalf("%s 應該啟動：%v", stage, err)
	}
	body := page(t, a)
	for _, s := range []string{backoffice.DemoNotice, "示範", "契約替身"} {
		if strings.Contains(body, s) {
			t.Errorf("正式模式不應該出現 %q", s)
		}
	}
	for _, s := range []string{"搶記憶體", "老虎機", "百家樂", "目前部署版本（sha-1a2b3c4）", "目前沒有公開中的遊戲。"} {
		if !strings.Contains(body, s) {
			t.Errorf("頁面應該有 %q", s)
		}
	}
	// 每一款的膠囊照設定：沒打開的是「檢查中」；打開了但這裡連不到的是「暫停顯示」（不顯示錯的數字，也不假裝還沒開）。
	// 逐款比對那一款自己的區塊，不數全頁出現幾次（比較表也有「檢查中」，數全頁時少一款也看不出來）。
	for _, g := range site.Games {
		want := "檢查中"
		if g.Public.Enabled {
			want = "暫停顯示"
		}
		if got := chipOf(body, g.ID); got != want {
			t.Errorf("%s 的狀態膠囊應該是「%s」，得到「%s」", g.ID, want, got)
		}
	}
}

// backofficeID 是那個環境的營運後台在內部連線上的身分（backoffice.<專案>.internal）。
func backofficeID(site *backoffice.Config) svclink.Identity {
	return svclink.Identity("backoffice." + site.Link.Project + ".internal")
}

// liveHost 是跑正式模式的主機：那個環境的站台設定（sites/<環境>.yaml）打開的每一款都給營運金鑰，部署掛的憑據檔內容是 bundle，
// 名稱一律查不到（連不到任何一款）。回傳主機、它的環境變數與打開了哪幾款；一款都沒打開時這些測試的前提不成立。
func liveHost(t *testing.T, stage string, bundle []byte) (backoffice.LinkEnv, map[string]string, []string) {
	t.Helper()
	site, err := backoffice.Site(stage)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("k", opsmetrics.MinKeyBytes)
	env := map[string]string{"MR_STAGE": stage, "MR_BUILD_VERSION": "sha-1a2b3c4"}
	var open []string
	for _, g := range site.Games {
		if g.Public.Enabled {
			env[backoffice.OpsKeyEnv(g.ID)] = key
			open = append(open, g.ID)
		}
	}
	if len(open) == 0 {
		t.Fatalf("%s 的站台設定沒有打開任何一款，這條測試的前提不成立", stage)
	}
	host := hostOf(envOf(env))
	host.ReadFile = func(p string) ([]byte, error) {
		if p != "/run/secrets/svc" {
			return nil, os.ErrNotExist
		}
		return bundle, nil
	}
	host.Resolve = func(context.Context, string, uint16) ([]netip.AddrPort, error) {
		return nil, errors.New("查無此名")
	}
	return host, env, open
}

// health 打一次健康路徑，回傳狀態碼與到期日標頭的每一個值。
func health(t *testing.T, a app, p string) (int, []string) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
	return rec.Code, rec.Result().Header.Values(backoffice.HeaderLinkNotAfter)
}

// 驗收 d-cert-expiry CE2：預備站與正式站載入了部署掛的憑據，健康回應帶它的到期日（葉憑證與 CA 較早的那個，UTC 的日期），
// 經 edge 剝掉前綴的根路徑與直接連服務的路徑都有。排程從公開網址讀這個日期，剩 14 天以內就開 issue。
func TestLiveModeHealthCarriesLinkNotAfter(t *testing.T) {
	for _, stage := range liveStages {
		t.Run(stage, func(t *testing.T) {
			site, err := backoffice.Site(stage)
			if err != nil {
				t.Fatal(err)
			}
			pem := svclinktest.NewCA(t).PEM(t, backofficeID(site), svclink.RoleClient)
			b, err := svclink.LoadBundle(pem, backofficeID(site), svclink.RoleClient, svclinktest.Now())
			if err != nil {
				t.Fatal(err)
			}
			want := b.Expiry().UTC().Format(time.DateOnly)
			host, _, _ := liveHost(t, stage, pem)
			a, err := newApp(slog.New(slog.DiscardHandler), host, t.TempDir())
			if err != nil {
				t.Fatalf("%s 應該啟動：%v", stage, err)
			}
			for _, p := range []string{"/healthz", "/readyz", base + "healthz"} {
				if code, got := health(t, a, p); code != http.StatusOK || len(got) != 1 || got[0] != want {
					t.Errorf("%s 應該 200 且帶到期日 %s，得 %d %q", p, want, code, got)
				}
			}
		})
	}
}

// 驗收 d-cert-expiry CE2：示範模式（沒設 MR_STAGE，本機看畫面）不讀憑據，健康回應沒有到期日。
// 排程那邊把沒有到期日算成「讀不到」，會開 issue，不會當成沒事。
func TestDemoModeHealthHasNoLinkNotAfter(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), hostOf(envOf(nil)), t.TempDir())
	if err != nil {
		t.Fatalf("沒設 MR_STAGE 應該啟動示範模式：%v", err)
	}
	if code, got := health(t, a, "/healthz"); code != http.StatusOK || got != nil {
		t.Errorf("示範模式的健康回應應該 200、沒有到期日，得 %d %q", code, got)
	}
}

// chipOf 取頁面上某一款區塊（<section class="game" aria-labelledby="g-<代號>">）的狀態膠囊文字；找不到是空字串。
func chipOf(body, id string) string {
	re := regexp.MustCompile(`(?s)<section class="game" aria-labelledby="g-` + regexp.QuoteMeta(id) + `">.*?<span class="chip[^"]*">([^<]*)</span>`)
	if m := re.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}
