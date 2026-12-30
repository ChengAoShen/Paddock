package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"paddock/internal/pairing"
)

// What each permission may ask of agentd's API, for the routes a remote
// device uses beyond reading and prompting.
func TestAgentdPolicy(t *testing.T) {
	perms := []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull}
	// The Hub's tunnel to a node's ports is not for devices at all, nor
	// are a machine's sign-in files.
	for _, p := range perms {
		for _, m := range []string{"GET", "POST"} {
			for _, path := range []string{"/v1/nodes/gpu/tunnel?port=3000", "/v1/signins/export", "/v1/signins/export/",
				"/v1/nodes/gpu/signins/export"} {
				if AgentdPolicy(p, httptest.NewRequest(m, "http://agentd"+path, http.NoBody)) {
					t.Errorf("%s %s as %s: allowed", m, path, p)
				}
			}
		}
	}
	for _, tc := range []struct {
		method, path string
		need         pairing.Perm
	}{
		{"GET", "/v1/agents", pairing.PermView},
		{"GET", "/v1/nodes", pairing.PermView},
		// The board's reads: teams and the snapshot every page reads
		// (internal/team/snapshot.go) are seen by every device.
		{"GET", "/v1/teams", pairing.PermView},
		{"GET", "/v1/snapshot", pairing.PermView},
		{"HEAD", "/v1/snapshot", pairing.PermView},
		{"POST", "/v1/teams", pairing.PermFull},
		{"POST", "/v1/snapshot", pairing.PermFull},
		{"POST", "/v1/approvals/a1", pairing.PermApprove},
		{"POST", "/v1/attention/seen", pairing.PermApprove},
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
		{"POST", "/v1/browser/stop", pairing.PermFull},
		{"POST", "/v1/browser/resume", pairing.PermFull},
		{"POST", "/v1/browser/extension/install", pairing.PermFull},
		{"POST", "/v1/reclaim/sleep-all", pairing.PermFull},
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
		// The sign-ins found on the machines, and adding one to the pool.
		{"GET", "/v1/signins", pairing.PermView},
		{"POST", "/v1/nodes/gpu/signins/import", pairing.PermFull},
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

// The gateway: every device reads the pool; full devices manage it; no
// device ever gets model traffic, whatever path leads to it.
func TestGatewayPolicy(t *testing.T) {
	const never = pairing.Perm("never")
	for _, tc := range []struct {
		method, path string
		need         pairing.Perm
	}{
		// Reading: every device.
		{"GET", "/healthz", pairing.PermView},
		{"GET", "/v1/models", pairing.PermView},
		{"GET", "/models", pairing.PermView},
		{"GET", "/paddock/status", pairing.PermView},
		{"GET", "/paddock/routes", pairing.PermView},
		{"GET", "/paddock/usage/sessions?session=s1", pairing.PermView},
		{"GET", "/paddock/presets", pairing.PermView},
		{"GET", "/paddock/flow", pairing.PermView},
		{"POST", "/paddock/route/try", pairing.PermView},
		{"POST", "/paddock/usage/refresh", pairing.PermView},
		{"GET", "/paddock/usage/refresh", never},
		{"GET", "/paddock/route/try", never},
		{"PUT", "/paddock/route/try", never},
		{"POST", "/paddock/flow", never},
		{"GET", "/paddock/flow/x", never},
		{"PUT", "/paddock/groups/g1", pairing.PermFull},
		{"DELETE", "/paddock/groups/g1", pairing.PermFull},
		{"GET", "/paddock/groups/g1", never},
		{"POST", "/paddock/groups/g1", never},
		{"GET", "/paddock/groups", never},
		{"PUT", "/paddock/groups/", never},
		{"PUT", "/paddock/groups/..", never},
		{"DELETE", "/paddock/groups/a/b", never},
		{"GET", "/paddock/routing/export", pairing.PermFull},
		{"POST", "/paddock/routing/export", never},
		{"POST", "/paddock/routing/import", pairing.PermFull},
		{"GET", "/paddock/routing/import", never},
		{"POST", "/paddock/routing/undo", pairing.PermFull},
		{"GET", "/paddock/routing/undo", never},
		{"GET", "/paddock/routing", never},
		{"POST", "/paddock/routing/undo/x", never},
		{"POST", "/s/sess1/paddock/route/try", never},
		{"GET", "/only/claude/paddock/routing/export", never},
		// Managing the pool: full devices.
		{"PUT", "/paddock/settings", pairing.PermFull},
		{"POST", "/paddock/accounts/rescan", pairing.PermFull},
		{"POST", "/paddock/accounts/import", pairing.PermFull},
		{"PUT", "/paddock/accounts/own", pairing.PermFull},
		{"GET", "/paddock/accounts/own", never},
		{"GET", "/paddock/accounts/import", never},
		{"POST", "/paddock/accounts/import/x", never},
		{"DELETE", "/paddock/accounts/claude/abc123", pairing.PermFull},
		{"POST", "/paddock/providers", pairing.PermFull},
		{"PUT", "/paddock/providers/zhipu-coding", pairing.PermFull},
		{"DELETE", "/paddock/providers/zhipu-coding", pairing.PermFull},
		{"POST", "/paddock/signin", pairing.PermFull},
		{"GET", "/paddock/signin/AbC_123", pairing.PermFull},
		{"POST", "/paddock/signin/AbC_123/paste", pairing.PermFull},
		{"DELETE", "/paddock/signin/AbC_123", pairing.PermFull},
		// Model traffic: nobody but the Hub.
		{"POST", "/v1/messages", never},
		{"POST", "/messages", never},
		{"POST", "/v1/messages/count_tokens", never},
		{"POST", "/v1/chat/completions", never},
		{"POST", "/chat/completions", never},
		{"POST", "/v1/responses", never},
		{"GET", "/v1/responses", never},
		{"POST", "/v1/alpha/search", never},
		{"POST", "/alpha/search", never},
		{"POST", "/v1beta/models/gemini-2.5-pro:generateContent", never},
		{"GET", "/v1beta/models", never},
		// ...nor under a session's or a kind's prefix, even for a route
		// that is open without one.
		{"POST", "/s/sess1/v1/messages", never},
		{"GET", "/s/sess1/paddock/status", never},
		{"POST", "/only/claude/v1/messages", never},
		{"POST", "/only/claude/paddock/providers", never},
		// Look-alikes.
		{"POST", "/paddock/providers/../../v1/messages", never},
		{"PUT", "/paddock/providers/..", never},
		{"PUT", "/paddock/providers/.", never},
		{"PUT", "/paddock/providers/", never},
		{"PUT", "/paddock/providers/a/b", never},
		{"DELETE", "/paddock/accounts/claude/..", never},
		{"DELETE", "/paddock/accounts//x", never},
		{"GET", "/paddock/status/", never},
		{"GET", "//paddock/status", never},
		{"GET", "/paddock/status/../../v1/messages", never},
		{"POST", "/paddock/signin/x/paste/more", never},
		// Methods a route does not have.
		{"POST", "/paddock/status", never},
		{"HEAD", "/paddock/status", never},
		{"GET", "/paddock/settings", never},
		{"GET", "/paddock/providers", never},
		{"PATCH", "/paddock/providers/x", never},
	} {
		for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull} {
			r := httptest.NewRequest(tc.method, "http://gateway"+tc.path, http.NoBody)
			want := tc.need != never && p.Allows(tc.need)
			if got := GatewayPolicy(p, r); got != want {
				t.Errorf("%s %s as %s: allowed %v, want %v", tc.method, tc.path, p, got, want)
			}
		}
	}
	// A path that decodes to one with slashes is no single segment.
	r := httptest.NewRequest("DELETE", "http://gateway/paddock/providers/a%2F..%2F..%2Fv1%2Fmessages", http.NoBody)
	if GatewayPolicy(pairing.PermFull, r) {
		t.Errorf("an encoded slash in an id: allowed (path %q)", r.URL.Path)
	}
}

// The refusal says what is refused and why, with a code to go by.
func TestRefusal(t *testing.T) {
	gw := httpService{need: pairing.PermView, policy: GatewayPolicy}
	for _, tc := range []struct {
		perm         pairing.Perm
		method, path string
		code, says   string
	}{
		{pairing.PermApprove, "POST", "/paddock/providers", "needs_full", "needs full permission on this Hub, and this device has approve"},
		{pairing.PermFull, "POST", "/v1/messages", RefusedHubOnly, "only the Hub itself may POST /v1/messages"},
		{pairing.PermView, "POST", "/s/x/v1/chat/completions", RefusedHubOnly, "model requests"},
		{pairing.PermFull, "PUT", "/paddock/settings", "", ""},
	} {
		code, msg := refusal(gw, tc.perm, httptest.NewRequest(tc.method, "http://gateway"+tc.path, http.NoBody))
		if code != tc.code || !strings.Contains(msg, tc.says) {
			t.Errorf("%s %s as %s: %q %q", tc.method, tc.path, tc.perm, code, msg)
		}
	}
	ag := httpService{need: pairing.PermView, policy: AgentdPolicy}
	if code, msg := refusal(ag, pairing.PermView, httptest.NewRequest("POST", "http://agentd/v1/approvals/a1", http.NoBody)); code != "needs_approve" || !strings.Contains(msg, "has view") {
		t.Errorf("approval as view: %q %q", code, msg)
	}
}
