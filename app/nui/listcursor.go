package nui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ListCursor is the row Enter takes in a list under its search box (⌘K,
// the "＋ New" menu): ↑ and ↓ move it, and what is typed puts it back on
// the first row.
type ListCursor struct {
	query *ui.Signal[string]
	n     func() int
	wrap  bool
	sel   *ui.Signal[int]
}

// NewListCursor makes the cursor of a list of n rows (followed) searched
// with query; wrap goes on from the last row to the first.
func NewListCursor(query *ui.Signal[string], n func() int, wrap bool) *ListCursor {
	c := &ListCursor{query: query, n: n, wrap: wrap, sel: ui.NewSignal(0)}
	ui.Watch(query.Get, func(string, string) { c.sel.Set(0) })
	return c
}

// At is the row it is on, followed; 0 in an empty list.
func (c *ListCursor) At() int { return min(c.sel.Get(), max(c.n()-1, 0)) }

// Set puts it on row i.
func (c *ListCursor) Set(i int) { c.sel.Set(i) }

func (c *ListCursor) move(by int) func() {
	return func() {
		n := c.n()
		switch at := c.At() + by; {
		case n == 0:
		case c.wrap:
			c.sel.Set((at + n) % n)
		default:
			c.sel.Set(min(max(at, 0), n-1))
		}
	}
}

// Input is the search box's text input, with no box of its own, focused:
// Enter runs take with the row the cursor is on.
func (c *ListCursor) Input(placeholder string, take func(at int)) ui.Element {
	return ui.TextInput(c.query).Placeholder(placeholder).OnSubmit(func() {
		if c.n() > 0 {
			take(c.At())
		}
	}).AutoFocus().Style(plainField, s.Grow(1)).Label(placeholder).
		OnShortcut(0, ui.KeyDown, c.move(1)).OnShortcut(0, ui.KeyUp, c.move(-1))
}
