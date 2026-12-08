package newtask

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// What other pages use of the start page: the row that edits an agent (the
// sheet that adds one to a conversation has the same controls).

// MemberRow edits one agent: its program (the installed ones, with their
// marks), model, mode, effort and device.
func MemberRow(c *ui.Context, p *nui.Page, w *client.Workspace, m *client.Member) {
	memberRow(c, p, w, m, true, nil, nil, false)
}

// DefaultMember is a worker of program as its defaults have it; with none
// installed (or none given) the first installed program.
func DefaultMember(w *client.Workspace, program string) client.Member {
	if programOf(w, program) == nil {
		program = nth(w, 0)
	}
	return fromDefaults(w, "worker", program)
}
