package table

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 憲法第 5 條「規則數值與規格一致」：table.md §3 每一個參數的值，都等於程式的常數（值那一格依序出現的數字逐一比對）。
// 規格新增或改了參數，這裡就紅：要對上程式的常數，或寫進 absent 說明第一版為什麼沒有。
func TestParamsMatchTableSpec(t *testing.T) {
	t.Parallel()
	sec := section(t, readDoc(t, "../../docs/spec/table.md"), "## 3. 時間與容量參數")
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	want := map[string][]int64{
		"BET_WINDOW":        {ms(BetWindow)},
		"DEAL_FIRST_FOUR":   {4, ms(DealFirstFour)},
		"DEAL_THIRD_CARD":   {ms(DealThirdCard)},
		"DEAL_PAUSE":        {ms(DealPause)},
		"RESULT_HOLD":       {ms(ResultHold)},
		"CLOSE_RETRY":       {ms(closeRetryFirst), ms(closeRetryCap)},
		"TABLE_SEATS":       {Seats},
		"SEATS_PER_BLOCK":   {SeatsPerBlock},
		"INPUT_QUEUE":       {inputQueue},
		"BET_IDS_PER_ROUND": {BetIDsPerRound},
		"DEDUPE_ROUNDS":     {dedupeRounds},
	}
	// 伺服器第一版沒有對應常數的參數；換成落庫的帳本與局紀錄時移到上面（core.go 開頭的說明）。
	absent := map[string]string{
		"LAST_CALL":            "只影響畫面：前端的 LAST_CALL_MS",
		"DEBIT_BUDGET":         "記憶體帳本同步扣款，截止時沒有處理中的扣款，不必等",
		"MAX_PENDING_DEBITS":   "同上，處理中的扣款恆為 0",
		"SETTLE_ALERT":         "記憶體帳本同步結算，收尾不會等帳本",
		"FAULT_RETRY":          "開新局只產生種子，不寫局紀錄，不會失敗",
		"RECORD_WRITE_TIMEOUT": "第一版沒有落庫的局紀錄",
	}
	row := regexp.MustCompile("(?m)^\\| `([A-Z_]+)` \\| ([^|]+) \\|")
	num := regexp.MustCompile(`\d[\d,]*`)
	seen := map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(sec, -1) {
		name := m[1]
		seen[name] = true
		nums := num.FindAllString(m[2], -1)
		got := make([]int64, 0, len(nums))
		for _, s := range nums {
			v, err := strconv.ParseInt(strings.ReplaceAll(s, ",", ""), 10, 64)
			if err != nil {
				t.Fatalf("%s 的值 %q：%v", name, m[2], err)
			}
			got = append(got, v)
		}
		w, ok := want[name]
		switch {
		case ok && !slices.Equal(got, w):
			t.Errorf("table.md §3 的 %s 是 %q（%v），程式是 %v", name, strings.TrimSpace(m[2]), got, w)
		case !ok && absent[name] == "":
			t.Errorf("table.md §3 有 %s，程式沒有對應：對上常數，或寫進 absent 並說明", name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("table.md §3 沒有 %s 這一列", name)
		}
	}
	for name := range absent {
		if !seen[name] {
			t.Errorf("absent 的 %s 已經不在 table.md §3：刪掉它", name)
		}
	}
	// 發牌時間（§3 表下的算式）：4 張 3.3 秒、5 張 4.3 秒、6 張 5.3 秒。
	for cards, want := range map[int]time.Duration{4: 3300 * time.Millisecond, 5: 4300 * time.Millisecond, 6: 5300 * time.Millisecond} {
		if got := 4*DealFirstFour + time.Duration(cards-4)*DealThirdCard + DealPause; got != want {
			t.Errorf("%d 張的發牌時間 %v，應為 %v", cards, got, want)
		}
	}
	if historyLen != 60 { // game-rules §8：路單最近 60 局
		t.Errorf("路單長度 %d，應為 60", historyLen)
	}
}
