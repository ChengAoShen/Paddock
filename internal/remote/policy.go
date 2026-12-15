package remote

import (
	"net/http"
	"regexp"
	"strings"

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
	// exportPath hands a machine's sign-in files over: the Hub's agentd
	// asks a node for one (internal/signinimport); no device may.
	exportPath = regexp.MustCompile(`^/v1/(nodes/.+/)?signins/export`)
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
// A machine's sign-in files are handed over only to the Hub itself: a
// full device adds a node's sign-in to the pool (POST /v1/nodes/{name}/
// signins/import, by the default rule) and the files go from the node to
// the Hub's gateway, never to the device.
func AgentdPolicy(perm pairing.Perm, r *http.Request) bool {
	switch {
	case tunnelPath.MatchString(r.URL.Path), exportPath.MatchString(r.URL.Path):
		return false
	case dirsPath.MatchString(r.URL.Path), invitePath.MatchString(r.URL.Path), r.URL.Path == "/v1/diagnose":
		// …and the Hub's diagnostics (its log, redacted), like the folders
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
// who it is, sets where its own notifications go and asks for bundled
// reads (each checked as its own request would be); the rest (the paired
// devices, who is connected, a pairing offer for another device, a
// device's permission, a revocation) needs full permission. A view or
// approve device cannot bring another device in, even one with less.
func HubPolicy(perm pairing.Perm, r *http.Request) bool {
	switch {
	case r.URL.Path == "/v1/whoami" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		return perm.Allows(pairing.PermView)
	case r.URL.Path == "/v1/push" && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		return perm.Allows(pairing.PermView)
	case r.URL.Path == "/v1/bundle" && r.Method == http.MethodPost:
		return perm.Allows(pairing.PermView)
	}
	return perm.Allows(pairing.PermFull)
}

// GatewayPolicy: what devices may ask of the Hub's gateway. Model
// traffic (/v1/messages, /v1/chat/completions, /v1/responses, search,
// anything under /s/<session>/ or /only/<kind>/) stays on the Hub, where
// the credentials are, whatever the device's permission: no route below
// answers a model request, and none returns a stored key or token (a key
// shows as its last 4 at most). Every device reads the pool's state, its
// routing log and its presets; a device with full permission also manages
// the pool: settings, keyed providers, accounts and sign-ins, which run on
// the Hub. Anything not listed is refused.
func GatewayPolicy(perm pairing.Perm, r *http.Request) bool {
	need, ok := gatewayRoute(r.Method, r.URL.Path)
	return ok && perm.Allows(need)
}

// gatewayRoutes are the gateway's routes open to devices, by method; a
// "{}" segment is one path segment (an id), never "." or "..".
var gatewayRoutes = []struct {
	method, path string
	need         pairing.Perm
}{
	{http.MethodGet, "/healthz", pairing.PermView},
	{http.MethodGet, "/v1/models", pairing.PermView},
	{http.MethodGet, "/models", pairing.PermView},
	{http.MethodGet, "/paddock/status", pairing.PermView},
	{http.MethodGet, "/paddock/routes", pairing.PermView},
	{http.MethodGet, "/paddock/usage/sessions", pairing.PermView},
	{http.MethodGet, "/paddock/presets", pairing.PermView},
	{http.MethodGet, "/paddock/flow", pairing.PermView},
	{http.MethodGet, "/paddock/pool/summary", pairing.PermView},
	// A dry run: nothing is sent upstream, counted or remembered, and the
	// answer names accounts by label (a key's last 4 at most).
	{http.MethodPost, "/paddock/route/try", pairing.PermView},
	// A usage read when the Hub's is old: what the status shows anyway,
	// read sooner (no oftener than every 30 seconds).
	{http.MethodPost, "/paddock/usage/refresh", pairing.PermView},
	// who a vendor's next direct conversation uses (gateway direct.go)
	{http.MethodGet, "/paddock/direct", pairing.PermView},

	{http.MethodPut, "/paddock/settings", pairing.PermFull},
	{http.MethodPost, "/paddock/accounts/rescan", pairing.PermFull},
	{http.MethodPost, "/paddock/accounts/import", pairing.PermFull},
	{http.MethodPut, "/paddock/accounts/own", pairing.PermFull},
	{http.MethodPut, "/paddock/direct/{}/switch", pairing.PermFull},
	{http.MethodDelete, "/paddock/accounts/{}/{}", pairing.PermFull},
	{http.MethodPut, "/paddock/groups/{}", pairing.PermFull},
	{http.MethodDelete, "/paddock/groups/{}", pairing.PermFull},
	{http.MethodGet, "/paddock/routing/export", pairing.PermFull},
	{http.MethodPost, "/paddock/routing/import", pairing.PermFull},
	{http.MethodPost, "/paddock/routing/undo", pairing.PermFull},
	{http.MethodGet, "/paddock/import/external/scan", pairing.PermFull},
	{http.MethodPost, "/paddock/import/external/apply", pairing.PermFull},
	{http.MethodPost, "/paddock/providers", pairing.PermFull},
	{http.MethodPut, "/paddock/providers/{}", pairing.PermFull},
	{http.MethodDelete, "/paddock/providers/{}", pairing.PermFull},
	{http.MethodPost, "/paddock/signin", pairing.PermFull},
	{http.MethodGet, "/paddock/signin/{}", pairing.PermFull},
	{http.MethodPost, "/paddock/signin/{}/paste", pairing.PermFull},
	{http.MethodDelete, "/paddock/signin/{}", pairing.PermFull},
	// sharing the pool on the local network (gateway/poollend.go): who may
	// borrow it is the owner's to see and change
	{http.MethodGet, "/paddock/share", pairing.PermFull},
	{http.MethodPut, "/paddock/share", pairing.PermFull},
	{http.MethodPost, "/paddock/share/offers", pairing.PermFull},
	{http.MethodPut, "/paddock/share/peers/{}", pairing.PermFull},
	{http.MethodDelete, "/paddock/share/peers/{}", pairing.PermFull},
	{http.MethodPost, "/paddock/share/sources", pairing.PermFull},
	{http.MethodPut, "/paddock/share/sources/{}", pairing.PermFull},
	{http.MethodDelete, "/paddock/share/sources/{}", pairing.PermFull},
}

// gatewayRoute is the permission method and path need, ok false for a
// route no device may use.
func gatewayRoute(method, path string) (pairing.Perm, bool) {
	for _, rt := range gatewayRoutes {
		if rt.method == method && pathMatches(rt.path, path) {
			return rt.need, true
		}
	}
	return "", false
}

// pathMatches matches path against pattern segment by segment.
func pathMatches(pattern, path string) bool {
	ps, xs := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(ps) != len(xs) {
		return false
	}
	for i, p := range ps {
		x := xs[i]
		if p == "{}" {
			if x == "" || x == "." || x == ".." {
				return false
			}
			continue
		}
		if p != x {
			return false
		}
	}
	return true
}
