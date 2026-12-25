package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// OpenAgent is the one way to open an agent, from anywhere: the sidebar,
// the board's graph, timeline and columns, ⌘K, the overview's widgets.
// A conversation opens in place, or beside the one shown when beside is
// set (never on a phone, where there is one column). An in-program
// sub-agent (InProgram) opens its own conversation, read-only: on the
// desktop beside its parent's, on a phone as a page.
func OpenAgent(a *App, ag client.Agent, beside bool) {
	if InProgram(ag) && OpenSubAgent != nil && !a.platform.Phone && OpenSubAgent(a, ag, beside) {
		return // its conversation beside its parent (the session page)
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

// OpenSubAgent opens an in-program sub-agent's own conversation in a
// column beside its parent's (the session page sets it); false for one
// the workspace does not know, and OpenAgent opens the parent at its card
// instead.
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

// OpenTarget is the conversation OpenAgent opens for ag: its own (an
// in-program sub-agent's too, on a phone), or on the desktop for an
// in-program sub-agent not known its parent's (asked to show the
// sub-agent's card).
func OpenTarget(a *App, ag client.Agent) string {
	if InProgram(ag) && !a.platform.Phone {
		return a.seekSub(ag.ParentID, ag.ID)
	}
	return ag.ID
}

// CmdClick says whether the click being handled held ⌘: OpenAgent's
// beside. Call it in an OnClick.
func CmdClick() bool { return ui.Current().Modifiers()&ui.Cmd != 0 }
