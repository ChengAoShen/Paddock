package library

import (
	"path/filepath"
	"strings"
	"testing"
)

// The listing says which agents the last sync gave each thing to, and
// never shows a literal secret.
func TestListAgentsAndMasks(t *testing.T) {
	e := sandbox(t)
	lib := filepath.Join(e.Paddock, "library")
	write(t, filepath.Join(lib, "AGENTS.md"), "Use tabs.\n")
	write(t, filepath.Join(lib, "mcp.json"), `{"servers": {
    "docs": {"command": "npx", "args": ["-y", "docs-mcp"], "env": {"TOKEN": "sk-live-123", "HOME_REF": "${HOME}"}},
    "web": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer t0ken", "X-Ref": "Bearer ${WEB_TOKEN}"}}
  }}`)
	write(t, filepath.Join(lib, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Reviews.\n---\n")
	l, err := Load(lib)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(e, l, agents("claude", "pi"), false); err != nil {
		t.Fatal(err)
	}
	ls, err := List(e)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ls.MCP[0].Agents, ","); got != "claude" { // Pi takes no MCP servers
		t.Errorf("docs given to %q", got)
	}
	if got := strings.Join(ls.Skills[0].Agents, ","); got != "claude,pi" {
		t.Errorf("review given to %q", got)
	}
	if got := strings.Join(ls.InstructionsIn, ","); got != "claude,pi" {
		t.Errorf("instructions in %q", got)
	}
	docs, web := ls.MCP[0].Server, ls.MCP[1].Server
	if docs.Env["TOKEN"] != Masked || docs.Env["HOME_REF"] != "${HOME}" || web.Headers["Authorization"] != Masked || web.Headers["X-Ref"] != "Bearer ${WEB_TOKEN}" {
		t.Errorf("not masked: %+v %+v", docs, web)
	}
	if strings.Contains(ls.MCP[0].Runs, "sk-live") {
		t.Errorf("runs shows the secret: %s", ls.MCP[0].Runs)
	}
	// the library itself keeps the real value
	if l2, _ := Load(lib); l2.Servers["docs"].Env["TOKEN"] != "sk-live-123" {
		t.Error("the library lost its value")
	}
}
