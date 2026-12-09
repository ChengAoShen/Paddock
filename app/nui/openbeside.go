package nui

import "github.com/egoist/mygo/ui"

// OpenBeside opens session id's conversation beside the one shown, as a
// column of its own (⌘-click on a row or card, "Open beside" in a node's
// menu). The session page's columns set it; nil until they do, and a
// ⌘-click then opens the conversation in place.
var OpenBeside func(a *App, id string)

// CloseColumn closes the focused conversation column and reports whether
// there was one to close (more than one shown): ⌘W, which otherwise hides
// the window. The session page's columns set it.
var CloseColumn func(a *App) bool

// Beside is for a click on a row that opens session id's conversation: a
// ⌘-click opens it beside the one shown (OpenBeside) and reports true, the
// row then doing nothing else; any other click reports false.
//
//	if row.Clicked() && !nui.Beside(p.App, row, id) {
//		p.Go("/session/" + id)
//	}
func Beside(a *App, el ui.Element, id string) bool {
	if OpenBeside == nil || a.platform.Phone || el.ClickModifiers()&ui.Cmd == 0 {
		return false
	}
	OpenBeside(a, id)
	return true
}
