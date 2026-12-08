package remote

import (
	"net/http"
	"regexp"

	"paddock/internal/pairing"
)

// Policy decides whether a device with perm may make a request.
type Policy func(perm pairing.Perm, r *http.Request) bool

var (
	approvalPath = regexp.MustCompile(`^/v1/approvals/[^/]+$`)
	termWSPath   = regexp.MustCompile(`^/v1/sessions/[^/]+/terminals/[^/]+/ws$`)
	tunnelPath   = regexp.MustCompile(`^/v1/nodes/.+/tunnel/?$`)
	framePath    = regexp.MustCompile(`^/v1/browser/tabs/.+/frame/?$`)
	dirsPath     = regexp.MustCompile(`^/v1/(nodes/.+/)?dirs/?$`)
	invitePath   = regexp.MustCompile(`^/v1/nodes/invite/?$`)
)

// AgentdPolicy: view-only devices read; approve devices also answer
// approvals; full devices do everything (start tasks, prompt, stop,
// restore, upload, type into terminals). Attaching to a terminal is a GET
// that types and may start programs, so it needs full permission unless
// it only watches (readonly=1). The tunnel to a node's ports is the
// Hub's own: devices forward ports through the forward service, where the
// forwarding policy is (CheckForward). The Hub's browser shows its status
// and small pictures of its tabs to every device; its remote viewer, and
// what changes it, need full permission. Listing a machine's folders (the
// project picker) needs full permission too: only who can start agents
// there needs to see them. So does where machines join the Hub (a
// desktop asks before it offers to run agents for it), as does an invite.
func AgentdPolicy(perm pairing.Perm, r *http.Request) bool {
	switch {
	case tunnelPath.MatchString(r.URL.Path):
		return false
	case dirsPath.MatchString(r.URL.Path), invitePath.MatchString(r.URL.Path):
		return perm.Allows(pairing.PermFull)
	case framePath.MatchString(r.URL.Path):
		// The remote viewer of the Hub's browser: a GET that shows a
		// signed-in page whole, with the input that goes with it.
		return perm.Allows(pairing.PermFull)
	case termWSPath.MatchString(r.URL.Path):
		if q := r.URL.Query().Get("readonly"); q == "1" || q == "true" {
			return perm.Allows(pairing.PermView)
		}
		return perm.Allows(pairing.PermFull)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		return perm.Allows(pairing.PermView)
	case r.Method == http.MethodPost && approvalPath.MatchString(r.URL.Path):
		return perm.Allows(pairing.PermApprove)
	default:
		return perm.Allows(pairing.PermFull)
	}
}

// HubPolicy is for the Hub's own API (service "hub"): every device reads
// who it is and sets where its own notifications go; the rest (the paired
// devices, who is connected, a pairing offer for another device, a
// device's permission, a revocation) needs full permission. A view or
// approve device cannot bring another device in, even one with less.
func HubPolicy(perm pairing.Perm, r *http.Request) bool {
	switch {
	case r.URL.Path == "/v1/whoami" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		return perm.Allows(pairing.PermView)
	case r.URL.Path == "/v1/push" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		return perm.Allows(pairing.PermView)
	}
	return perm.Allows(pairing.PermFull)
}

// GatewayPolicy exposes status only: model traffic stays on the Hub, where
// the credentials are, whatever the device's permission.
func GatewayPolicy(perm pairing.Perm, r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	switch r.URL.Path {
	case "/paddock/status", "/v1/models", "/models", "/healthz":
		return perm.Allows(pairing.PermView)
	}
	return false
}
