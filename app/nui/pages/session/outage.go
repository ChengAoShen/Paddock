package session

import (
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// An outage: the session's program ended by itself, or its model ran out
// of allowance and nothing will go on without the person. The session
// stays in its place; the conversation says what happened and the two
// ways on, both at the composer: a message (or Resume) brings the same
// program back on its conversation, and the seat's program and model
// menus hand it to another.

// outageNote words an outage line (client.Note, Kind "outage").
func outageNote(n *client.Note) string {
	if n.Title == client.OutageExhausted {
		s := nui.T("Out of allowance")
		if until, err := time.Parse(time.RFC3339, n.Detail); err == nil {
			s = nui.T("Out of allowance, back at {0}", allowanceClock(until))
		}
		if n.Agent != "" {
			s += " · " + n.Agent
		}
		return s + " · " + nui.T("Switch model or program below to go on now")
	}
	s := nui.T("Disconnected")
	if n.Detail != "" {
		s += " · " + n.Detail
	}
	return s + " · " + nui.T("Send a message to resume, or hand off with the program menu below")
}
