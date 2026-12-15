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

func CheckView(view string) error {
	if view != ViewConversation && view != ViewTerminal {
		return fmt.Errorf("unknown view %q (want conversation or terminal)", view)
	}
	return nil
}

// SetView switches a session: POST /v1/sessions/{id}/view.
func (a *Agentd) SetView(ctx context.Context, id, view string) (AgentdMeta, error) {
	var m AgentdMeta
	if err := CheckView(view); err != nil {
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

// viewOf normalizes agentd's view: "terminal" or "".
func viewOf(v string) string {
	if v == ViewTerminal {
		return v
	}
	return ""
}
