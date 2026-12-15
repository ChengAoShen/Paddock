package sample

import (
	"context"
	"fmt"

	"paddock/app/client"
)

// AttachBrowser turns the sample's browser on for a conversation.
func (m *Mock) AttachBrowser(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	if a.Browser == "" {
		return fmt.Errorf("this conversation has no browser")
	}
	a.Browser = client.BrowserOn
	m.notify(client.Change{Kind: "session", SessionID: id})
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
