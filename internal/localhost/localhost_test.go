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

	"paddock/internal/hubserve"
	"paddock/internal/poollend"
	"paddock/internal/team"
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
		{ad, "GET", "/v1/snapshot", ""},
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

// `paddock hub --all`: the whole Hub in one process, the devices' Hub
// on the agentd and gateway started beside it. A second start uses what
// serves (and starts nothing); one part alone, Strict, says its port is
// taken.
func TestWholeHubInOneProcess(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	gw, ad, dev := freeAddr(t), freeAddr(t), freeAddr(t)
	cfg := `{"listen": "` + gw + `", "discover": false, "providers": [{"id":"antigravity","kind":"antigravity","disabled":true},{"id":"gemini-cli","kind":"gemini-cli","disabled":true}]}`
	if err := os.WriteFile(filepath.Join(home, "gateway.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var served []Part
	s, err := Start(Options{Parts: All, Agentd: ad, HubOptions: hubserve.Options{Listen: dev},
		Serving: func(p Part, addr string) { served = append(served, p) }})
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			s.Close()
		}
	}()
	if !s.Gateway || !s.Agentd || s.Hub == nil || s.Manager == nil {
		t.Fatalf("started gateway %v agentd %v hub %v", s.Gateway, s.Agentd, s.Hub != nil)
	}
	if len(served) != 3 || served[2] != Hub {
		t.Fatalf("served %v, want gateway, agentd, hub", served)
	}
	// The parts reach each other in-process: the devices' Hub reads the
	// team layer (Needs-You) and hears the sharing switch without loopback.
	if team.Local(ad) == nil || !poollend.SwitchedHere() {
		t.Fatalf("in-process: team %v, switch here %v", team.Local(ad) != nil, poollend.SwitchedHere())
	}
	defer func() {
		if team.Local(ad) != nil {
			t.Error("the team layer is still registered after Close")
		}
	}()
	for _, a := range []string{gw, ad, dev} {
		c, err := net.DialTimeout("tcp", a, time.Second)
		if err != nil {
			t.Fatalf("%s: %v", a, err)
		}
		c.Close()
	}
	// a development copy on other ports takes no dial-in port
	if (Options{Agentd: ad}).nodesListen() != "" || (Options{Agentd: "127.0.0.1:3536"}).nodesListen() != ":3538" ||
		(Options{Agentd: "127.0.0.1:3536", NodesListen: "off"}).nodesListen() != "" {
		t.Fatal("dial-in address")
	}
	again, err := Start(Options{Parts: All, Agentd: ad, HubOptions: hubserve.Options{Listen: freeAddr(t)}})
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if again.Gateway || again.Agentd || again.Hub != nil {
		t.Fatalf("again started gateway %v agentd %v hub %v", again.Gateway, again.Agentd, again.Hub != nil)
	}
	if _, err := Start(Options{Parts: Gateway, Strict: true}); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("strict gateway: %v", err)
	}
	s.Close()
	closed = true
}
