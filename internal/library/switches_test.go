package library

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/agentcfg"
)

// switchHome is a home with Claude Code and Codex, and a library of two
// servers from before the switches.
func switchHome(t *testing.T) (e agentcfg.Env, claude, codex string) {
	t.Helper()
	e = sandbox(t)
	write(t, filepath.Join(Dir(e), "mcp.json"), `{"servers": {
	  "docs": {"command": "docs-mcp"},
	  "web": {"url": "https://example.com/mcp"}}}`)
	for _, d := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(e.Home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e, filepath.Join(e.Home, ".claude.json"), filepath.Join(e.Home, ".codex", "config.toml")
}

func flip(t *testing.T, e agentcfg.Env, name, agent string, on bool) {
	t.Helper()
	if _, err := SwitchMCP(e, name, agent, on); err != nil {
		t.Fatal(err)
	}
}

func server(t *testing.T, e agentcfg.Env, name string) MCPEntry {
	t.Helper()
	l, err := List(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range l.MCP {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no %q in %+v", name, l.MCP)
	return MCPEntry{}
}

// A library from before the switches is on for every program; off takes a
// server out of that program only, all off keeps it in the library, and on
// puts it back.
func TestSwitchServer(t *testing.T) {
	e, claude, codex := switchHome(t)
	if _, err := SyncPresent(e); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{claude, codex} {
		if s := read(t, f); !strings.Contains(s, "docs-mcp") || !strings.Contains(s, "example.com") {
			t.Fatalf("%s before any switch:\n%s", f, s)
		}
	}
	flip(t, e, "docs", "codex", false)
	if s := read(t, codex); strings.Contains(s, "docs-mcp") || !strings.Contains(s, "example.com") {
		t.Fatalf("codex with docs off:\n%s", s)
	}
	if !strings.Contains(read(t, claude), "docs-mcp") {
		t.Fatal("off for Codex took it out of Claude Code")
	}
	m := server(t, e, "docs")
	if strings.Join(m.Agents, ",") != "claude" || len(m.Missed) != 1 || m.Missed[0] != (Miss{Agent: "codex", Why: "off"}) {
		t.Fatalf("listed as %v %v", m.Agents, m.Missed)
	}
	flip(t, e, "docs", "claude", false)
	if strings.Contains(read(t, claude), "docs-mcp") {
		t.Fatal("still in Claude Code")
	}
	if m := server(t, e, "docs"); len(m.Agents) != 0 || len(m.Missed) != 2 {
		t.Fatalf("all off: %v %v", m.Agents, m.Missed)
	}
	// Another sync does not bring it back.
	if rep, err := SyncPresent(e); err != nil || len(rep.Changes) != 0 {
		t.Fatalf("a sync after: %+v %v", rep, err)
	}
	flip(t, e, "docs", "codex", true)
	flip(t, e, "docs", "claude", true)
	if !strings.Contains(read(t, claude), "docs-mcp") || !strings.Contains(read(t, codex), "docs-mcp") {
		t.Fatal("on did not put it back")
	}
	if _, err := os.Stat(filepath.Join(Dir(e), switchesFile)); err == nil {
		t.Fatal("all on keeps a file")
	}
}

// An entry of the person's own by the server's name stays, on or off.
func TestSwitchKeepsTheirOwn(t *testing.T) {
	e, claude, _ := switchHome(t)
	write(t, claude, `{"mcpServers": {"web": {"type": "http", "url": "https://mine"}}}`)
	if _, err := SyncPresent(e); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		flip(t, e, "web", "claude", on)
		if s := read(t, claude); !strings.Contains(s, "https://mine") || strings.Contains(s, "example.com") {
			t.Fatalf("on=%v:\n%s", on, s)
		}
	}
}

// Off before the first sync never writes it; a removed server forgets its
// switches, so installed again it is on everywhere.
func TestSwitchForgottenOnRemove(t *testing.T) {
	e, claude, _ := switchHome(t)
	flip(t, e, "docs", "claude", false)
	if strings.Contains(read(t, claude), "docs-mcp") {
		t.Fatal("written while off")
	}
	if err := Remove(e, "mcp", "docs"); err != nil {
		t.Fatal(err)
	}
	l, err := Load(Dir(e))
	if err != nil || len(l.Off) != 0 {
		t.Fatalf("switches left: %v %v", l.Off, err)
	}
}

// The switch over the API, its errors, and the variables a server wants
// that this machine lacks.
func TestSwitchAPIAndNeeds(t *testing.T) {
	e, _, codex := switchHome(t)
	write(t, filepath.Join(Dir(e), "mcp.json"), `{"servers": {"docs": {"command": "docs-mcp", "env": {"A": "${DOCS_KEY}", "B": "", "C": "set"}}}}`)
	mux := http.NewServeMux()
	Routes(func() agentcfg.Env { return e })(mux)
	post := func(path, body string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec.Code
	}
	if c := post("/v1/library/mcp/docs/switch", `{"agent":"codex","on":false}`); c != 200 {
		t.Fatalf("switch: %d", c)
	}
	if strings.Contains(read(t, codex), "docs-mcp") {
		t.Fatal("codex has it")
	}
	if c := post("/v1/library/mcp/none/switch", `{"agent":"codex"}`); c != 404 {
		t.Errorf("no such server: %d", c)
	}
	if c := post("/v1/library/mcp/docs/switch", `{"agent":"nobody"}`); c != 404 {
		t.Errorf("no such program: %d", c)
	}
	b, _ := json.Marshal(server(t, e, "docs").NeedsKey)
	if string(b) != `["B","DOCS_KEY"]` {
		t.Errorf("needs %s", b)
	}
}
