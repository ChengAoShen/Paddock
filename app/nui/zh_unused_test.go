package nui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every zh entry is a string some code says, the app's or the Hub's
// (whose words the app shows translated): a key no source file of the
// repository (tests and the zh tables aside) has as a string literal is
// a translation nobody shows, left behind when its words went.
func TestZhKeysUsed(t *testing.T) {
	lits := map[string]bool{}
	root := filepath.Join("..", "..") // the repository: the app and the Hub
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules" || n == "site" || n == "design") {
				return filepath.SkipDir
			}
			return nil
		}
		base := filepath.Base(path)
		if !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "zh_") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
				if s, err := strconv.Unquote(b.Value); err == nil {
					lits[s] = true
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var unused []string
	for _, m := range []map[string]string{zhStrings, zhNative} {
		for k := range m {
			if !lits[k] && !zhKeyKept[k] {
				unused = append(unused, k)
			}
		}
	}
	slices.Sort(unused)
	if len(unused) > 0 {
		t.Errorf("%d zh keys no code says (delete them, or list them in zhKeyKept with why):\n%s", len(unused), strings.Join(unused, "\n"))
	}
}

// zhKeyKept are zh keys whose English is not a literal in the app's code:
// words that come from elsewhere (the Hub, the client package's data) and
// are translated when shown.
var zhKeyKept = map[string]bool{
	// a notice in conversations recorded before 0.0.22, when Codex was
	// restarted to take the team tools (it no longer is)
	"Team tools connected": true,
}
