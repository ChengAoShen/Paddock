package client

import (
	"context"
	"fmt"
	"net/http"
)

// Terminal mode (docs/archive/PLAN-旧版.md §8): a session shows either as a
// conversation (ACP) or as its agent's own TUI in a terminal. Switching
// stops the ACP process and resumes the same conversation in a PTY, and
// back.

// Views of a session.
const (
	ViewConversation = "conversation"
	ViewTerminal     = "terminal"
)

// ViewOps switch a session between conversation and terminal mode.
type ViewOps interface {
	SetView(ctx context.Context, sessionID, view string) error
}

func checkView(view string) error {
	if view != ViewConversation && view != ViewTerminal {
		return fmt.Errorf("unknown view %q (want conversation or terminal)", view)
	}
	return nil
}

// SetView switches a session: POST /v1/sessions/{id}/view.
func (a *Agentd) SetView(ctx context.Context, id, view string) (AgentdMeta, error) {
	var m AgentdMeta
	if err := checkView(view); err != nil {
		return m, err
	}
	return m, a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/view", map[string]string{"view": view}, &m)
}

// SetView switches a session between conversation and terminal mode.
func (l *Live) SetView(ctx context.Context, id, view string) error {
	if _, err := l.agentd.SetView(ctx, id, view); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	l.notify(Change{Kind: "session", SessionID: id})
	return nil
}

// SetView records the view (the sample workspace has no terminals).
func (m *Mock) SetView(ctx context.Context, id, view string) error {
	if err := checkView(view); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	a.View = view
	if view == ViewConversation {
		a.View = ""
	}
	if d := m.st.sessions[id]; d != nil {
		m.syncSessionLocked(d)
	}
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: id})
	return nil
}

// viewOf normalizes agentd's view: "terminal" or "".
func viewOf(v string) string {
	if v == ViewTerminal {
		return v
	}
	return ""
}
