package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// Page parts: a piece of one page drawn on another, without the pages
// importing each other (kit_guard_test.go). The page that owns a part
// registers it from its init; the one that shows it draws it by name,
// nothing when its package is not linked in. The Quotas page shows the
// Routing page's groups, recent requests and flow as its ③ and ④ (0.0.22).

// PartFunc draws a part of a page.
type PartFunc func(c *ui.Context, p *Page, w *client.Workspace)

var pageParts = map[string]PartFunc{}

// RegisterPart adds part name (from a page package's init).
func RegisterPart(name string, f PartFunc) { pageParts[name] = f }

// Part draws part name; it reports whether there is one.
func Part(c *ui.Context, p *Page, w *client.Workspace, name string) bool {
	f := pageParts[name]
	if f == nil {
		return false
	}
	f(c, p, w)
	return true
}
