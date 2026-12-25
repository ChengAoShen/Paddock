package nui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// A phrase has one Chinese, written once: with two tables, the older one
// won and eight corrections never showed (B39).
func TestZhWrittenOnce(t *testing.T) {
	files, err := filepath.Glob("zh*.go")
	if err != nil || len(files) < 5 {
		t.Fatalf("the tables: %v %v", files, err)
	}
	fset, at := token.NewFileSet(), map[string]string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			key, ok := kv.Key.(*ast.BasicLit)
			if _, text := kv.Value.(*ast.BasicLit); !ok || !text || key.Kind != token.STRING {
				return true
			}
			pos := fset.Position(key.Pos()).String()
			if was := at[key.Value]; was != "" {
				t.Errorf("%s is written twice: %s and %s", key.Value, was, pos)
			}
			at[key.Value] = pos
			return true
		})
	}
	if len(at) < 2000 {
		t.Fatalf("only %d phrases found", len(at))
	}
}
