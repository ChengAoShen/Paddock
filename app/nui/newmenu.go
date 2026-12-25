package nui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The ＋ New panel, everywhere (owner's design of 2026-12-23): the one way
// to start work. The top bar's New, ⌘N, the palette, a project's ＋ and
// "Start agents in this project", a row's "Add an agent…" and the
// overview's links all open it over the page shown; the sidebar's ＋ beside
// Projects opens it at New project alone. The board's Graph opens a list of
// its own at its places. There is no start page.
//
// The panel itself is in package nui/newmenu, which draws on nui: it
// registers its drawing here (NewMenuLayer), as pages register theirs.

// NewAt is what the panel makes and where it opens: in a project, under
// an agent (Parent), with a first message (Prompt); at Anchor, the window
// rect of the button pressed (Element.Bounds) or of the one that opened
// the menu it was chosen from (Menu.From): it opens beside it. Anchor is
// the one way to give it a place. Zero is the top of the window, in the
// middle: only for ⌘N and the palette, which no button opened.
type NewAt struct {
	// Project "" is the project of the page shown, where it has one.
	Project, Parent, Prompt string
	// Pane is NewProjectPane for New project alone.
	Pane   string
	Anchor ui.Rect
}

// NewProjectPane is NewAt.Pane for New project alone.
const NewProjectPane = "project"

// NewMenuLayer makes the menu the App was asked to open, over the page, as
// at says; done closes it. Set by nui/newmenu.
var NewMenuLayer func(p *Page, at NewAt, done func())

// OpenNew opens the ＋ New panel over the page shown.
func (a *App) OpenNew(at NewAt) {
	if at.Project == "" && at.Parent == "" {
		at.Project = a.projectHere()
	}
	a.newAsk.Set(&at)
}

// projectHere is the project of the page shown: a conversation's, the one
// the board is filtered by; "" for none.
func (a *App) projectHere() string {
	w, r := a.ws.Peek(), a.router()
	head, rest := splitPath(ui.Untrack(r.Path))
	switch {
	case w == nil:
	case head == "session":
		if ag, _, _ := findAgent(w, rest); ag != nil {
			return ProjectOf(w, *ag)
		}
	case head == "board":
		if ids := projectFilter(ui.Untrack(func() string { return r.Query("project") })); len(ids) == 1 {
			return ids[0]
		}
	}
	return ""
}

// newButton is the window's one New button, in the top bar of every page:
// its icon alone where the window is narrow. A second press closes the
// panel. A device that may only look has none.
func (a *App) newButton() {
	can := Pick(a, func(w *client.Workspace) bool { return Can(w, "full") })
	narrow := func() bool { return a.nav.bp.Get() < BPS }
	ui.Show(can, func() {
		var b ui.Element
		b = Btn(func() string {
			if narrow() {
				return ""
			}
			return T("New")
		}, "plus", BtnPrimary, BtnMd).Style(s.Padding(0, 14), s.When(narrow, s.Width(32), s.Padding(0), s.Justify(s.Center))).
			Label(T("New")).Tooltip(T("New") + KeysText(" (⌘N)"))
		var closed *NewAt // what the press closed, before its click
		b.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress {
				closed = a.newAsk.Peek()
			}
		})
		b.OnClick(func() {
			was := closed
			closed = nil
			if r := b.Bounds(); was == nil || was.Anchor != r {
				a.OpenNew(NewAt{Anchor: r})
			} else {
				a.newAsk.Set(nil)
			}
		})
	})
}

// AddAgentUnder opens the menu to start agents under agent id: the
// sidebar's row menu and its "＋", the crumbs, the Graph's card menu, the
// conversation's "Add an agent…". anchor is NewAt.Anchor.
func AddAgentUnder(a *App, id string, anchor ui.Rect) {
	a.OpenNew(NewAt{Parent: id, Anchor: anchor})
}

// newMenuLayer shows the menu asked for over the page of router's window
// (the desktop's, or a phone tab's).
func (a *App) newMenuLayer(router *ui.Router, phone bool) {
	ui.DynamicOn(a.newAsk.Get, func(at *NewAt) {
		if at == nil || NewMenuLayer == nil || a.router() != router {
			return
		}
		head, rest := splitPath(ui.Untrack(router.Path))
		size := ui.Current().Size()
		p := &Page{App: a, Router: router, Head: head, Rest: rest, Phone: phone, ws: ui.NewMemo(a.ws.Get), content: func() float32 { return size.Get().Width - 2*PageSide }}
		NewMenuLayer(p, *at, func() {
			if a.newAsk.Peek() == at {
				a.newAsk.Set(nil)
			}
		})
	})
}
