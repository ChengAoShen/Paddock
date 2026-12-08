package client

import "fmt"

// HoldSignIn holds sample session id as Claude Code would one begun on
// another account (agentd's account event): its prompt waits, and the
// page offers the ways out. For tests and demos.
func (m *Mock) HoldSignIn(id string, h SignInHold) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	d.SignIn = &h
	if h.Prompt != "" {
		d.Queue = append([]QueuedPrompt{{ID: h.Prompt, Text: "Go on with the handlers"}}, d.Queue...)
	}
	d.QueuePaused = h.Held
	if a := m.agentLocked(id); a != nil {
		a.StartedAs, a.SignedInAs = h.StartedAs, h.Now
	}
	m.notify(Change{Kind: "session", SessionID: id})
	return nil
}
