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

// The listing says per program whether each item reached it and why not;
// a removal through the API takes the item out of the programs at once,
// with a copy of each file it changed and a manifest; an entry the person
// has of their own is never overwritten.
func TestReachAndRemove(t *testing.T) {
	e := sandbox(t)
	lib := filepath.Join(e.Paddock, "library")
	write(t, filepath.Join(lib, "mcp.json"), `{"servers": {
	  "docs": {"command": "docs-mcp", "env": {"TOKEN": "s3cret"}},
	  "web": {"url": "https://example.com/mcp"}}}`)
	write(t, filepath.Join(lib, "skills", "review", "SKILL.md"), "---\nname: review\n---\n")
	// Claude Code has a "web" of its own; Codex, OpenCode (reads Claude's
	// skills) and Pi (no MCP) are here too.
	mine := "{\n  \"mcpServers\": {\n    \"web\": {\"type\": \"http\", \"url\": \"https://mine\"}\n  }\n}\n"
	write(t, filepath.Join(e.Home, ".claude.json"), mine)
	for _, d := range []string{".claude", ".codex", ".config/opencode", ".pi/agent"} {
		if err := os.MkdirAll(filepath.Join(e.Home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	Routes(func() agentcfg.Env { return e })(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	do := func(method, path, body string, out any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %s", method, path, res.Status)
		}
		if out != nil {
			_ = json.NewDecoder(res.Body).Decode(out)
		}
	}
	do("POST", "/v1/library/sync", `{}`, nil)
	var l Listing
	do("GET", "/v1/library", "", &l)
	why := func(ms []Miss) map[string]string {
		out := map[string]string{}
		for _, m := range ms {
			out[m.Agent] = m.Why
		}
		return out
	}
	for _, m := range l.MCP {
		w := why(m.Missed)
		switch m.Name {
		case "docs":
			if strings.Join(m.Agents, ",") != "claude,codex,opencode" || w["pi"] != "unsupported" {
				t.Errorf("docs: %v %v", m.Agents, w)
			}
			if m.Server.Env["TOKEN"] != Masked {
				t.Errorf("secret shown: %v", m.Server.Env)
			}
		case "web":
			if w["claude"] != "own" || w["pi"] != "unsupported" {
				t.Errorf("web: %v %v", m.Agents, w)
			}
		}
	}
	if s := l.Skills[0]; !strings.Contains(strings.Join(s.Agents, ","), "opencode") || len(s.Missed) != 0 {
		t.Errorf("skill: %v %v", s.Agents, s.Missed)
	}
	if got := read(t, filepath.Join(e.Home, ".claude.json")); !strings.Contains(got, "https://mine") || !strings.Contains(got, "docs-mcp") {
		t.Fatalf("claude.json after sync:\n%s", got)
	}
	before := read(t, filepath.Join(e.Home, ".claude.json"))

	var res struct {
		Sync Report `json:"sync"`
	}
	do("DELETE", "/v1/library/mcp/docs", "", &res)
	if got := read(t, filepath.Join(e.Home, ".claude.json")); strings.Contains(got, "docs-mcp") || !strings.Contains(got, "https://mine") {
		t.Fatalf("claude.json after the removal:\n%s", got)
	}
	if strings.Contains(read(t, filepath.Join(e.Home, ".codex", "config.toml")), "docs") {
		t.Fatal("codex still has it")
	}
	if res.Sync.Backup == "" {
		t.Fatal("no backup")
	}
	var man []BackupEntry
	if err := json.Unmarshal([]byte(read(t, filepath.Join(res.Sync.Backup, "manifest.json"))), &man); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range man {
		if b.Path == filepath.Join(e.Home, ".claude.json") {
			found = read(t, filepath.Join(res.Sync.Backup, b.Copy)) == before
		}
	}
	if !found {
		t.Errorf("no copy of .claude.json as it was: %+v", man)
	}
}
