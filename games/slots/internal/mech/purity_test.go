package mech_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// 憲法第 2 條：機制與 sim 同樣純（engine.md §2）。import 由 depguard 的 slots-mech-pure 擋；
// 這裡擋 depguard 看不到的：浮點、goroutine、channel、select、map（不允許就不會走訪 map）、可變的套件層變數。
func TestMechanicsArePure(t *testing.T) {
	t.Parallel()
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files++
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, v := range impurities(f) {
			t.Errorf("%s：%s", fset.Position(v.pos), v.what)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 2 {
		t.Fatalf("只掃到 %d 個檔，檢查本身可能壞了", files)
	}
}

// 檢查本身要咬得到：每一種違規各一個反例，合規的寫法不誤報。
func TestImpurityCheckBites(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]int{
		"var x float64":                          2, // 浮點與套件層變數
		"func f() float32 { return 0 }":          1,
		"func f() { go f() }":                    1,
		"func f(c chan int) { select {} }":       2,
		"func f() map[string]int { return nil }": 1,
		"var cache int":                          1,
		"var ErrX = errors.New(\"x\")":           0,
		"var ErrX int":                           1, // 名字像錯誤也不行
		"const x = 1\nfunc f() int { return x }": 0,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\n"+src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(impurities(f)); got != want {
			t.Errorf("%q 抓到 %d 個違規，應為 %d", src, got, want)
		}
	}
}

type impurity struct {
	pos  token.Pos
	what string
}

// isSentinel：errors.New(…) 的哨兵錯誤是套件層變數唯一的例外。
func isSentinel(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "errors" && sel.Sel.Name == "New"
}

func impurities(f *ast.File) []impurity {
	var out []impurity
	add := func(n ast.Node, what string) { out = append(out, impurity{n.Pos(), what}) }
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, name := range v.Names {
				if i >= len(v.Values) || !isSentinel(v.Values[i]) {
					add(name, "套件層變數 "+name.Name)
				}
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n.Name == "float32" || n.Name == "float64" {
				add(n, "浮點型別")
			}
		case *ast.GoStmt:
			add(n, "go 敘述")
		case *ast.SelectStmt:
			add(n, "select")
		case *ast.ChanType:
			add(n, "channel")
		case *ast.MapType:
			add(n, "map")
		}
		return true
	})
	return out
}
