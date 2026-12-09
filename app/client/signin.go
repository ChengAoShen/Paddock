package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
)

// SignIn is an account sign-in the gateway runs (internal/signin): open
// URL, type Code there (Copilot), or paste what the page shows.
type SignIn struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // codex, claude or copilot
	URL     string `json:"url"`
	Code    string `json:"code,omitempty"`
	State   string `json:"state"` // waiting, done, failed or canceled
	Message string `json:"message,omitempty"`
	User    string `json:"user,omitempty"`
	Paste   bool   `json:"paste,omitempty"`   // a pasted code or address finishes it
	Restart bool   `json:"restart,omitempty"` // Paddock must restart to use the account
	Again   bool   `json:"again,omitempty"`   // the account was in the pool already
}

// SignIns signs in to one more subscription account from the app.
type SignIns interface {
	StartSignIn(ctx context.Context, kind string) (*SignIn, error)
	SignInStatus(ctx context.Context, id string) (*SignIn, error)
	PasteSignIn(ctx context.Context, id, text string) (*SignIn, error)
	CancelSignIn(ctx context.Context, id string) error
}

var (
	_ SignIns = (*Live)(nil)
	_ SignIns = (*Mock)(nil)
)

type gatewayError struct{ s string }

func (e *gatewayError) Error() string { return e.s }

// signin sends one /paddock/signin request; out, when not nil, gets the
// answer.
func (l *Live) signin(ctx context.Context, method, path string, body any, out *SignIn) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(l.gateway.Base, "/")+"/paddock/signin"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(b))
		if msg == "" || res.StatusCode == http.StatusNotFound && path == "" {
			msg = fmt.Sprintf("gateway: %s", res.Status)
		}
		return &gatewayError{msg}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (l *Live) StartSignIn(ctx context.Context, kind string) (*SignIn, error) {
	var s SignIn
	return &s, l.signin(ctx, http.MethodPost, "", map[string]string{"kind": kind}, &s)
}

func (l *Live) SignInStatus(ctx context.Context, id string) (*SignIn, error) {
	var s SignIn
	if err := l.signin(ctx, http.MethodGet, "/"+url.PathEscape(id), nil, &s); err != nil {
		return nil, err
	}
	if s.State == "done" {
		l.notify(Change{Kind: "workspace"})
	}
	return &s, nil
}

func (l *Live) PasteSignIn(ctx context.Context, id, text string) (*SignIn, error) {
	var s SignIn
	if err := l.signin(ctx, http.MethodPost, "/"+url.PathEscape(id)+"/paste", map[string]string{"text": text}, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (l *Live) CancelSignIn(ctx context.Context, id string) error {
	return l.signin(ctx, http.MethodDelete, "/"+url.PathEscape(id), nil, nil)
}

// The sample's sign-ins: they wait until something is pasted, which
// signs in to you@example.com. Nothing leaves the app.
var mockSignIns sync.Map // id -> *SignIn

var mockSignInSeq atomic.Int64

func (m *Mock) StartSignIn(ctx context.Context, kind string) (*SignIn, error) {
	// each its own id: a late cancel of an earlier one must not end this
	s := &SignIn{ID: fmt.Sprintf("sample-%s-%d", kind, mockSignInSeq.Add(1)), Kind: kind, State: "waiting", Paste: true}
	switch kind {
	case "codex":
		s.URL = "https://auth.openai.com/oauth/authorize?client_id=app_EMoamEEZ73f0CkXaXp7hrann&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback"
	case "claude":
		s.URL = "https://claude.ai/oauth/authorize?code=true&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%3A54545%2Fcallback"
	case "copilot":
		s.URL, s.Code, s.Paste = "https://github.com/login/device", "WDJB-MJHT", false
	default:
		return nil, &gatewayError{"Paddock can't sign in to " + kind + " accounts"}
	}
	mockSignIns.Store(s.ID, s)
	c := *s
	return &c, nil
}

func (m *Mock) SignInStatus(ctx context.Context, id string) (*SignIn, error) {
	v, ok := mockSignIns.Load(id)
	if !ok {
		return nil, &gatewayError{"no such sign-in"}
	}
	c := *v.(*SignIn)
	return &c, nil
}

func (m *Mock) PasteSignIn(ctx context.Context, id, text string) (*SignIn, error) {
	v, ok := mockSignIns.Load(id)
	if !ok {
		return nil, &gatewayError{"no such sign-in"}
	}
	c := *v.(*SignIn)
	c.State, c.User = "done", "you@example.com"
	mockSignIns.Store(id, &c)
	return &c, nil
}

func (m *Mock) CancelSignIn(ctx context.Context, id string) error {
	if v, ok := mockSignIns.Load(id); ok {
		c := *v.(*SignIn)
		c.State = "canceled"
		mockSignIns.Store(id, &c)
	}
	return nil
}
