package gm_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// writesOpen 是 platform/gm 裡准許把寫入開關（Policy.Writes）設成 false 以外的值的地方，每一處都要寫理由。
// ADR-0005 決策 5（2026-12-15 改）：正式環境只有示範身分、只寫後台自己的帳本；寫入只該由組 GM 服務的那一處打開。
// 新增一處打開寫入的程式，這個測試會先紅，要在這裡登記並寫明為什麼它不會讓正式環境寫到真的帳。
var writesOpen = map[string]string{
	"internal/app/app.go": "GM 服務：每個環境都打開寫入（ADR-0005 決策 5，2026-12-15 改）。正式環境只有示範身分、所有遊戲記在後台自己的記憶體帳本：" +
		"給了正式帳號或接遊戲的設定起不來（internal/app 的 TestLoadRejects、accounts_test），正式帳號登入 404（TestProductionIsDemoOnly）",
}

// TestWritesOpenOnlyWhereRegistered 掃 platform/gm 底下所有非測試的 Go 檔：Policy 的 Writes 欄位只要不是寫死 false
// （寫死 true、變數、函式呼叫、事後指定），就必須登記在 writesOpen。登記了卻已經不再打開的檔也要拿掉，清單不留過期的例外。
func TestWritesOpenOnlyWhereRegistered(t *testing.T) {
	found := map[string][]string{} // 檔案 → 打開寫入的位置
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, pos := range writesSettings(f) {
			found[filepath.ToSlash(path)] = append(found[filepath.ToSlash(path)], fset.Position(pos).String())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, at := range found {
		if writesOpen[path] == "" {
			t.Errorf("%v 把寫入開關設成 false 以外的值，沒有登記在 writesOpen（ADR-0005 決策 5）", at)
		}
	}
	for path := range writesOpen {
		if _, ok := found[path]; !ok {
			t.Errorf("writesOpen 登記了 %s，但它已經沒有打開寫入；把它從清單拿掉", path)
		}
	}
	if len(found) == 0 {
		t.Error("一處都沒找到：掃描本身可能壞了（至少 GM 服務會打開寫入）")
	}
}

// writesSettings 找出一個檔裡把 Writes 設成 false 以外的值的位置：Policy 字面值裡的 Writes 欄位，以及事後對 .Writes 的指定。
func writesSettings(f *ast.File) []token.Pos {
	var out []token.Pos
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if !isPolicyType(n.Type) {
				return true
			}
			for _, e := range n.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok && isIdent(kv.Key, "Writes") && !isIdent(kv.Value, "false") {
					out = append(out, kv.Pos())
				}
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "Writes" {
					if i >= len(n.Rhs) || !isIdent(n.Rhs[i], "false") {
						out = append(out, s.Pos())
					}
				}
			}
		}
		return true
	})
	return out
}

func isPolicyType(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name == "Policy"
	case *ast.SelectorExpr:
		return e.Sel.Name == "Policy"
	}
	return false
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// 掃描本身要抓得到各種寫法：寫死 true、變數、事後指定；寫死 false 不算。
func TestWritesSettingsFindsEveryForm(t *testing.T) {
	src := `package x
func a() { _ = gm.Policy{Writes: true} }
func b(on bool) { _ = Policy{Games: nil, Writes: on} }
func c() { p := gm.Policy{}; p.Writes = cfg.Stage == "staging" }
func d() { _ = gm.Policy{Writes: false}; var p gm.Policy; p.Writes = false }
func e() { _ = Other{Writes: true} }
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(writesSettings(f)); got != 3 {
		t.Errorf("應該抓到 3 處（a、b、c），抓到 %d 處", got)
	}
}
