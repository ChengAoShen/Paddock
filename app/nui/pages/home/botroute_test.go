package home

import (
	"net/url"
	"testing"
)

// With the Secretary Bot off, what was typed goes to the new task as its
// prompt; a route to the Bot's conversation is left alone.
func TestNewTaskRouteCarriesPrompt(t *testing.T) {
	const msg = "fix the login bug & ship it?"
	got := newTaskRoute("/new", msg)
	u, err := url.Parse(got)
	if err != nil || u.Path != "/new" || u.Query().Get("prompt") != msg {
		t.Fatalf("newTaskRoute = %q, want /new with prompt %q", got, msg)
	}
	if got := newTaskRoute("/new", ""); got != "/new" {
		t.Fatalf("empty message: %q", got)
	}
	if got := newTaskRoute("/session/secretary", msg); got != "/session/secretary" {
		t.Fatalf("bot route changed: %q", got)
	}
}
