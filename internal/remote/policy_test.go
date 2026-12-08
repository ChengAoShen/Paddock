package remote

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"paddock/internal/pairing"
)

// What each permission may ask of agentd's API, for the routes a remote
// device uses beyond reading and prompting.
func TestAgentdPolicy(t *testing.T) {
	perms := []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull}
	for _, tc := range []struct {
		method, path string
		need         pairing.Perm
	}{
		{"GET", "/v1/agents", pairing.PermView},
		{"GET", "/v1/nodes", pairing.PermView},
		{"POST", "/v1/approvals/a1", pairing.PermApprove},
		{"POST", "/v1/sessions/s1/prompt", pairing.PermFull},
		// Installing an agent program, on the Hub or on a node of it.
		{"POST", "/v1/agents/codex/install", pairing.PermFull},
		{"GET", "/v1/agents/codex/install", pairing.PermView},
		{"POST", "/v1/nodes/gpu/agents/codex/install", pairing.PermFull},
		{"GET", "/v1/nodes/gpu/agents/codex/install", pairing.PermView},
	} {
		for _, p := range perms {
			r := httptest.NewRequest(tc.method, "http://agentd"+tc.path, http.NoBody)
			if got, want := AgentdPolicy(p, r), p.Allows(tc.need); got != want {
				t.Errorf("%s %s as %s: allowed %v, want %v", tc.method, tc.path, p, got, want)
			}
		}
	}
}
