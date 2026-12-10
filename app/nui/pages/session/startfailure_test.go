package session

import (
	"testing"

	"paddock/app/client"
)

// A conversation whose agent failed to start says why, not "Send the
// first prompt below" (a tester's Codex on Windows): for a session
// failed or ended by itself with its reason, nothing else.
func TestStartFailure(t *testing.T) {
	for _, c := range []struct {
		a    client.Agent
		want string
	}{
		{client.Agent{Status: client.StatusError, Error: "exec: \"codex-acp\": executable file not found in %PATH%"}, "exec: \"codex-acp\": executable file not found in %PATH%"},
		{client.Agent{Status: client.StatusStopped, Error: " agent exited "}, "agent exited"},
		{client.Agent{Status: client.StatusIdle, Error: "old"}, ""},
		{client.Agent{Status: client.StatusStopped}, ""},
	} {
		if got := startFailure(c.a); got != c.want {
			t.Errorf("%+v: %q, want %q", c.a, got, c.want)
		}
	}
}
