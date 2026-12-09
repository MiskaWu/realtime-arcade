package table

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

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
