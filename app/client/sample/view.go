package sample

import (
	"context"
	"fmt"

	"paddock/app/client"
)

// SetView records the view (the sample workspace has no terminals).
func (m *Mock) SetView(ctx context.Context, id, view string) error {
	if err := client.CheckView(view); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	a.View = view
	if view == client.ViewConversation {
		a.View = ""
	}
	if d := m.st.sessions[id]; d != nil {
		m.syncSessionLocked(d)
	}
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}
