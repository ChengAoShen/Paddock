package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// OpenBeside opens session id's conversation beside the one shown, as a
// column of its own (⌘-click on a row or card, "Open beside" in a node's
// menu). The session page's columns set it; nil until they do, and a
// ⌘-click then opens the conversation in place.
var OpenBeside func(a *App, id string)

// OpenGoal opens the dialog that gives the Secretary Bot a goal (kit's
// GoalDialog: 交给秘书 on a project, a task or a conversation), and
// GoalOverlay draws it over the frame; nil until kit sets them.
var (
	OpenGoal    func(a *App, in client.GoalInput)
	GoalOverlay func(c *ui.Context, a *App)
)

// secretaryOn: the Secretary Bot is on, so it can take a goal.
func (a *App) secretaryOn() bool {
	w := a.Workspace()
	return w != nil && w.Secretary != nil && w.Secretary.Enabled
}

// goalHint is why 交给秘书 is greyed ("" when it is not).
func (a *App) goalHint() string {
	if !a.secretaryOn() {
		return T("Turn the Secretary Bot on first")
	}
	return T("It plans the work and follows it to the end; what it would start waits for you to confirm")
}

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
