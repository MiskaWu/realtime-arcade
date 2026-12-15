package app

import (
	"bufio"
	"bytes"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/settle"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
)

// maxWinLineBets 讀一款已提交的數學報告的每局最大贏分，回傳各版本裡最大的（以線注為單位）。
// 沒有特色局的款式是「最大贏分」那一列；有特色局（例如鎖定重轉、收集條）的款式是「最大整局贏分」那一列（含追加贏分或滿格付出的上限，
// mathreport 的 MaxWin），不是只算基本局的「最大基本局贏分」。格式是「72,900 線注 = 2916.0 總押注」，後面可能接「；1 個組合」；
// 讀不到就讓測試紅（新款的報告格式變了要跟著改）。
func maxWinLineBets(t *testing.T, id string) int64 {
	t.Helper()
	b, err := fs.ReadFile(titles.Reports, id+"/math-report.md")
	if err != nil {
		t.Fatalf("%s 的數學報告：%v", id, err)
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		cells := strings.Split(strings.Trim(sc.Text(), "| "), "|")
		if head := strings.TrimSpace(cells[0]); len(cells) < 2 || (head != "最大贏分" && head != "最大整局贏分") {
			continue
		}
		var most int64
		for _, cell := range cells[1:] {
			n, _, ok := strings.Cut(strings.TrimSpace(cell), " 線注")
			v, err := strconv.ParseInt(strings.ReplaceAll(n, ",", ""), 10, 64)
			if !ok || err != nil || v <= 0 {
				t.Fatalf("%s 的最大贏分讀不懂：%q", id, cell)
			}
			most = max(most, v)
		}
		return most
	}
	t.Fatalf("%s 的數學報告沒有「最大贏分」或「最大整局贏分」那一列", id)
	return 0
}

// 驗收 c-slots-gm-link G9（game-rules §6「GM 調整」）：GM 調整只能補到 MaxAdjustedBalance（10^12），
// 之後靠贏要多久才到得了前端能精確表示的 2^53−1？最壞情況：每一局都是這一款的最大贏分、押最大線注，
// 每條連線每秒最多 10 則訊息（一則最多一局），每（玩家、款式）同時一條連線。每一款都要十年以上；
// 新款的最大贏分或線注大到不夠時這裡紅，要先改上限或論證。
func TestAdjustCapLeavesRoomForWins(t *testing.T) {
	t.Parallel()
	reg, err := engine.NewRegistry(mechset.All()...)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := engine.LoadAll(titles.FS, reg)
	if err != nil {
		t.Fatal(err)
	}
	const (
		maxSafe        = 1<<53 - 1
		secondsPerYear = 31_557_600 // 365.25 天
		years          = 10
	)
	room := int64(maxSafe - settle.MaxAdjustedBalance)
	for _, ti := range cat.Titles() {
		perSpin := maxWinLineBets(t, ti.Model.ID) * slices.Max(ti.LineBets)
		perYear := perSpin * wsconn.RatePerSecond * secondsPerYear
		if room/perYear < years {
			t.Errorf("%s：每局最多贏 %d，每年最多 %d，從上限到 2^53−1 只要 %d 年（要至少 %d 年）",
				ti.Model.ID, perSpin, perYear, room/perYear, years)
		}
	}
}
