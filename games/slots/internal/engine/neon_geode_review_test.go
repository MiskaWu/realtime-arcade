package engine_test

import (
	"cmp"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// 驗收 G9：第三款每個版本的雜湊，都寫在最新一份通過的數學複核紀錄裡。
// 資料檔一改，雜湊就變，這裡會失敗，直到新一輪複核記下新的雜湊；不會有沒複核過的版本悄悄上線。
func TestNeonGeodeReviewed(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../docs/math-review/" + geode + "-*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("找不到 %s 的數學複核紀錄：%v", geode, err)
	}
	slices.SortFunc(files, byReviewOrder)
	latest := files[len(files)-1]
	b, err := os.ReadFile(latest) //nolint:gosec // 路徑是 repo 內 Glob 出來的複核紀錄
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if !strings.HasPrefix(doc, "## 數學複核結論：通過\n") {
		t.Fatalf("%s 的第一行不是「## 數學複核結論：通過」", latest)
	}
	for _, v := range loadGeode(t).Versions {
		if h := hex.EncodeToString(v.Hash[:]); !strings.Contains(doc, "`"+h+"`") {
			t.Errorf("版本 %s 的雜湊 %s 不在 %s 裡", v.ID, h, latest)
		}
	}
}

// byReviewOrder 照日期、再照輪次的數值排（第 10 輪排在第 2 輪後面）。
func byReviewOrder(a, b string) int {
	da, ra := reviewRound(a)
	db, rb := reviewRound(b)
	return cmp.Or(strings.Compare(da, db), cmp.Compare(ra, rb))
}

// reviewRound 把複核紀錄的檔名 <款式>-<YYYY-MM-DD>[-r<輪次>].md 拆成日期與輪次；沒寫輪次算 0，和 scripts/check-game-conformance.sh 一樣。
func reviewRound(path string) (string, int) {
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	if i := strings.LastIndex(name, "-r"); i >= 0 {
		if n, err := strconv.Atoi(name[i+2:]); err == nil {
			return name[:i], n
		}
	}
	return name, 0
}

func TestReviewRound(t *testing.T) {
	t.Parallel()
	files := []string{"x/neon-geode-2026-12-15-r10.md", "x/neon-geode-2026-12-16.md", "x/neon-geode-2026-12-15-r2.md", "x/neon-geode-2026-12-15.md"}
	slices.SortFunc(files, byReviewOrder)
	want := []string{"x/neon-geode-2026-12-15.md", "x/neon-geode-2026-12-15-r2.md", "x/neon-geode-2026-12-15-r10.md", "x/neon-geode-2026-12-16.md"}
	if !slices.Equal(files, want) {
		t.Errorf("排序 %v", files)
	}
}
