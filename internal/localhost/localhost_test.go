package localhost

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// The services the desktop app hosts itself serve every route the app's
// pages call, as `paddock agentd` and `paddock gateway` do: the workflow
// engine's rules, review, the idle stop, cleaning worktrees, renaming a
// deliverable, the allowance holds and drop, own sign-ins. A route the
// mux does not know answers 404 "404 page not found"; one it knows may
// still refuse the request (no such team, a bad body), which is fine here.
func TestAppHostedRoutes(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the gateway, agentd and the workflow engine")
	}
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", home) // no sign-ins of this machine
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	gw, ad := freeAddr(t), freeAddr(t)
	cfg := `{"listen": "` + gw + `", "providers": [{"id":"antigravity","kind":"antigravity","disabled":true},{"id":"gemini-cli","kind":"gemini-cli","disabled":true}]}`
	if err := os.WriteFile(filepath.Join(home, "gateway.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Start(Options{Agentd: ad})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.Gateway || !s.Agentd {
		t.Fatalf("started gateway %v agentd %v", s.Gateway, s.Agentd)
	}
	routes := []struct{ base, method, path, body string }{
		{ad, "GET", "/v1/workflows", ""},
		{ad, "GET", "/v1/workflows/rules", ""},
		{ad, "POST", "/v1/workflows/rules/nope/run", "{}"},
		{ad, "GET", "/v1/workflows/runs", ""},
		{ad, "GET", "/v1/reclaim", ""},
		{ad, "PUT", "/v1/reclaim", `{"idle_minutes":30}`},
		{ad, "POST", "/v1/teams/nope/worktrees/clean", `{"dry_run":true}`},
		{ad, "GET", "/v1/deliverables", ""},
		{ad, "PATCH", "/v1/deliverables/nope", `{"label":"x"}`},
		{ad, "POST", "/v1/sessions/nope/review", "{}"},
		{ad, "PUT", "/v1/sessions/nope/review-rule", "{}"},
		{ad, "GET", "/v1/rules", ""},
		{ad, "GET", "/v1/teams", ""},
		{ad, "GET", "/v1/library", ""},
		{gw, "GET", "/paddock/status", ""},
		{gw, "GET", "/paddock/holds", ""},
		{gw, "POST", "/paddock/sessions/nope/drop", ""},
		{gw, "PUT", "/paddock/accounts/own", `{"kind":"codex","pooled":false}`},
	}
	c := &http.Client{Timeout: 10 * time.Second}
	for _, r := range routes {
		req, _ := http.NewRequest(r.method, "http://"+r.base+r.path, strings.NewReader(r.body))
		req.Header.Set("Content-Type", "application/json")
		res, err := c.Do(req)
		if err != nil {
			t.Errorf("%s %s: %v", r.method, r.path, err)
			continue
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound && strings.Contains(string(b), "404 page not found") ||
			res.StatusCode == http.StatusMethodNotAllowed {
			t.Errorf("%s %s: the app-hosted Hub does not serve it (%d %s)", r.method, r.path, res.StatusCode, strings.TrimSpace(string(b)))
		}
	}
}
