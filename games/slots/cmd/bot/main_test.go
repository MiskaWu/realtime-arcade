package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/botclient"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/opsstats"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// drillScript 是部署後的演練腳本。下面的測試從腳本裡讀它實際帶給 bot 的參數與預設的量，不另抄一份：腳本改了而這支 bot 跟不上時在這裡就紅。
const drillScript = "../../../../deploy/smoke/drill.sh"

// scriptDrillID 是測試替腳本填的演練編號，格式和 workflow 給的相同（ci-<run>-<第幾次>）。
const scriptDrillID = "ci-12-1"

// script 是腳本呼叫 bot 的那一行（照 shell 的空白切開、值還是變數）與三個預設值。
type script struct {
	words               []string
	rounds, bots, limit int // 幾輪、每輪幾個 bot、每個 bot 的期限（秒）
}

func readScript(t *testing.T) script {
	t.Helper()
	b, err := os.ReadFile(drillScript)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	m := regexp.MustCompile(`(?s)"\$bot" (play .*?) >"\$log"`).FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("%s 裡找不到呼叫 bot 的那一行", drillScript)
	}
	def := func(name string) int {
		d := regexp.MustCompile(regexp.QuoteMeta(name) + `:-(\d+)\}`).FindStringSubmatch(src)
		if d == nil {
			t.Fatalf("%s 裡找不到 %s 的預設值", drillScript, name)
		}
		n, err := strconv.Atoi(d[1])
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	return script{
		words:  strings.Fields(strings.ReplaceAll(m[1], "\\\n", " ")),
		rounds: def("DRILL_ROUNDS"), bots: def("DRILL_BOTS"), limit: def("DRILL_TIMEOUT"),
	}
}

// args 把腳本裡的變數換成值，得到腳本真正會帶的參數（含最前面的 play）。腳本多用一個這裡不認得的變數就失敗。
func (s script) args(t *testing.T, base, cohort string) []string {
	t.Helper()
	values := strings.NewReplacer(`"https://$domain/$g"`, base, `"$bots"`, strconv.Itoa(s.bots), `"${limit}s"`, strconv.Itoa(s.limit)+"s",
		`"$drill"`, scriptDrillID, `"$cohort"`, cohort)
	out := make([]string, 0, len(s.words))
	for _, w := range s.words {
		v := values.Replace(w)
		if strings.Contains(v, "$") {
			t.Fatalf("%s 呼叫 bot 時用了這個測試不認得的變數：%s", drillScript, w)
		}
		out = append(out, v)
	}
	return out
}

// 驗收 c-slots-drill-bot DB1：腳本對每一款的 bot 帶同一組參數，老虎機的 bot 全部收得下，意思也對。
func TestPlayTakesTheDrillScriptFlags(t *testing.T) {
	t.Setenv("MR_DRILL_KEY", "k-drill")
	s := readScript(t)
	args := s.args(t, "https://arcade.example/slots", "b")
	if args[0] != "play" {
		t.Fatalf("腳本呼叫的是 %q", args[0])
	}
	o, err := parsePlay(args[1:])
	if err != nil {
		t.Fatalf("腳本帶的參數 %v：%v", args, err)
	}
	want := botclient.Drill{Key: "k-drill", ID: scriptDrillID, Cohort: "b"}
	if o.base != "https://arcade.example/slots" || o.count != s.bots || o.limit != time.Duration(s.limit)*time.Second || o.drill == nil || *o.drill != want {
		t.Errorf("讀到的設定不對：%+v", o)
	}
}

// 驗收 c-slots-drill-bot DB1：伺服器一直不回時，每個 bot 到期限就放棄，不會一路卡到 workflow 的工作上限。
func TestPlayTimeout(t *testing.T) {
	// 永遠不回，等 bot 自己放棄；測試結束時先放行、再關伺服器，Close 才不會等它。
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	t.Setenv("MR_DRILL_KEY", "k-drill")
	args := []string{"--base", srv.URL, "--count", "2", "--name", "drill", "--timeout", "200ms", "--drill-id", "ci-1-1", "--cohort", "a"}
	done := make(chan error, 1)
	go func() { done <- play(context.Background(), slog.New(slog.DiscardHandler), args) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("伺服器不回時應該到期限就回報逾時，得到 %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("期限 200ms，10 秒了 play 還沒回來：--timeout 沒有作用")
	}
}

// 不合用的參數直接拒絕：0 或負的期限等於沒有期限，0 個 bot 或負的局數會什麼都沒玩卻回報成功。
func TestPlayRejectsBadFlags(t *testing.T) {
	t.Setenv("MR_DRILL_KEY", "k-drill")
	for _, c := range []struct {
		args []string
		want error
	}{
		{[]string{"--timeout", "0s"}, errUsage},
		{[]string{"--timeout", "-1s"}, errUsage},
		{[]string{"--count", "0"}, errUsage},
		{[]string{"--rounds", "-1"}, errUsage},
		{[]string{"--drill-id", "d1"}, errDrill},
		{[]string{"--cohort", "a"}, errDrill},
	} {
		if _, err := parsePlay(c.args); !errors.Is(err, c.want) {
			t.Errorf("%v：要 %v，得 %v", c.args, c.want, err)
		}
	}
	t.Setenv("MR_DRILL_KEY", "")
	if _, err := parsePlay([]string{"--drill-id", "d1", "--cohort", "a"}); !errors.Is(err, errDrill) {
		t.Errorf("沒有演練憑證：要 %v，得 %v", errDrill, err)
	}
}

// 驗收 c-slots-drill-bot DB2：演練登入沒指定款式時每一款都玩（營運後台一款一列，少一款就有一列是空的）；訪客照舊只玩預設款式一局（部署後檢查 L6）。
func TestDrillPlaysEveryTitle(t *testing.T) {
	t.Setenv("MR_DRILL_KEY", "k-drill")
	dirs, err := titles.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	all := make([]string, 0, len(dirs))
	for _, d := range dirs {
		all = append(all, d.Name())
	}
	if len(all) < 5 {
		t.Fatalf("款式目錄只有 %v", all)
	}
	for _, c := range []struct {
		name   string
		args   []string
		want   []string
		rounds int
	}{
		{"演練", []string{"--drill-id", "d1", "--cohort", "a"}, all, drillRounds},
		{"演練指定一款", []string{"--drill-id", "d1", "--cohort", "a", "--title", "neon-hive", "--rounds", "3"}, []string{"neon-hive"}, 3},
		{"訪客", nil, []string{titles.Default}, 1},
		{"訪客指定一款", []string{"--title", "neon-geode", "--rounds", "50"}, []string{"neon-geode"}, 50},
	} {
		o, err := parsePlay(c.args)
		if err != nil {
			t.Fatalf("%s：%v", c.name, err)
		}
		got := make([]string, 0, len(o.legs))
		for _, l := range o.legs {
			got = append(got, l.title)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || o.rounds != c.rounds {
			t.Errorf("%s：玩 %v 各 %d 局，要 %v 各 %d 局", c.name, got, o.rounds, c.want, c.rounds)
		}
	}
}

// 驗收 c-slots-drill-bot DB3、DB6：照腳本的預設量，演練塞得進部署後的那一步，也不會用掉統計紀錄的空間。
//   - 每個 bot 刻意等的時間不超過期限的四分之一，其餘留給網路來回；全部幾輪合計不超過 2 分鐘（那一步的工作上限是 20 分鐘，另兩款約 12 分鐘）。
//   - 一局最多三筆紀錄（結算、押注、派彩）。統計紀錄滿了會丟掉最舊的，完整界線跟著歸零、公開頁就沒有數字，所以一次部署的演練不超過上限的二十分之一。
func TestDrillFitsItsBudgets(t *testing.T) {
	t.Setenv("MR_DRILL_KEY", "k-drill")
	s := readScript(t)
	o, err := parsePlay(s.args(t, "https://arcade.example/slots", "a")[1:])
	if err != nil {
		t.Fatal(err)
	}
	wait := time.Duration(len(o.legs)*max(0, o.rounds-botclient.BurstRounds)) * botclient.SpinGap
	if wait > o.limit/4 || time.Duration(s.rounds)*wait > 2*time.Minute {
		t.Errorf("每個 bot 等 %v（期限 %v），%d 輪合計 %v", wait, o.limit, s.rounds, time.Duration(s.rounds)*wait)
	}
	const recordsPerRound = 3
	if n := s.rounds * s.bots * len(o.legs) * o.rounds * recordsPerRound; n > opsstats.DefaultLimit/20 {
		t.Errorf("一次部署的演練最多 %d 筆統計紀錄，超過上限 %d 的二十分之一", n, opsstats.DefaultLimit)
	}
}
