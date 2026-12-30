package nui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// What the app says has its Chinese: each literal given to T, and the
// words of each table of choices ([2]string{value, "Words"}), which reach T
// as a variable (three of Quotas' account orders showed in English).
func TestZhNoneMissing(t *testing.T) {
	str := func(e ast.Expr) (string, bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok || b.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(b.Value)
		return s, err == nil
	}
	isPairs := func(e ast.Expr) bool { // [][2]string
		a, ok := e.(*ast.ArrayType)
		if !ok || a.Len != nil {
			return false
		}
		in, ok := a.Elt.(*ast.ArrayType)
		if !ok || in.Len == nil {
			return false
		}
		n, _ := in.Len.(*ast.BasicLit)
		el, _ := in.Elt.(*ast.Ident)
		return n != nil && n.Value == "2" && el != nil && el.Name == "string"
	}
	fset, seen := token.NewFileSet(), 0
	check := func(e ast.Expr) {
		s, ok := str(e)
		if !ok || !strings.ContainsFunc(s, func(r rune) bool { return r >= 'a' && r <= 'z' }) {
			return
		}
		seen++
		if zhStrings[s] == "" && zhNative[s] == "" && !zhSame[s] {
			t.Errorf("%s: %q has no Chinese", fset.Position(e.Pos()), s)
		}
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if name == "T" && len(n.Args) > 0 {
					check(n.Args[0])
				}
			case *ast.CompositeLit:
				if isPairs(n.Type) {
					for _, e := range n.Elts {
						if p, ok := e.(*ast.CompositeLit); ok && len(p.Elts) == 2 {
							check(p.Elts[1])
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 1000 {
		t.Errorf("only %d strings found: the test no longer sees what the app says", seen)
	}
}

// zhSame are words that are the same in Chinese (names, keys).
var zhSame = map[string]bool{"Tab": true, "Esc": true, "Enter": true}
