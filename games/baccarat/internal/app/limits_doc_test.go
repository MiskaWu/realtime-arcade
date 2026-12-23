package app

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/config"
)

// 連線數與訪客登入的上限和規格逐列一致（#114 的 P-05）：protocol.md §5.3 這幾列的數字，等於正式環境用的設定預設與
// 訪客限流表的大小。其餘的列由 table 的 TestLimitsMatchProtocolDoc 對照；那一條也會擋「這幾列不見了」。
func TestSourceLimitsMatchProtocolDoc(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(func(k string) (string, bool) { return "1", k == "MR_TEST_MODE" })
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Conn
	want := map[string][]int64{
		"每個來源的同時連線":    {int64(c.PerSource)},
		"有完成握手的連線的來源數": {int64(c.MaxSources), int64(c.BlockSources)},
		"還沒完成握手的連線":    {int64(c.Pending), int64(c.BlockPending)},
		"訪客登入":         {int64(cfg.GuestPerMin), guestSources},
	}
	b, err := os.ReadFile("../../docs/spec/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	start := strings.Index(doc, "\n### 5.3 上限\n")
	if start < 0 {
		t.Fatal("protocol.md 找不到 §5.3")
	}
	doc = doc[start+1:]
	if end := strings.Index(doc, "\n## "); end >= 0 {
		doc = doc[:end]
	}
	row := regexp.MustCompile(`(?m)^\| ([^|]+) \| ([^|]+) \| [^|]+ \|$`)
	refs := regexp.MustCompile("\\[[^\\]]*\\]\\([^)]*\\)|`[^`]*`|§\\d+(\\.\\d+)*")
	num := regexp.MustCompile(`\d[\d,]*`)
	seen := map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(doc, -1) {
		item := strings.TrimSpace(m[1])
		w, ok := want[item]
		if !ok {
			continue
		}
		seen[item] = true
		found := num.FindAllString(refs.ReplaceAllString(m[2], " "), -1)
		got := make([]int64, 0, len(found))
		for _, s := range found {
			v, err := strconv.ParseInt(strings.ReplaceAll(s, ",", ""), 10, 64)
			if err != nil {
				t.Fatalf("§5.3「%s」的上限 %q：%v", item, m[2], err)
			}
			got = append(got, v)
		}
		if !slices.Equal(got, w) {
			t.Errorf("protocol.md §5.3「%s」是 %v，程式是 %v", item, got, w)
		}
	}
	for item := range want {
		if !seen[item] {
			t.Errorf("protocol.md §5.3 沒有「%s」這一列", item)
		}
	}
}
