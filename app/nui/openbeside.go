package nui

import "github.com/egoist/mygo/ui"

// OpenBeside opens session id's conversation beside the one shown, as a
// column of its own (⌘-click on a row or card, "Open beside" in a node's
// menu). The session page's columns set it; nil until they do, and a
// ⌘-click then opens the conversation in place.
var OpenBeside func(a *App, id string)

// CloseColumn is ⌘W on a conversation: it closes the side panel when one is
// open, else the focused column, and reports whether there was one to close
// (more than one column shown): ⌘W otherwise hides the window. The session page's columns set it.
var CloseColumn func(a *App) bool

// RevealColumn scrolls the focused conversation column fully into view in
// the next frame its columns draw: a plain click on a row opens the
// conversation in the focused column, which may have been scrolled away
// (the route does not change when it is the one shown). The session
// page's columns set it.
var RevealColumn func(a *App)

// Beside is for a click on a row that opens session id's conversation: a
// ⌘-click opens it beside the one shown (OpenBeside) and reports true, the
// row then doing nothing else; any other click reports false (and the
// focused column, which will show it, is brought into view).
//
//	if row.Clicked() && !nui.Beside(p.App, row, id) {
//		p.Go("/session/" + id)
//	}
func Beside(a *App, el ui.Element, id string) bool {
	if OpenBeside == nil || a.platform.Phone || el.ClickModifiers()&ui.Cmd == 0 {
		if RevealColumn != nil && !a.platform.Phone {
			RevealColumn(a)
		}
		return false
	}
	OpenBeside(a, id)
	return true
}
