package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// OpenAgent is the one way to open an agent, from anywhere: the sidebar,
// the board's graph, timeline and columns, ⌘K, the overview's widgets.
// A conversation opens in place, or beside the one shown when beside is
// set (never on a phone, where there is one column). An in-program
// sub-agent (InProgram) has no conversation of its own: its parent's
// opens, at its card. A later phase puts a read-only view of the
// sub-agent behind this same function.
func OpenAgent(a *App, ag client.Agent, beside bool) {
	if InProgram(ag) && OpenSubAgent != nil && !a.platform.Phone && OpenSubAgent(a, ag, beside) {
		return // its read-only record beside its parent (the session page)
	}
	to := OpenTarget(a, ag)
	if beside && OpenBeside != nil && !a.platform.Phone {
		OpenBeside(a, to)
		return
	}
	if RevealColumn != nil && !a.platform.Phone {
		RevealColumn(a) // the focused column shows it: bring it into view
	}
	a.Go("/session/" + to)
}

// OpenSubAgent opens an in-program sub-agent's read-only record in a
// column beside its parent's conversation (the session page sets it, as
// AddAgentUnder); false when its card is not at hand, and OpenAgent opens
// the parent at the card instead.
var OpenSubAgent func(a *App, ag client.Agent, beside bool) bool

// OpenAgentID is OpenAgent for an agent known by its id (an event's, a
// team's lead); an id the workspace does not have opens as it is.
func OpenAgentID(a *App, id string, beside bool) {
	if w := a.Workspace(); w != nil {
		for _, ag := range w.Agents {
			if ag.ID == id {
				OpenAgent(a, ag, beside)
				return
			}
		}
	}
	OpenAgent(a, client.Agent{ID: id}, beside)
}

// OpenTarget is the conversation OpenAgent opens for ag: its own, or for
// an in-program sub-agent its parent's (asked to show the sub-agent's
// card).
func OpenTarget(a *App, ag client.Agent) string {
	if InProgram(ag) {
		return a.seekSub(ag.ParentID, ag.ID)
	}
	return ag.ID
}

// CmdClick says whether el's click held ⌘: OpenAgent's beside.
func CmdClick(el ui.Element) bool { return el.ClickModifiers()&ui.Cmd != 0 }
