package client

import (
	"context"
	"fmt"
	"net/http"
)

// A conversation's browser (Agent.Browser): its tools are added when its
// agent first uses it, or by the person's hand.
const (
	BrowserReady = "ready"
	BrowserOn    = "on"
)

// BrowserAttacher is a source that can add the browser's tools to a
// conversation by hand.
type BrowserAttacher interface {
	AttachBrowser(ctx context.Context, sessionID string) error
}

// AttachBrowser is POST /v1/sessions/{id}/browser.
func (a *Agentd) AttachBrowser(ctx context.Context, id string) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/browser", struct{}{}, nil)
}

func (l *Live) AttachBrowser(ctx context.Context, id string) error {
	if err := l.agentd.AttachBrowser(ctx, id); err != nil {
		return err
	}
	l.wake()
	return nil
}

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
	a.Browser = BrowserOn
	m.notify(Change{Kind: "session", SessionID: id})
	m.notify(Change{Kind: "workspace"})
	return nil
}
