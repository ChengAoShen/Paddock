package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/agentcfg"
)

// sandbox is an empty home: nothing here touches the real one.
func sandbox(t *testing.T) agentcfg.Env {
	t.Helper()
	h := t.TempDir()
	return agentcfg.Env{GOOS: "darwin", Home: h, Paddock: filepath.Join(h, ".config", "paddock"),
		Getenv:   func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") }}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return string(b)
}

func agents(ids ...string) []*agentcfg.Agent {
	var out []*agentcfg.Agent
	for _, id := range ids {
		out = append(out, agentcfg.Find(id))
	}
	return out
}

func TestSync(t *testing.T) {
	e := sandbox(t)
	lib := filepath.Join(e.Paddock, "library")
	write(t, filepath.Join(lib, "AGENTS.md"), "Use tabs.\n")
	write(t, filepath.Join(lib, "mcp.json"), `{
  // comments are fine
  "servers": {
    "docs": {"command": "npx", "args": ["-y", "docs-mcp"], "env": {"TOKEN": "x"}},
    "web": {"url": "https://example.com/mcp", "headers": {"Authorization": "Bearer t"}}
  }
}`)
	write(t, filepath.Join(lib, "skills", "review", "SKILL.md"), "---\nname: review\n---\n")
	// the user's own files and a server of their own by a library name
	write(t, filepath.Join(e.Home, ".claude", "CLAUDE.md"), "# Mine\n")
	write(t, filepath.Join(e.Home, ".claude.json"), "{\n  \"mcpServers\": {\n    \"web\": {\"type\": \"http\", \"url\": \"https://mine\"}\n  }\n}\n")
	write(t, filepath.Join(e.Home, ".codex", "config.toml"), "model = \"gpt-5.5\"\n")

	l, err := Load(lib)
	if err != nil {
		t.Fatal(err)
	}
	all := agents("claude", "codex", "gemini", "opencode", "goose", "crush", "kimi", "copilot")
	dry, err := Sync(e, l, all, true)
	if err != nil || len(dry.Changes) == 0 {
		t.Fatal(err, dry)
	}
	if read(t, filepath.Join(e.Home, ".claude", "CLAUDE.md")) != "# Mine\n" {
		t.Fatal("dry run wrote")
	}
	r, err := Sync(e, l, all, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], `"web"`) {
		t.Fatalf("problems: %v", r.Problems)
	}
	claudeMD := read(t, filepath.Join(e.Home, ".claude", "CLAUDE.md"))
	if !strings.HasPrefix(claudeMD, "# Mine\n\n"+blockBegin+"\nUse tabs.\n"+blockEnd) {
		t.Fatal(claudeMD)
	}
	cj := read(t, filepath.Join(e.Home, ".claude.json"))
	if !strings.Contains(cj, `"https://mine"`) || !strings.Contains(cj, `"docs-mcp"`) {
		t.Fatal(cj)
	}
	codex := read(t, filepath.Join(e.Home, ".codex", "config.toml"))
	for _, s := range []string{"[mcp_servers.docs]", `command = "npx"`, `env = { TOKEN = "x" }`, "[mcp_servers.web]", `http_headers = { Authorization = "Bearer t" }`} {
		if !strings.Contains(codex, s) {
			t.Fatalf("missing %q:\n%s", s, codex)
		}
	}
	if g := read(t, filepath.Join(e.Home, ".gemini", "settings.json")); !strings.Contains(g, `"httpUrl": "https://example.com/mcp"`) {
		t.Fatal(g)
	}
	if o := read(t, filepath.Join(e.Home, ".config", "opencode", "opencode.json")); !strings.Contains(o, `"servers"`) || !strings.Contains(o, `"local"`) {
		t.Fatal(o)
	}
	if y := read(t, filepath.Join(e.Home, ".config", "goose", "config.yaml")); !strings.Contains(y, "extensions:\n  docs:\n") || !strings.Contains(y, "type: streamable_http") {
		t.Fatal(y)
	}
	if tg, _ := os.Readlink(filepath.Join(e.Home, ".claude", "skills", "review")); tg != filepath.Join(lib, "skills", "review") {
		t.Fatal(tg)
	}
	// OpenCode and Crush read Claude Code's skills: none of their own
	if _, err := os.Lstat(filepath.Join(e.Home, ".config", "opencode", "skills", "review")); err == nil {
		t.Fatal("skill given twice to opencode")
	}

	// a second sync changes nothing
	again, err := Sync(e, l, all, false)
	if err != nil || len(again.Changes) != 0 {
		t.Fatalf("%v %+v", err, again.Changes)
	}

	// emptying the library takes out only what Paddock put in
	os.Remove(filepath.Join(lib, "AGENTS.md"))
	os.Remove(filepath.Join(lib, "mcp.json"))
	os.RemoveAll(filepath.Join(lib, "skills"))
	l, _ = Load(lib)
	if _, err := Sync(e, l, all, false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(e.Home, ".claude", "CLAUDE.md")); got != "# Mine\n" {
		t.Fatalf("%q", got)
	}
	if got := read(t, filepath.Join(e.Home, ".claude.json")); got != "{\n  \"mcpServers\": {\n    \"web\": {\"type\": \"http\", \"url\": \"https://mine\"}\n  }\n}\n" {
		t.Fatal(got)
	}
	if got := read(t, filepath.Join(e.Home, ".codex", "config.toml")); got != "model = \"gpt-5.5\"\n" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(e.Home, ".gemini", "GEMINI.md")); err == nil {
		t.Fatal("GEMINI.md Paddock created is still there")
	}
	if _, err := os.Lstat(filepath.Join(e.Home, ".claude", "skills", "review")); err == nil {
		t.Fatal("skill link left")
	}
}

func TestWithBlock(t *testing.T) {
	for _, c := range []struct{ in, body, out string }{
		{"", "x", blockBegin + "\nx\n" + blockEnd + "\n"},
		{"a", "x", "a\n\n" + blockBegin + "\nx\n" + blockEnd + "\n"},
		{"a\n\n" + blockBegin + "\nold\n" + blockEnd + "\nb\n", "new", "a\n\n" + blockBegin + "\nnew\n" + blockEnd + "\nb\n"},
		{"a\n\n" + blockBegin + "\nold\n" + blockEnd + "\n", "", "a\n"},
		// a block written before the home moved (0.0.8) is replaced, not doubled
		{"a\n\n" + oldBegin + "\nold\n" + blockEnd + "\nb\n", "new", "a\n\n" + blockBegin + "\nnew\n" + blockEnd + "\nb\n"},
		{"a\n\n" + oldBegin + "\nold\n" + blockEnd + "\n", "", "a\n"},
	} {
		if got := withBlock(c.in, c.body); got != c.out {
			t.Errorf("withBlock(%q, %q) = %q, want %q", c.in, c.body, got, c.out)
		}
	}
}
