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
	// The Hub's tunnel to a node's ports is not for devices at all.
	for _, p := range perms {
		for _, m := range []string{"GET", "POST"} {
			if AgentdPolicy(p, httptest.NewRequest(m, "http://agentd/v1/nodes/gpu/tunnel?port=3000", http.NoBody)) {
				t.Errorf("%s the node tunnel as %s: allowed", m, p)
			}
		}
	}
	for _, tc := range []struct {
		method, path string
		need         pairing.Perm
	}{
		{"GET", "/v1/agents", pairing.PermView},
		{"GET", "/v1/nodes", pairing.PermView},
		{"POST", "/v1/approvals/a1", pairing.PermApprove},
		{"POST", "/v1/sessions/s1/prompt", pairing.PermFull},
		// A session's background tasks are seen by all; stopping one, or
		// its goal, is like prompting it.
		{"GET", "/v1/sessions/s1/tasks", pairing.PermView},
		{"POST", "/v1/sessions/s1/tasks/t1/stop", pairing.PermFull},
		{"POST", "/v1/sessions/s1/goal", pairing.PermFull},
		// Installing an agent program, on the Hub or on a node of it.
		{"POST", "/v1/agents/codex/install", pairing.PermFull},
		{"GET", "/v1/agents/codex/install", pairing.PermView},
		{"POST", "/v1/nodes/gpu/agents/codex/install", pairing.PermFull},
		{"GET", "/v1/nodes/gpu/agents/codex/install", pairing.PermView},
		// The Hub's browser: seen by all, used by full devices only.
		{"GET", "/v1/browser", pairing.PermView},
		{"GET", "/v1/browser/tabs/T1/shot", pairing.PermView},
		{"POST", "/v1/browser/open", pairing.PermFull},
		{"PUT", "/v1/browser/settings", pairing.PermFull},
		{"POST", "/v1/browser/tabs/T1/activate", pairing.PermFull},
		{"GET", "/v1/browser/tabs/T1/frame", pairing.PermFull},
		{"GET", "/v1/browser/tabs/T1/frame/", pairing.PermFull},
		{"POST", "/v1/browser/tabs/T1/input", pairing.PermFull},
		// A machine's folders, for the project picker: full devices only.
		{"GET", "/v1/dirs?path=~/Projects", pairing.PermFull},
		{"GET", "/v1/dirs/", pairing.PermFull},
		{"GET", "/v1/nodes/gpu/dirs?path=", pairing.PermFull},
		{"GET", "/v1/nodes/a%2Fb/dirs", pairing.PermFull},
		// This computer joining the Hub as a node.
		{"GET", "/v1/nodes/invite", pairing.PermFull},
		{"POST", "/v1/nodes/invite", pairing.PermFull},
		{"DELETE", "/v1/nodes/desk?stop=1", pairing.PermFull},
	} {
		for _, p := range perms {
			r := httptest.NewRequest(tc.method, "http://agentd"+tc.path, http.NoBody)
			if got, want := AgentdPolicy(p, r), p.Allows(tc.need); got != want {
				t.Errorf("%s %s as %s: allowed %v, want %v", tc.method, tc.path, p, got, want)
			}
		}
	}
}

// The Hub's own API: every device reads who it is and sets its pushes;
// pairing another device, and managing the paired ones, needs full.
func TestHubPolicy(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		need         pairing.Perm
	}{
		{"GET", "/v1/whoami", pairing.PermView},
		{"PUT", "/v1/push", pairing.PermView},
		{"DELETE", "/v1/push", pairing.PermView},
		{"GET", "/v1/devices", pairing.PermFull},
		{"GET", "/v1/sessions", pairing.PermFull},
		{"POST", "/v1/offers", pairing.PermFull},
		{"PUT", "/v1/devices/ABCD/perm", pairing.PermFull},
		{"POST", "/v1/devices/ABCD/revoke", pairing.PermFull},
		{"POST", "/v1/whoami", pairing.PermFull},
	} {
		for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull} {
			r := httptest.NewRequest(tc.method, "http://hub"+tc.path, http.NoBody)
			if got, want := HubPolicy(p, r), p.Allows(tc.need); got != want {
				t.Errorf("%s %s as %s: allowed %v, want %v", tc.method, tc.path, p, got, want)
			}
		}
	}
}
