package mechset_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// 新增機制只改 mechset 這一處（engine.md §5）：正式程式建註冊表一律是 engine.NewRegistry(mechset.All()...)。
// 自己列機制的地方會在加新機制時漏掉，用了新機制的款式就載不進來（gameday 曾只註冊 lines，第二款一加進來 bot 全部起不來）。
func TestRegistryOnlyFromMechset(t *testing.T) {
	t.Parallel()
	calls := 0
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isSelector(call.Fun, "engine", "NewRegistry") {
				return true
			}
			calls++
			if len(call.Args) != 1 || !call.Ellipsis.IsValid() {
				t.Errorf("%s：NewRegistry 要寫成 NewRegistry(mechset.All()...)", fset.Position(call.Pos()))
				return true
			}
			if inner, ok := call.Args[0].(*ast.CallExpr); !ok || !isSelector(inner.Fun, "mechset", "All") {
				t.Errorf("%s：NewRegistry 的機制要來自 mechset.All()", fset.Position(call.Pos()))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls < 3 {
		t.Fatalf("只找到 %d 處 NewRegistry，檢查本身可能壞了", calls)
	}
}

func isSelector(e ast.Expr, pkg, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == pkg
}
