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
// What is there today is allowed below, by file and count: a count may go
// down, never up, and a file reaching zero is to be taken out of the list.
// Each line names the task that clears it.

// cardAllowed is how many hand-drawn cards each file has today.
// The comment on each line is the task that clears it (DESIGN-代码结构.md §四):
// U3 the overview, U4 the plan, U5 quotas and routing, U6 the conversation,
// the board and the other resource pages.
var cardAllowed = map[string]int{
	"pages/agents/agents.go":                  1, // U6
	"pages/agents/settings.go":                2, // U6
	"pages/board/approvals/approval_cards.go": 6, // U6
	"pages/board/approvals/approval_forms.go": 4, // U6
	"pages/board/approvals/approvals.go":      1, // U6
	"pages/board/approvals/suggestion.go":     1, // U6
	"pages/board/board.go":                    4, // U6
	"pages/board/columns.go":                  3, // U6
	"pages/board/graph/card.go":               4, // U6
	"pages/board/graph/drafts.go":             1, // U6
	"pages/board/graph/heads.go":              1, // U6
	"pages/board/graph/legend.go":             1, // U6
	"pages/board/graph/link.go":               1, // U6
	"pages/board/graph/newmenu.go":            1, // U6
	"pages/board/graph/node_actions.go":       1, // U6
	"pages/board/graph/node_badges.go":        6, // U6
	"pages/board/graph/nodes.go":              4, // U6
	"pages/board/graph/overlays.go":           2, // U6
	"pages/board/graph/view.go":               1, // U6
	"pages/board/secretary.go":                3, // U6
	"pages/board/timeline.go":                 3, // U6
	"pages/board/toolbar.go":                  2, // U6
	"pages/conversations/conversations.go":    4, // U6
	"pages/conversations/import.go":           1, // U6
	"pages/deliverables/deliverables.go":      2, // U6
	"pages/deliverables/events.go":            1, // U6
	"pages/devices/addnode.go":                2, // U6
	"pages/devices/machinecard.go":            3, // U6
	"pages/devices/makehub.go":                1, // U6
	"pages/home/home.go":                      1, // U3
	"pages/library/catalog.go":                4, // U6
	"pages/library/detail.go":                 6, // U6
	"pages/library/libimport.go":              2, // U6
	"pages/newtask/diagrams.go":               1, // U6
	"pages/newtask/members.go":                2, // U6
	"pages/newtask/newtask.go":                3, // U6
	"pages/onboarding/onboarding.go":          3, // U6
	"pages/quotas/add.go":                     1, // U5
	"pages/routing/flow.go":                   1, // U5
	"pages/routing/groups.go":                 1, // U5
	"pages/routing/widget.go":                 1, // U5
	"pages/session/account.go":                1, // U6
	"pages/session/advisor.go":                1, // U6
	"pages/session/allowance.go":              1, // U6
	"pages/session/background.go":             6, // U6
	"pages/session/colbar.go":                 1, // U6
	"pages/session/composer.go":               5, // U6
	"pages/session/dock.go":                   1, // U6
	"pages/session/find.go":                   1, // U6
	"pages/session/fork.go":                   1, // U6
	"pages/session/head.go":                   2, // U6
	"pages/session/images.go":                 1, // U6
	"pages/session/item_body.go":              1, // U6
	"pages/session/item_cards.go":             3, // U6
	"pages/session/items.go":                  1, // U6
	"pages/session/items_notes.go":            2, // U6
	"pages/session/items_tools.go":            3, // U6
	"pages/session/review.go":                 3, // U6
	"pages/session/secretary_actions.go":      1, // U6
	"pages/session/session.go":                1, // U6
	"pages/session/side.go":                   2, // U6
	"pages/session/split.go":                  8, // U6
	"pages/session/subagent.go":               1, // U6
	"pages/session/subview.go":                1, // U6
	"pages/session/turnfiles.go":              1, // U6
	"pages/session/worknow.go":                1, // U6
	"pages/settings/diagnose.go":              1, // U6
	"pages/settings/lanshare.go":              1, // U6
	"pages/settings/network.go":               1, // U6
	"pages/settings/report.go":                1, // U6
	"pages/settings/rules.go":                 2, // U6
	"pages/settings/settings.go":              1, // U6
}

// importAllowed are the imports of one page by another that are there
// today ("from -> to"), each with the task that removes it.
var importAllowed = map[string]string{
	"routing -> quotas":       "U5: routing's part of quotas moves into pages/routing",
	"board -> newtask":        "U6: the graph opens New task through App.Go",
	"board -> rules":          "U4: rules move into pages/plan; the graph goes there through App.Go",
	"home -> board":           "U3: the board exports Widgets(); the overview only places them",
	"library -> browser":      "U6: the library opens the browser through App.Go",
	"newtask -> rules":        "U4: rules move into pages/plan; New task goes there through App.Go",
	"session -> board":        "U6: the approval cards move into kit; the conversation stops importing the board",
	"session -> deliverables": "U6: the conversation opens deliverables through App.Go",
	"session -> rules":        "U4: rules move into pages/plan; the conversation goes there through App.Go",
}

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
