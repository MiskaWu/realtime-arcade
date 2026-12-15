package svclink

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 測試裡建呼叫端時，等待上限（ClientConfig.Timeout）只能不寫（預設 10 秒），或寫成整秒的常數（time.Second、N * time.Second）。
//
// 理由（lessons L-1312）：拿短的等待上限做出「可能已送到」時，同一個上限也要涵蓋撥號與握手（讀取有多個位址時還要平分），
// 負載高時握手先用完，結果變成「沒送到」或換到別的位子，測試偶發紅。要「可能已送到」，讓處理程式收到請求後由測試取消請求
// （事件決定），不要等逾時；要測等待上限本身，用整秒，留給握手的餘裕比負載造成的延遲大一個數量級。

// timeoutViolations 列出一個檔裡 ClientConfig 字面值的 Timeout 不是整秒常數的地方。found 是看到幾個 ClientConfig 字面值。
func timeoutViolations(fset *token.FileSet, f *ast.File) (bad []string, found int) {
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || !isClientConfig(lit.Type) {
			return true
		}
		found++
		for _, el := range lit.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Timeout" && !wholeSeconds(kv.Value) {
				bad = append(bad, fset.Position(kv.Pos()).String())
			}
		}
		return true
	})
	return bad, found
}

func isClientConfig(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name == "ClientConfig"
	case *ast.SelectorExpr:
		x, ok := t.X.(*ast.Ident)
		return ok && x.Name == "svclink" && t.Sel.Name == "ClientConfig"
	}
	return false
}

// wholeSeconds：time.Second／Minute／Hour，或正整數乘上它們。變數、除法、毫秒都不算。
func wholeSeconds(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return wholeSeconds(v.X)
	case *ast.SelectorExpr:
		x, ok := v.X.(*ast.Ident)
		return ok && x.Name == "time" && (v.Sel.Name == "Second" || v.Sel.Name == "Minute" || v.Sel.Name == "Hour")
	case *ast.BinaryExpr:
		if v.Op != token.MUL {
			return false
		}
		return (positiveInt(v.X) && wholeSeconds(v.Y)) || (wholeSeconds(v.X) && positiveInt(v.Y))
	}
	return false
}

func positiveInt(e ast.Expr) bool {
	b, ok := e.(*ast.BasicLit)
	return ok && b.Kind == token.INT && strings.TrimLeft(b.Value, "0_") != ""
}

func TestTimeoutViolationsCases(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{ // 原始碼 → 要不要被抓
		`svclink.ClientConfig{Timeout: 300 * time.Millisecond}`: true,
		`ClientConfig{Timeout: timeout}`:                        true,
		`ClientConfig{Timeout: time.Second / 2}`:                true,
		`ClientConfig{Timeout: 0 * time.Second}`:                true,
		`ClientConfig{Server: "x", Timeout: 2 * time.Second}`:   false,
		`svclink.ClientConfig{Timeout: time.Minute}`:            false,
		`ClientConfig{Timeout: (3 * time.Second)}`:              false,
		`ClientConfig{}`: false,
		`http.Client{Timeout: 300 * time.Millisecond}`: false, // 不是 svclink 的呼叫端
	}
	for src, want := range cases {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x_test.go", "package x\nvar _ = "+src+"\n", 0)
		if err != nil {
			t.Fatalf("%s：%v", src, err)
		}
		bad, found := timeoutViolations(fset, f)
		if got := len(bad) > 0; got != want {
			t.Errorf("%s：抓到 %v，要 %v（看到 %d 個 ClientConfig）", src, got, want, found)
		}
	}
}

// 掃整個 repo 的測試檔。
func TestTestsUseWholeSecondTimeouts(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("找不到 repo 根目錄：%v", err)
	}
	found := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		bad, n := timeoutViolations(fset, f)
		found += n
		for _, at := range bad {
			t.Errorf("%s：測試裡的呼叫端等待上限要不寫或寫成整秒；要「可能已送到」就在處理程式收到請求後取消請求（lessons L-1312）", at)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("一個 ClientConfig 字面值都沒看到：掃描的路徑不對，這個檢查等於沒跑")
	}
}
