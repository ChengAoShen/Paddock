package agentd

import (
	"context"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// What the matrix found about programs that cannot take everything a
// session offers: Codewhale refuses MCP servers, OpenClaw only bridges to
// its own gateway, Droid and Qoder need their own sign-in.
func TestCatalogCaps(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // nothing installed
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	get := func(id string) Agent {
		a, ok := r.Get(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		return a
	}
	if !get("codewhale").NoMCP || get("opencode").NoMCP {
		t.Error("NoMCP: only Codewhale")
	}
	if !get("openclaw").GatewayOnly || get("goose").GatewayOnly {
		t.Error("GatewayOnly: only OpenClaw")
	}
	for _, id := range []string{"droid", "qoder"} {
		if get(id).SignIn == "" {
			t.Errorf("%s: no sign-in need", id)
		}
	}
	// Pi without pi-acp installed: npx, pinned.
	if p := get("pi"); p.Command != "npx" || !strings.HasPrefix(strings.Join(p.Args, " "), "-y pi-acp@") {
		t.Errorf("pi: %s %v", p.Command, p.Args)
	}
}

// An installed pi-acp is run as it is, not fetched with npx.
func TestPiUsesInstalledAdapter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "pi-acp")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := r.Get("pi"); p.Command != bin || len(p.Args) != 0 || p.Needs != "pi" {
		t.Fatalf("pi: %s %v needs %q", p.Command, p.Args, p.Needs)
	}
}

// Goose asks before changes in its approve mode, not its auto one.
func TestGooseModes(t *testing.T) {
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g, _ := r.Get("goose")
	avail := []acp.SessionMode{{ID: "auto", Name: "auto"}, {ID: "approve", Name: "approve"}, {ID: "smart_approve", Name: "smart_approve"}}
	if got := agentModeFor(g, ModeAsk, avail); got != "approve" {
		t.Fatalf("ask = %q", got)
	}
	if got := agentModeFor(g, ModePlan, avail); got != "approve" {
		t.Fatalf("plan = %q", got)
	}
}

type mcpExt struct{}

func (mcpExt) MCPServers(Meta) []acp.McpServer {
	return []acp.McpServer{{Name: "paddock", Command: "/bin/true"}}
}
func (mcpExt) Event(Event)                {}
func (mcpExt) PromptPrefix(string) string { return "" }
func (mcpExt) Routes(*http.ServeMux)      {}

func TestNoMCPAgentGetsNone(t *testing.T) {
	m := newManager(t)
	m.Extend(mcpExt{})
	m.reg.Add(Agent{ID: "whale", Name: "Whale", Command: "whale", NoMCP: true})
	if got := m.mcpServers(Meta{Agent: "fake"}); len(got) != 1 {
		t.Fatalf("fake: %v", got)
	}
	if got := m.mcpServers(Meta{Agent: "whale", MCP: []acp.McpServer{{Name: "x", Command: "/bin/true"}}}); len(got) != 0 {
		t.Fatalf("whale: %v", got)
	}
}

// A signed-out agent that never answers authenticate (Qoder CLI) fails in
// bounded time, and the error names the sign-in it needs.
func TestSignInHangFailsWithHint(t *testing.T) {
	old := authTimeout
	authTimeout = 500 * time.Millisecond
	defer func() { authTimeout = old }()
	m := newManager(t)
	fake, _ := m.reg.Get("fake")
	fake.ID, fake.Name, fake.SignIn = "q", "Q", "a Q account"
	fake.Env = maps.Clone(fake.Env)
	fake.Env[acptest.AuthHangEnv] = "1"
	m.reg.Add(fake)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	meta, err := m.Create(ctx, CreateRequest{Agent: "q", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for e := range ch {
		if e.Kind == EventError {
			if s := string(e.Data); !strings.Contains(s, "did not finish signing in") || !strings.Contains(s, "needs a Q account") {
				t.Fatalf("error: %s", s)
			}
			return
		}
	}
	t.Fatal("no error before the deadline")
}

func TestGatewayOnlyAgentRefusesSessions(t *testing.T) {
	m := newManager(t)
	m.reg.Add(Agent{ID: "claw", Name: "Claw", Command: "claw", GatewayOnly: true})
	_, err := m.Create(context.Background(), CreateRequest{Agent: "claw", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "own gateway") {
		t.Fatalf("err = %v", err)
	}
}
