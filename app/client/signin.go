package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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
	// Terminal: the program signs in with its own login command (Login,
	// with Var set to Home), run in a terminal on the Hub's machine; Slash
	// is what to type in it, when it opens the program's own screen.
	Terminal bool     `json:"terminal,omitempty"`
	Program  string   `json:"program,omitempty"`
	Login    []string `json:"login,omitempty"`
	Slash    string   `json:"slash,omitempty"`
	Var      string   `json:"var,omitempty"`
	Home     string   `json:"home,omitempty"`
}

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

// id -> *SignIn
