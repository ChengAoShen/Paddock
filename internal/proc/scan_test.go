package proc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Exceptions: files whose child process must not be passed through Hide,
// with the reason.
var allowed = map[string]string{
	"internal/browser/browser.go":         "the user's visible browser window: HideWindow would hide it",
	"internal/selfupdate/proc_windows.go": "startDetached sets its own SysProcAttr (HideWindow + DETACHED_PROCESS)",
	"internal/agentd/pty_unix.go":         "unix PTY the user sees (never built on Windows)",
	"internal/claudebridge/term_unix.go":  "unix PTY the user sees (never built on Windows)",
}

// TestEveryChildIsHidden fails when non-test code calls exec.Command or
// exec.CommandContext without passing the command through proc.Hide, which
// would pop up a console window on Windows.
func TestEveryChildIsHidden(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	for _, dir := range []string{"internal", "app", "cmd"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if _, ok := allowed[rel]; ok {
				return nil
			}
			f, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				t.Errorf("%s: %v", rel, err)
				return nil
			}
			hidden := map[ast.Node]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch {
				case isSel(c.Fun, "Hide"):
					for _, a := range c.Args {
						hidden[a] = true
					}
				case isSel(c.Fun, "Command"), isSel(c.Fun, "CommandContext"):
					if x, ok := c.Fun.(*ast.SelectorExpr).X.(*ast.Ident); ok && x.Name == "exec" && !hidden[c] {
						t.Errorf("%s: exec.%s is not passed through proc.Hide (a console window pops up on Windows); wrap it or allow it in scan_test.go",
							fset.Position(c.Pos()), c.Fun.(*ast.SelectorExpr).Sel.Name)
					}
				}
				return true
			})
			return nil
		})
	}
}

func isSel(e ast.Expr, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	return ok && s.Sel.Name == name
}
