package nui

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The interface reads its data through app/client only: no file of the
// pages imports a package under internal/. Tests may (they build their
// fixtures: a fake browser, a proxy setting, an agentd); allowed lists
// any other file that must, with why.
func TestInterfaceImportsNoInternal(t *testing.T) {
	allowed := map[string]string{
		// none: every page reaches the data layer through app/client
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.HasPrefix(p, "paddock/internal/") {
				if _, ok := allowed[path]; !ok {
					t.Errorf("app/nui/%s imports %s: read it through app/client", path, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
