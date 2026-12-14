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
// ADR-0005 決策 5：正式環境的寫入一律拒絕，沒有任何設定能打開；寫入只該由「讀環境、本機與預備才打開」的那一處決定。
// 新增一處打開寫入的程式，這個測試會先紅，要在這裡登記並寫明為什麼它不會讓正式環境寫入。
var writesOpen = map[string]string{
	"cmd/server/demo.go": "唯讀示範頁：服務只在啟動時對程序內的記憶體替身（memstore）跑固定的示範操作，產生示範稽核紀錄；" +
		"服務不離開 seedDemo、不接任何遊戲的帳本，頁面沒有任何寫入路徑",
	"internal/app/app.go": "GM 服務讀環境決定寫入的那一處：寫入開關取自 api.Env.Writes，只有預備環境（MR_STAGE=next，本機開發也用它）回真" +
		"（正式環境關閉由 internal/app 的 TestProductionHasNoDemoAndNoWrites 釘住）；正式環境的 cmd/server 也不組 GM 服務，只跑唯讀示範頁",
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
		t.Error("一處都沒找到：掃描本身可能壞了（至少示範頁會打開寫入）")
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
