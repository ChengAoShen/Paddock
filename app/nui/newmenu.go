package nui

import (
	"github.com/egoist/mygo/ui"
)

// The "＋ New" menu, everywhere (owner's decision of 2026-12-13): the one
// way to start work. The sidebar's ＋, ⌘N, the palette, a project's
// "Start agents in this project", a row's "Add an agent…" and the
// overview's links all open it over the page shown; the board's Graph
// opens the same menu at its own places. There is no start page.
//
// The menu itself is in package nui/newmenu, which draws on nui: it
// registers its drawing here (NewMenuLayer), as pages register theirs.

// NewAt is what the menu makes and where it opens: in a project, under
// an agent (Parent), with a first message (Prompt); at Anchor (a
// window rect: it opens under it; zero, at the top of the window).
type NewAt struct {
	Project, Parent, Prompt string
	// Pane opens the menu at one of its panes ("folder": open a folder;
	// "projects": the list with New project's rows only).
	Pane   string
	Anchor ui.Rect
}

// NewMenuLayer draws the menu the App was asked to open (OpenNew), over
// the page; set by nui/newmenu.
var NewMenuLayer func(c *ui.Context, p *Page)

// OpenNew opens the "＋ New" menu over the page shown.
func (a *App) OpenNew(at NewAt) {
	a.newAsk = &at
}

// TakeNewAsk is the menu asked for since the last frame, once.
func (a *App) TakeNewAsk() (NewAt, bool) {
	if a.newAsk == nil {
		return NewAt{}, false
	}
	at := *a.newAsk
	a.newAsk = nil
	return at, true
}

// AddAgentUnder opens the menu to start agents under agent id: the
// sidebar's row menu and its "＋", the crumbs, the Graph's card menu, the
// conversation's "Add an agent…".
func AddAgentUnder(a *App, id string) { a.OpenNew(NewAt{Parent: id}) }

// newMenuLayer draws the menu over the page of router's window (the
// desktop's, or a phone tab's).
func (a *App) newMenuLayer(c *ui.Context, router *ui.Router, phone bool) {
	if NewMenuLayer == nil {
		return
	}
	head, rest := splitPath(router.Path())
	NewMenuLayer(c, &Page{App: a, Router: router, Head: head, Rest: rest, Phone: phone})
}
