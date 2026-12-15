package nui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The kit's guards (docs/SPEC-界面.md §0.6, §10; DESIGN-代码结构.md §三):
//
//  1. A page draws no card of its own: no element of pages/** is given
//     both .Background( and .Radius( (cards are kit.Card).
//  2. A page imports no other page: they meet through App.Go.
//
// The first is a heuristic: it reads one chain of calls on one element
// (ui.Row(c).Radius(8).Background(x)); an element kept in a variable and
// styled over several statements is not seen, and is left to review, as
// is the in-place unfolding of SPEC §0.3.
//
// Nothing is allowed today: a page's element with a surface of its own
// gets it from kit (kit.Card, and kit/surface.go's Well, Field, Frost,
// DialogPanel and Fill). An entry here, by file and count, would let a
// file keep that many while it is being cleared; a count may only go
// down.

// cardAllowed is how many hand-drawn cards a file may still have.
var cardAllowed = map[string]int{}

// importAllowed are imports of one page by another allowed for now
// ("from -> to"), each with the task that removes it: none. What pages
// share lives in a package that is not a page (kit/approvals,
// deliverview, newmenu, quotaview).
var importAllowed = map[string]string{}

// pagesDir walks pages/**, giving each non-test Go file parsed.
func pagesDir(t *testing.T, fn func(rel string, fset *token.FileSet, f *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir("pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		fn(filepath.ToSlash(path), fset, f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// chainCalls are the methods called along one chain, keyed by where the
// chain starts: the calls of ui.Row(c).Radius(8).Background(x) are Row,
// Radius and Background, each sub-chain starting at the same place.
func chainCalls(f *ast.File) map[token.Pos]map[string]bool {
	chains := map[token.Pos]map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var names []string
		var e ast.Expr = call
		for {
			c, ok := e.(*ast.CallExpr)
			if !ok {
				break
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			names = append(names, sel.Sel.Name)
			e = sel.X
		}
		if len(names) == 0 {
			return true
		}
		base := e.Pos()
		if chains[base] == nil {
			chains[base] = map[string]bool{}
		}
		for _, nm := range names {
			chains[base][nm] = true
		}
		return true
	})
	return chains
}

func TestPagesDrawNoCards(t *testing.T) {
	found := map[string]int{}
	where := map[string][]string{}
	pagesDir(t, func(rel string, fset *token.FileSet, f *ast.File) {
		for pos, names := range chainCalls(f) {
			if names["Background"] && names["Radius"] {
				found[rel]++
				where[rel] = append(where[rel], strconv.Itoa(fset.Position(pos).Line))
			}
		}
	})
	var files []string
	for f := range found {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		if found[f] > cardAllowed[f] {
			sort.Slice(where[f], func(i, j int) bool {
				a, _ := strconv.Atoi(where[f][i])
				b, _ := strconv.Atoi(where[f][j])
				return a < b
			})
			t.Errorf("%s draws %d card(s) by hand (Background and Radius on one element, lines %s), %d allowed: use kit.Card",
				f, found[f], strings.Join(where[f], ", "), cardAllowed[f])
		}
	}
	for f, n := range cardAllowed {
		if found[f] < n {
			t.Errorf("%s has %d hand-drawn card(s) now, %d allowed: lower its count in cardAllowed (remove it at 0)", f, found[f], n)
		}
	}
}

func TestPagesImportNoPage(t *testing.T) {
	const pre = "paddock/app/nui/pages/"
	seen := map[string]bool{}
	pagesDir(t, func(rel string, _ *token.FileSet, f *ast.File) {
		from := strings.SplitN(strings.TrimPrefix(rel, "pages/"), "/", 2)[0]
		if from == "all" { // it registers every page, and only that
			return
		}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if !strings.HasPrefix(p, pre) {
				continue
			}
			to := strings.SplitN(strings.TrimPrefix(p, pre), "/", 2)[0]
			if to == from {
				continue // a page's own sub-packages (board/graph)
			}
			key := from + " -> " + to
			seen[key] = true
			if _, ok := importAllowed[key]; !ok {
				t.Errorf("%s imports %s: pages do not import each other, go there with App.Go", rel, p)
			}
		}
	})
	for k := range importAllowed {
		if !seen[k] {
			t.Errorf("%q is no longer imported: take it out of importAllowed", k)
		}
	}
}
