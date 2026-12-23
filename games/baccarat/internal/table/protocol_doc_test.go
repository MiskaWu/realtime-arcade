package table

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	pb "github.com/MiskaWu/realtime-arcade/gen/go/baccarat/v1"
)

const (
	protocolDoc = "../../docs/spec/protocol.md"
	protoDir    = "../../../../proto/baccarat/v1"
)

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // 只讀 repo 內的規格與 proto 檔，路徑是常數或從 proto 目錄列出來的
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// section 取出從 heading 那一行到下一個同級或更高的標題之前的內容。
func section(t *testing.T, doc, heading string) string {
	t.Helper()
	start := strings.Index(doc, "\n"+heading+"\n")
	if start < 0 {
		t.Fatalf("protocol.md 找不到 %q", heading)
	}
	rest := doc[start+len(heading)+2:]
	level := strings.SplitN(heading, " ", 2)[0]
	for i := 0; i < len(rest); {
		j := strings.IndexByte(rest[i:], '\n')
		if j < 0 {
			break
		}
		line := rest[i : i+j]
		if strings.HasPrefix(line, "#") && len(strings.SplitN(line, " ", 2)[0]) <= len(level) {
			return rest[:i]
		}
		i += j + 1
	}
	return rest
}

type closeRow struct {
	status websocket.StatusCode
	code   string // 錯誤碼名稱；不送 Error 時為空
	flush  bool
}

// protocol.md §6.2 的關線碼表和伺服器的 closes 逐列一致：兩邊都不能多、不能少（lessons L-802）。
// 每一種關線原因都在表裡，呼叫端只能說原因，不能自己配錯誤碼與關線碼。
func TestCloseTableMatchesProtocolDoc(t *testing.T) {
	rows := regexp.MustCompile("(?m)^\\| (\\d{4}) \\| (`ERROR_CODE_\\w+`|—) \\| (是|否) \\|")
	matches := rows.FindAllStringSubmatch(section(t, readDoc(t, protocolDoc), "### 6.2 關線碼"), -1)
	doc := make([]closeRow, 0, len(matches))
	for _, m := range matches {
		s, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		doc = append(doc, closeRow{status: websocket.StatusCode(s), code: strings.Trim(m[2], "`—"), flush: m[3] == "是"})
	}
	if len(doc) == 0 {
		t.Fatal("protocol.md §6.2 的關線碼表一列都沒讀到：表格格式變了？")
	}
	var code []closeRow
	for why := closeLeft; why <= closeReplaced; why++ {
		spec, ok := closes[why]
		if !ok {
			t.Errorf("關線原因 %d 不在 closes 裡", why)
			continue
		}
		name := ""
		if spec.code != pb.ErrorCode_ERROR_CODE_UNSPECIFIED {
			name = spec.code.String()
		}
		code = append(code, closeRow{status: spec.status, code: name, flush: spec.flush})
	}
	if len(closes) != len(code) {
		t.Errorf("closes 有 %d 種原因，常數只有 %d 種", len(closes), len(code))
	}
	cmp := func(a, b closeRow) int {
		if a.status != b.status {
			return int(a.status) - int(b.status)
		}
		return strings.Compare(a.code, b.code)
	}
	slices.SortFunc(doc, cmp)
	slices.SortFunc(code, cmp)
	if !slices.Equal(doc, code) {
		t.Errorf("protocol.md §6.2 和 closes 不一致\n文件：%v\n程式：%v", doc, code)
	}
}

// proto 檔裡每一則訊息、每一個錯誤碼都在 protocol.md 出現（以反引號標出）：新增訊息或錯誤碼時，規格要一起寫。
func TestProtocolDocCoversProto(t *testing.T) {
	doc := readDoc(t, protocolDoc)
	files, err := filepath.Glob(filepath.Join(protoDir, "*.proto"))
	if err != nil || len(files) == 0 {
		t.Fatalf("找不到 proto 檔：%v", err)
	}
	names := regexp.MustCompile(`(?m)^message (\w+)`)
	var missing []string
	for _, f := range files {
		for _, m := range names.FindAllStringSubmatch(readDoc(t, f), -1) {
			if !strings.Contains(doc, "`"+m[1]+"`") && !strings.Contains(doc, "`"+m[1]+"{") {
				missing = append(missing, m[1])
			}
		}
	}
	for v := range pb.ErrorCode_name {
		name := pb.ErrorCode(v).String()
		if v != 0 && !strings.Contains(doc, "`"+name+"`") {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		t.Errorf("protocol.md 沒寫到：%v", missing)
	}
}

// limitCells 取出 protocol.md §5.3 上限表每一列「上限」那一格依序出現的數字，以「項目」那一格為鍵。
// 連結、反引號裡的名字、章節編號（§5、§5 檢查 3）不算：那些是出處，不是上限。
func limitCells(t *testing.T, doc string) map[string][]int64 {
	t.Helper()
	row := regexp.MustCompile(`(?m)^\| ([^|]+) \| ([^|]+) \| [^|]+ \|$`)
	refs := regexp.MustCompile("\\[[^\\]]*\\]\\([^)]*\\)|`[^`]*`|§\\d+(\\.\\d+)*( 檢查 \\d+)?")
	num := regexp.MustCompile(`\d[\d,]*`)
	out := map[string][]int64{}
	for _, m := range row.FindAllStringSubmatch(section(t, doc, "### 5.3 上限"), -1) {
		item := strings.TrimSpace(m[1])
		if item == "項目" || strings.Trim(item, "-") == "" {
			continue
		}
		found := num.FindAllString(refs.ReplaceAllString(m[2], " "), -1)
		nums := make([]int64, 0, len(found))
		for _, s := range found {
			v, err := strconv.ParseInt(strings.ReplaceAll(s, ",", ""), 10, 64)
			if err != nil {
				t.Fatalf("§5.3「%s」的上限 %q：%v", item, m[2], err)
			}
			nums = append(nums, v)
		}
		out[item] = nums
	}
	if len(out) == 0 {
		t.Fatal("protocol.md §5.3 的上限表一列都沒讀到：表格格式變了？")
	}
	return out
}

// 防灌的上限和規格逐列一致（#114 的 P-05，比照上面關線碼表的做法）：protocol.md §5.3 每一列的數字，等於牌桌與連線這一層的常數。
// 規格改了數字或程式改了常數，這裡就紅；規格新增一列，要對上常數，或寫進 elsewhere 指出在哪一包對照。
func TestLimitsMatchProtocolDoc(t *testing.T) {
	t.Parallel()
	sec := func(d time.Duration) int64 { return int64(d / time.Second) }
	want := map[string][]int64{
		"單則訊息大小":      {readLimit},
		"握手":          {sec(helloTimeout)},
		"每位玩家的上行訊息速率": {ratePerSecond, rateBurst},
		"每條連線的送出佇列":   {outQueueCap},
		"單則送出的寫出期限":   {sec(writeTimeout)},
		"閒置":          {sec(idleTimeout)},
		"座位":          {Seats},
		"同一區塊在同一張真人桌的座位": {SeatsPerBlock},
		"`bet_id`": {betIDLen, BetIDsPerRound, Seats * BetIDsPerRound},
	}
	// 數值不在這一包的列：在哪裡和規格對照。
	elsewhere := map[string]string{
		"每個來源的同時連線":    "設定的預設（app 的 TestSourceLimitsMatchProtocolDoc）",
		"有完成握手的連線的來源數": "同上",
		"還沒完成握手的連線":    "同上",
		"訪客登入":         "設定的預設與 app 的 guestSources（同上）",
	}
	doc := readDoc(t, protocolDoc)
	got := limitCells(t, doc)
	for item, nums := range got {
		w, ok := want[item]
		switch {
		case ok && !slices.Equal(nums, w):
			t.Errorf("protocol.md §5.3「%s」是 %v，程式是 %v", item, nums, w)
		case !ok && elsewhere[item] == "":
			t.Errorf("protocol.md §5.3 有「%s」，沒有對照：對上常數，或寫進 elsewhere", item)
		}
	}
	for item := range want {
		if _, ok := got[item]; !ok {
			t.Errorf("protocol.md §5.3 沒有「%s」這一列", item)
		}
	}
	for item := range elsewhere {
		if _, ok := got[item]; !ok {
			t.Errorf("elsewhere 的「%s」已經不在 protocol.md §5.3：刪掉它", item)
		}
	}
	// §6.2 關線碼表寫的秒數也是同一組常數。
	closeTable := section(t, doc, "### 6.2 關線碼")
	for _, s := range []string{
		fmt.Sprintf("閒置：伺服器 %d 秒沒收到任何訊息", sec(idleTimeout)),
		fmt.Sprintf("連上之後 %d 秒內沒收到 `Hello`", sec(helloTimeout)),
	} {
		if !strings.Contains(closeTable, s) {
			t.Errorf("protocol.md §6.2 找不到「%s」", s)
		}
	}
}
