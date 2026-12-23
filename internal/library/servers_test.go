package library

import (
	"os"
	"path/filepath"
	"testing"
)

// The servers a program starts on, read from Claude Code's JSON and
// Codex's TOML, tell an entry changed from one left alone.
func TestServersIn(t *testing.T) {
	dir := t.TempDir()
	read := func(name, text string, key ...string) map[string]string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := ServersIn(path, key)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	a := read("a.json", `{"numStartups": 3, "mcpServers": {"gh": {"command": "gh"}, "x": {"url": "https://x"}}}`, "mcpServers")
	b := read("b.json", `{"numStartups": 4, "mcpServers": {"x": {"url": "https://x"}, "gh": {"command": "gh", "args": ["-v"]}}}`, "mcpServers")
	if len(a) != 2 || a["x"] != b["x"] || a["gh"] == b["gh"] {
		t.Errorf("json: %v %v", a, b)
	}
	c := read("config.toml", "model = \"o3\"\n\n[mcp_servers.excalidraw]\ncommand = \"npx\"\nargs = [\"excalidraw-mcp\"]\n", "mcp_servers")
	if len(c) != 1 || c["excalidraw"] == "" {
		t.Errorf("toml: %v", c)
	}
	if got, err := ServersIn(filepath.Join(dir, "none.json"), []string{"mcpServers"}); err != nil || len(got) != 0 {
		t.Errorf("missing file: %v %v", got, err)
	}
}
