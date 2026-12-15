package sample

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"paddock/app/client"
)

// HoldSignIn holds sample session id as Claude Code would one begun on
// another account (agentd's account event): its prompt waits, and the
// page offers the ways out. For tests and demos.
func (m *Mock) HoldSignIn(id string, h client.SignInHold) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.st.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	d.SignIn = &h
	if h.Prompt != "" {
		d.Queue = append([]client.QueuedPrompt{{ID: h.Prompt, Text: "Go on with the handlers"}}, d.Queue...)
	}
	d.QueuePaused = h.Held
	if a := m.agentLocked(id); a != nil {
		a.StartedAs, a.SignedInAs = h.StartedAs, h.Now
	}
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

// The sample's sign-ins: they wait until something is pasted, which
// signs in to you@example.com. Nothing leaves the app.
var mockSignIns sync.Map

var mockSignInSeq atomic.Int64

func (m *Mock) StartSignIn(ctx context.Context, kind string) (*client.SignIn, error) {
	// each its own id: a late cancel of an earlier one must not end this
	s := &client.SignIn{ID: fmt.Sprintf("sample-%s-%d", kind, mockSignInSeq.Add(1)), Kind: kind, State: "waiting", Paste: true}
	switch kind {
	case "codex":
		s.URL = "https://auth.openai.com/oauth/authorize?client_id=app_EMoamEEZ73f0CkXaXp7hrann&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback"
	case "claude":
		s.URL = "https://claude.ai/oauth/authorize?code=true&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%3A54545%2Fcallback"
	case "copilot":
		s.URL, s.Code, s.Paste = "https://github.com/login/device", "WDJB-MJHT", false
	default:
		ps, ok := client.ProgramSignInOf(kind)
		if !ok {
			return nil, &gatewayError{"Paddock can't sign in to " + kind + " accounts"}
		}
		// a program's own login, in a terminal (nothing runs here)
		s.Paste, s.Terminal, s.Login, s.Slash = false, true, strings.Fields(ps.Login), ps.Slash
		s.Var, s.Home = "HOME_VAR", "/Users/you/.config/paddock/accounts/"+kind+"/20261215T080000Z"
	}
	mockSignIns.Store(s.ID, s)
	c := *s
	return &c, nil
}

func (m *Mock) SignInStatus(ctx context.Context, id string) (*client.SignIn, error) {
	v, ok := mockSignIns.Load(id)
	if !ok {
		return nil, &gatewayError{"no such sign-in"}
	}
	c := *v.(*client.SignIn)
	return &c, nil
}

func (m *Mock) PasteSignIn(ctx context.Context, id, text string) (*client.SignIn, error) {
	v, ok := mockSignIns.Load(id)
	if !ok {
		return nil, &gatewayError{"no such sign-in"}
	}
	c := *v.(*client.SignIn)
	c.State, c.User = "done", "you@example.com"
	mockSignIns.Store(id, &c)
	return &c, nil
}

func (m *Mock) CancelSignIn(ctx context.Context, id string) error {
	if v, ok := mockSignIns.Load(id); ok {
		c := *v.(*client.SignIn)
		c.State = "canceled"
		mockSignIns.Store(id, &c)
	}
	return nil
}
