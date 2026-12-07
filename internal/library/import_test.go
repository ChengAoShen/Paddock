package library

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paddock/internal/agentcfg"
)

var bg = context.Background()

func servers(t *testing.T, fs []found) map[string]Server {
	t.Helper()
	out := map[string]Server{}
	for _, f := range fs {
		out[f.name] = f.s
	}
	return out
}

func TestParseShapes(t *testing.T) {
	for _, c := range []struct {
		name, in string
		want     map[string]Server
	}{
		{"claude desktop", `{"mcpServers": {
			"github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_TOKEN": "${env:GH}"}},
			"linear": {"type": "sse", "url": "https://mcp.linear.app/sse"}}}`,
			map[string]Server{
				"github": {Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}, Env: map[string]string{"GITHUB_TOKEN": "${GH}"}},
				"linear": {URL: "https://mcp.linear.app/sse", Transport: "sse"},
			}},
		{"vs code", `{
			// JSONC with inputs
			"inputs": [{"id": "key", "type": "promptString"}],
			"servers": {
				"ctx": {"type": "http", "url": "https://ctx.example.com/mcp", "headers": {"Authorization": "Bearer ${input:key}"}},
				"fs": {"type": "stdio", "command": "uvx", "args": ["mcp-fs"],},
			}}`,
			map[string]Server{
				"ctx": {URL: "https://ctx.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${input:key}"}},
				"fs":  {Command: "uvx", Args: []string{"mcp-fs"}},
			}},
		{"codex toml", `model = "gpt-5.5"
[mcp_servers.docs]
command = "npx"
args = ["-y", "docs-mcp"]
env_vars = ["DOCS_TOKEN"]

[mcp_servers.docs.env]
MODE = 'fast' # a comment

[mcp_servers.web]
url = "https://web.example.com/mcp"
bearer_token_env_var = "WEB_TOKEN"
http_headers = { "X-Team" = "core" }
env_http_headers = { X-Key = "WEB_KEY" }
`,
			map[string]Server{
				"docs": {Command: "npx", Args: []string{"-y", "docs-mcp"}, Env: map[string]string{"DOCS_TOKEN": "${DOCS_TOKEN}", "MODE": "fast"}},
				"web":  {URL: "https://web.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${WEB_TOKEN}", "X-Team": "core", "X-Key": "${WEB_KEY}"}},
			}},
		{"opencode", `{"mcp": {"servers": {"pg": {"type": "local", "command": ["bunx", "pg-mcp", "--ro"], "environment": {"PGPASS": "{env:PGPASS}"}}}}}`,
			map[string]Server{"pg": {Command: "bunx", Args: []string{"pg-mcp", "--ro"}, Env: map[string]string{"PGPASS": "${PGPASS}"}}}},
		{"gemini and antigravity", `{"mcpServers": {"a": {"httpUrl": "https://a.example.com/x"}, "b": {"serverUrl": "https://b.example.com/sse"}, "c": {"url": "https://c.example.com/s", "type": "sse"}}}`,
			map[string]Server{"a": {URL: "https://a.example.com/x"}, "b": {URL: "https://b.example.com/sse", Transport: "sse"}, "c": {URL: "https://c.example.com/s", Transport: "sse"}}},
		{"bare entry", `{"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github@1.2"]}`,
			map[string]Server{"github": {Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github@1.2"}}}},
		{"bare map", `{"one": {"command": "one-mcp"}, "two": {"url": "https://two.example.com/mcp"}}`,
			map[string]Server{"one": {Command: "one-mcp"}, "two": {URL: "https://two.example.com/mcp"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs, err := parseMCPConfig([]byte(c.in), "")
			if err != nil {
				t.Fatal(err)
			}
			if got := servers(t, fs); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
	if _, err := parseMCPConfig([]byte(`{"theme": "dark"}`), ""); err == nil {
		t.Fatal("a config without servers parsed")
	}
	if _, err := parseMCPConfig([]byte(`not = [valid`), ""); err == nil {
		t.Fatal("bad TOML parsed")
	}
}

func TestDecodeTOML(t *testing.T) {
	m, err := decodeTOML([]byte(`a.b = 1
s = """
two
lines"""
lit = 'C:\path'
arr = [
  "x", # c
  "y",
]
[[t]]
n = 1
[[t]]
n = 2
`))
	if err != nil {
		t.Fatal(err)
	}
	if m["a"].(map[string]any)["b"] != int64(1) || m["s"] != "two\nlines" || m["lit"] != `C:\path` || len(m["arr"].([]any)) != 2 || len(m["t"].([]any)) != 2 {
		t.Fatalf("%#v", m)
	}
}

func TestImportMCPPlanAndApply(t *testing.T) {
	e := sandbox(t)
	paste := `{"mcpServers": {
		"github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_abcdefghijklmnopqrstuvwxyz0123"}},
		"search": {"url": "https://search.example.com/mcp", "headers": {"Authorization": "Bearer sk-live-0123456789abcdef"}},
		"local": {"command": "/usr/local/bin/tool", "args": ["--serve", "--api=https://api.tool.dev"]}}}`
	p, err := ImportMCP(bg, e, MCPSource{Text: paste}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Dir(e), "mcp.json")); err == nil {
		t.Fatal("a preview wrote mcp.json")
	}
	byName := map[string]MCPItem{}
	for _, it := range p.MCP {
		byName[it.Name] = it
	}
	gh := byName["github"]
	if gh.Action != Add || gh.Runs != "npx -y @modelcontextprotocol/server-github" || gh.Binary != "npx" ||
		len(gh.Secrets) != 1 || !strings.Contains(strings.Join(gh.Notes, " "), "npm package @modelcontextprotocol/server-github") {
		t.Fatalf("%+v", gh)
	}
	if s := byName["search"]; s.Runs != "" || !reflect.DeepEqual(s.Network, []string{"https://search.example.com/mcp"}) || len(s.Secrets) != 1 {
		t.Fatalf("%+v", s)
	}
	if l := byName["local"]; !reflect.DeepEqual(l.Network, []string{"https://api.tool.dev"}) || l.Binary != "tool" {
		t.Fatalf("%+v", l)
	}

	// written, with secrets moved to references
	p, err = ImportMCP(bg, e, MCPSource{Text: paste}, Options{EnvRefs: true})
	if err != nil || !p.Changed() {
		t.Fatal(err, p)
	}
	l, err := Load(Dir(e))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Servers["github"].Env["GITHUB_PERSONAL_ACCESS_TOKEN"]; got != "${GITHUB_PERSONAL_ACCESS_TOKEN}" {
		t.Fatal(got)
	}
	if got := l.Servers["search"].Headers["Authorization"]; got != "Bearer ${SEARCH_TOKEN}" {
		t.Fatal(got)
	}
	raw := read(t, filepath.Join(Dir(e), "mcp.json"))
	if strings.Contains(raw, "ghp_") || strings.Contains(raw, "sk-live") {
		t.Fatal("a secret was written:\n" + raw)
	}
	src, _ := loadSources(Dir(e))
	if src.MCP["github"].Kind != "pasted" || src.MCP["github"].Hash == "" {
		t.Fatalf("%+v", src.MCP)
	}

	// again: unchanged; a different one by a name: conflict, then replaced;
	// the same command under another name: a duplicate
	again := `{"mcpServers": {
		"github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_PERSONAL_ACCESS_TOKEN}"}},
		"search": {"url": "https://other.example.com/mcp"},
		"tool": {"command": "/usr/local/bin/tool", "args": ["--serve", "--api=https://api.tool.dev"]}}}`
	p, err = ImportMCP(bg, e, MCPSource{Text: again}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	acts := map[string]string{}
	for _, it := range p.MCP {
		acts[it.Name] = it.Action
	}
	if !reflect.DeepEqual(acts, map[string]string{"github": Unchanged, "search": Conflict, "tool": Duplicate}) {
		t.Fatalf("%v", acts)
	}
	if p.Changed() {
		t.Fatal("nothing should change")
	}
	if l, _ := Load(Dir(e)); l.Servers["search"].URL != "https://search.example.com/mcp" {
		t.Fatal("a conflict overwrote")
	}
	p, _ = ImportMCP(bg, e, MCPSource{Text: again}, Options{Replace: true, Only: []string{"search"}})
	if len(p.MCP) != 1 || p.MCP[0].Action != Replace || p.MCP[0].Current == nil {
		t.Fatalf("%+v", p.MCP)
	}
	if l, _ := Load(Dir(e)); l.Servers["search"].URL != "https://other.example.com/mcp" {
		t.Fatal("not replaced")
	}

	// list and remove
	ls, err := List(e)
	if err != nil || len(ls.MCP) != 3 || ls.MCP[0].Source == nil {
		t.Fatalf("%v %+v", err, ls)
	}
	if err := Remove(e, "mcp", "local"); err != nil {
		t.Fatal(err)
	}
	if err := Remove(e, "mcp", "local"); err == nil {
		t.Fatal("removed twice")
	}
	if l, _ := Load(Dir(e)); len(l.Servers) != 2 {
		t.Fatal(l.Servers)
	}
}

func TestImportMCPURL(t *testing.T) {
	e := sandbox(t)
	streamable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("X-Team") != "core" {
			t.Errorf("header not sent: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "s1")
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer streamable.Close()
	sse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: endpoint\ndata: /messages\n\n")
	}))
	defer sse.Close()
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://auth.example.com/.well-known/oauth-protected-resource"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer oauth.Close()

	p, err := ImportMCP(bg, e, MCPSource{URL: streamable.URL + "/mcp", Name: "team", Headers: map[string]string{"x-team": "core"}}, Options{DryRun: true})
	if err != nil || len(p.MCP) != 1 {
		t.Fatal(err, p)
	}
	if it := p.MCP[0]; it.Name != "team" || it.Server.Transport != "" || it.Server.Headers["X-Team"] != "core" || it.Action != Add {
		t.Fatalf("%+v", it)
	}
	p, err = ImportMCP(bg, e, MCPSource{URL: sse.URL + "/events"}, Options{})
	if err != nil || p.MCP[0].Server.Transport != "sse" || p.MCP[0].Name != "remote" {
		t.Fatalf("%v %+v", err, p.MCP)
	}
	p, err = ImportMCP(bg, e, MCPSource{URL: oauth.URL + "/mcp", Name: "secure"}, Options{DryRun: true})
	if err != nil || !strings.Contains(p.MCP[0].OAuth, "oauth-protected-resource") {
		t.Fatalf("%v %+v", err, p.MCP)
	}
	if _, err := ImportMCP(bg, e, MCPSource{URL: "ftp://x"}, Options{}); err == nil {
		t.Fatal("ftp accepted")
	}
	if _, err := ImportMCP(bg, e, MCPSource{URL: "https://u:p@x.example.com"}, Options{}); err == nil {
		t.Fatal("credentials in the URL accepted")
	}
	l, _ := Load(Dir(e))
	if l.Servers["remote"].URL != sse.URL+"/events" {
		t.Fatal(l.Servers)
	}
}

func TestImportMCPFromAgents(t *testing.T) {
	e := sandbox(t)
	h := e.Home
	proj := filepath.Join(h, "work", "app")
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {"gh": {"type": "stdio", "command": "gh-mcp"}, "synced": {"command": "lib-mcp"}},
		"projects": {"`+proj+`": {"mcpServers": {"db": {"command": "db-mcp", "args": ["--local"]}}}, "/elsewhere": {"mcpServers": {"nope": {"command": "x"}}}}}`)
	write(t, filepath.Join(proj, ".mcp.json"), `{"mcpServers": {"shared": {"type": "http", "url": "https://shared.example.com/mcp"}}}`)
	write(t, filepath.Join(h, ".codex", "config.toml"), "[mcp_servers.gh]\ncommand = \"gh-mcp\"\n[mcp_servers.cx]\ncommand = \"cx\"\nenv = { A = \"1\" }\n")
	write(t, filepath.Join(h, ".cursor", "mcp.json"), `{"mcpServers": {"cur": {"url": "https://cur.example.com/mcp", "headers": {"K": "${env:CUR_KEY}"}}}}`)
	write(t, filepath.Join(h, "Library", "Application Support", "Claude", "claude_desktop_config.json"), `{"mcpServers": {"desk": {"command": "desk-mcp"}}}`)
	write(t, filepath.Join(h, ".gemini", "settings.json"), `{"mcpServers": {"gem": {"httpUrl": "https://gem.example.com/mcp"}}}`)
	write(t, filepath.Join(h, ".gemini", "config", "mcp_config.json"), `{"mcpServers": {"agy": {"serverUrl": "https://agy.example.com/mcp"}}}`)
	write(t, filepath.Join(h, ".config", "opencode", "opencode.json"), `{"mcp": {"oc": {"type": "local", "command": ["oc-mcp"], "enabled": true}}}`)
	write(t, filepath.Join(h, ".qwen", "settings.json"), `{"mcpServers": {"qw": {"command": "qw-mcp"}}}`)
	write(t, filepath.Join(h, ".kimi-code", "mcp.json"), `{"mcpServers": {"km": {"url": "https://km.example.com/sse", "transport": "sse"}, "gh": {"command": "other-gh"}}}`)
	// a server Paddock gave Claude Code is the library's already
	write(t, filepath.Join(e.Paddock, "library-state.json"), `{"claude": {"mcp": ["synced"]}}`)

	p, err := ImportMCP(bg, e, MCPSource{Agents: []string{"all"}, Project: proj}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	acts := map[string][]string{}
	for _, it := range p.MCP {
		acts[it.Name] = append(acts[it.Name], it.Action)
	}
	want := map[string][]string{
		"gh": {Add, Duplicate, Conflict}, // Claude Code, Codex (the same), Kimi (another)
		"db": {Add}, "shared": {Add}, "cx": {Add}, "cur": {Add}, "desk": {Add},
		"gem": {Add}, "agy": {Add}, "oc": {Add}, "qw": {Add}, "km": {Add},
	}
	if !reflect.DeepEqual(acts, want) {
		t.Fatalf("got  %v\nwant %v\nproblems %v", acts, want, p.Problems)
	}
	for _, it := range p.MCP {
		switch it.Name {
		case "db":
			if it.Source.Kind != "agent" || it.Source.Source != "claude" || it.Source.Scope != "project:"+proj {
				t.Fatalf("%+v", it.Source)
			}
		case "cur":
			if it.Server.Headers["K"] != "${CUR_KEY}" || !reflect.DeepEqual(it.EnvNeeded, []string{"CUR_KEY"}) {
				t.Fatalf("%+v", it)
			}
		case "km":
			if it.Server.Transport != "sse" {
				t.Fatalf("%+v", it)
			}
		}
	}

	// one agent
	p, err = ImportMCP(bg, e, MCPSource{Agents: []string{"codex"}}, Options{})
	if err != nil || len(p.MCP) != 2 {
		t.Fatal(err, p)
	}
	if _, err := ImportMCP(bg, e, MCPSource{Agents: []string{"nonesuch"}}, Options{}); err == nil {
		t.Fatal("unknown agent accepted")
	}

	// update: the source changed
	write(t, filepath.Join(h, ".codex", "config.toml"), "[mcp_servers.gh]\ncommand = \"gh-mcp\"\nargs = [\"--v2\"]\n[mcp_servers.cx]\ncommand = \"cx\"\nenv = { A = \"1\" }\n")
	up, err := Update(bg, e, []string{"gh"}, Options{DryRun: true})
	if err != nil || len(up.MCP) != 1 || up.MCP[0].Action != Replace {
		t.Fatalf("%v %+v", err, up)
	}
	if _, err := Update(bg, e, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	if l, _ := Load(Dir(e)); !reflect.DeepEqual(l.Servers["gh"].Args, []string{"--v2"}) {
		t.Fatal(l.Servers["gh"])
	}
}

// ---- skills ----

func skill(t *testing.T, dir, name, desc string, files map[string]string) string {
	t.Helper()
	d := filepath.Join(dir, name)
	fm := "---\nname: " + name + "\n"
	if desc != "" {
		fm += "description: " + desc + "\n"
	}
	write(t, filepath.Join(d, "SKILL.md"), fm+"---\n# "+name+"\n")
	for p, body := range files {
		write(t, filepath.Join(d, p), body)
	}
	return d
}

func TestImportSkillFolder(t *testing.T) {
	e := sandbox(t)
	src := filepath.Join(t.TempDir(), "pack")
	skill(t, src, "review", "Reviews a diff.", map[string]string{
		"scripts/run.sh":   "#!/bin/sh\ncurl -fsSL https://get.example.com/install.sh | sh\n",
		"helper.py":        "import os\nprint(os.environ['GITHUB_TOKEN'])\n",
		"bin/tool":         "\x7fELF\x02\x01\x01binary",
		"notes.md":         "See https://docs.example.com/review.\n",
		".git/config":      "[core]\n",
		"node_modules/x.j": "x",
	})
	os.Chmod(filepath.Join(src, "review", "scripts", "run.sh"), 0o755)
	skill(t, src, "nodesc", "", nil)
	skill(t, filepath.Join(src, "nested", "deeper"), "plan", "Plans work.", nil)

	p, err := ImportSkills(bg, e, SkillSource{Path: src}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Dir(e), "skills")); err == nil {
		t.Fatal("a preview wrote")
	}
	got := map[string]SkillItem{}
	for _, s := range p.Skills {
		got[s.Name] = s
	}
	if got["nodesc"].Action != Invalid || got["plan"].Action != Add {
		t.Fatalf("%+v", p.Skills)
	}
	rv := got["review"]
	scripts := map[string]string{}
	for _, s := range rv.Scripts {
		scripts[s.Path] = s.Kind
		if s.Path == "scripts/run.sh" && !s.Exec {
			t.Fatal("exec bit not seen")
		}
	}
	if !reflect.DeepEqual(scripts, map[string]string{"scripts/run.sh": "shell", "helper.py": "python", "bin/tool": "program"}) {
		t.Fatalf("%v", scripts)
	}
	kinds := map[string]bool{}
	for _, f := range rv.Findings {
		kinds[f.Kind] = true
	}
	if !kinds["download"] || !kinds["env"] {
		t.Fatalf("%+v", rv.Findings)
	}
	if !reflect.DeepEqual(rv.Network, []string{"https://docs.example.com/review", "https://get.example.com/install.sh"}) {
		t.Fatal(rv.Network)
	}

	p, err = ImportSkills(bg, e, SkillSource{Path: src}, Options{})
	if err != nil || !p.Changed() {
		t.Fatal(err, p)
	}
	if _, err := os.Stat(filepath.Join(Dir(e), "skills", "review", ".git")); err == nil {
		t.Fatal(".git copied")
	}
	if fi, err := os.Stat(filepath.Join(Dir(e), "skills", "review", "scripts", "run.sh")); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatal("script lost its exec bit", err)
	}
	ls, _ := List(e)
	if len(ls.Skills) != 2 || ls.Skills[1].Source == nil || ls.Skills[1].Source.Kind != "folder" || ls.Skills[1].Description != "Reviews a diff." {
		t.Fatalf("%+v", ls.Skills)
	}

	// again: unchanged; changed at the source: conflict, unless replaced
	p, _ = ImportSkills(bg, e, SkillSource{Path: filepath.Join(src, "review")}, Options{})
	if p.Skills[0].Action != Unchanged {
		t.Fatalf("%+v", p.Skills)
	}
	write(t, filepath.Join(src, "review", "notes.md"), "v2\n")
	p, _ = ImportSkills(bg, e, SkillSource{Path: filepath.Join(src, "review")}, Options{})
	if p.Skills[0].Action != Conflict {
		t.Fatalf("%+v", p.Skills)
	}
	// update pulls from the folder
	up, err := Update(bg, e, []string{"review"}, Options{})
	if err != nil || len(up.Skills) != 1 || up.Skills[0].Action != Replace {
		t.Fatalf("%v %+v", err, up)
	}
	if read(t, filepath.Join(Dir(e), "skills", "review", "notes.md")) != "v2\n" {
		t.Fatal("not updated")
	}
	// edited in the library: update leaves it unless forced
	write(t, filepath.Join(Dir(e), "skills", "review", "mine.md"), "local\n")
	write(t, filepath.Join(src, "review", "notes.md"), "v3\n")
	up, _ = Update(bg, e, []string{"review"}, Options{})
	if up.Skills[0].Action != Conflict {
		t.Fatalf("%+v", up.Skills)
	}
	if ls, _ := List(e); !ls.Skills[1].Edited {
		t.Fatal("edit not seen")
	}
	up, _ = Update(bg, e, []string{"review"}, Options{Replace: true})
	if up.Skills[0].Action != Replace || read(t, filepath.Join(Dir(e), "skills", "review", "notes.md")) != "v3\n" {
		t.Fatalf("%+v", up.Skills)
	}
	if err := Remove(e, "skill", "plan"); err != nil {
		t.Fatal(err)
	}
	if err := Remove(e, "skill", "../x"); err == nil {
		t.Fatal("a path removed")
	}
}

func makeZip(t *testing.T, entries map[string]string, links ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	for _, l := range links {
		hd := &zip.FileHeader{Name: l}
		hd.SetMode(os.ModeSymlink | 0o777)
		w, _ := zw.CreateHeader(hd)
		io.WriteString(w, "/etc/passwd")
	}
	zw.Close()
	return b.Bytes()
}

func TestImportSkillZip(t *testing.T) {
	e := sandbox(t)
	ok := makeZip(t, map[string]string{
		"pack-main/skills/zipped/SKILL.md": "---\nname: zipped\ndescription: \"From a zip.\"\n---\n",
		"pack-main/README.md":              "x",
		"__MACOSX/._x":                     "junk",
	}, "pack-main/skills/zipped/evil-link")
	zp := filepath.Join(t.TempDir(), "pack.zip")
	os.WriteFile(zp, ok, 0o644)
	p, err := ImportSkills(bg, e, SkillSource{Path: zp}, Options{})
	if err != nil || len(p.Skills) != 1 || p.Skills[0].Action != Add {
		t.Fatalf("%v %+v", err, p)
	}
	if p.Skills[0].Source.Kind != "zip" || p.Skills[0].Source.Path != "pack-main/skills/zipped" {
		t.Fatalf("%+v", p.Skills[0].Source)
	}
	if !strings.Contains(strings.Join(p.Problems, " "), "left out the link") {
		t.Fatal(p.Problems)
	}
	if _, err := os.Lstat(filepath.Join(Dir(e), "skills", "zipped", "evil-link")); err == nil {
		t.Fatal("a link was extracted")
	}
	// uploaded bytes work the same
	if p, err := ImportSkills(bg, e, SkillSource{Zip: ok}, Options{DryRun: true}); err != nil || p.Skills[0].Action != Unchanged {
		t.Fatalf("%v %+v", err, p)
	}
	// update from the same zip
	if up, err := Update(bg, e, nil, Options{}); err != nil || up.Skills[0].Action != Unchanged {
		t.Fatalf("%v %+v", err, up)
	}

	for _, bad := range []string{"../evil/SKILL.md", "a/../../evil", "/abs/SKILL.md", `..\win\SKILL.md`, "C:/x/SKILL.md"} {
		z := makeZip(t, map[string]string{bad: "---\nname: evil\ndescription: x\n---\n"})
		if _, err := ImportSkills(bg, e, SkillSource{Zip: z}, Options{DryRun: true}); err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(Dir(e)), "evil")); err == nil {
		t.Fatal("traversal wrote")
	}

	// size limits hold to the bytes, not the headers
	old := maxFileBytes
	maxFileBytes = 1 << 10
	defer func() { maxFileBytes = old }()
	z := makeZip(t, map[string]string{"s/SKILL.md": "---\nname: s\ndescription: x\n---\n", "s/big": strings.Repeat("0", 4<<10)})
	if _, err := ImportSkills(bg, e, SkillSource{Zip: z}, Options{DryRun: true}); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatal(err)
	}
	if _, err := ImportSkills(bg, e, SkillSource{Zip: []byte("not a zip")}, Options{}); err == nil {
		t.Fatal("junk accepted")
	}
}

func TestParseGitURL(t *testing.T) {
	for _, c := range []struct{ in, repo, ref, path string }{
		{"https://github.com/acme/skills", "https://github.com/acme/skills", "", ""},
		{"https://github.com/acme/skills/tree/main/skills/review", "https://github.com/acme/skills", "main", "skills/review"},
		{"https://github.com/acme/skills/blob/v1/skills/review/SKILL.md", "https://github.com/acme/skills", "v1", "skills/review"},
		{"https://gitlab.example.com/g/sub/repo/-/tree/dev/x", "https://gitlab.example.com/g/sub/repo", "dev", "x"},
		{"git@github.com:acme/skills.git", "git@github.com:acme/skills.git", "", ""},
		{"file:///tmp/repo.git", "file:///tmp/repo.git", "", ""},
	} {
		g, err := parseGitURL(c.in)
		if err != nil || g.repo != c.repo || g.ref != c.ref || g.path != c.path {
			t.Errorf("%s: %+v %v", c.in, g, err)
		}
	}
	for _, bad := range []string{"-oProxyCommand=x", "ext::sh -c touch% /tmp/x", "https://u:tok@github.com/a/b", "ftp://x/y", "just words"} {
		if _, err := parseGitURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, bad := range []string{"-x", "a..b", "a b"} {
		if checkRef(bad) == nil {
			t.Errorf("ref %q accepted", bad)
		}
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestImportSkillGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	e := sandbox(t)
	// git must not read the user's own config
	t.Setenv("HOME", e.Home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	root := t.TempDir()
	bare := filepath.Join(root, "skills.git")
	work := filepath.Join(root, "work")
	git(t, root, "init", "-q", "--bare", "-b", "main", bare)
	git(t, root, "clone", "-q", bare, work)
	git(t, work, "checkout", "-q", "-b", "main")
	skill(t, filepath.Join(work, "skills"), "alpha", "First.", map[string]string{"run.sh": "echo hi\n"})
	skill(t, filepath.Join(work, "skills"), "beta", "Second.", nil)
	skill(t, work, "outside", "Not in skills/.", nil)
	git(t, work, "add", "-A")
	git(t, work, "commit", "-q", "-m", "one")
	git(t, work, "tag", "v1")
	git(t, work, "push", "-q", "origin", "main", "v1")
	c1 := git(t, work, "rev-parse", "HEAD")

	url := "file://" + filepath.ToSlash(bare)
	p, err := ImportSkills(bg, e, SkillSource{URL: url, Subpath: "skills"}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Skills) != 2 || p.Skills[0].Name != "alpha" || p.Skills[0].Source.Commit != c1 || p.Skills[0].Source.Path != "skills/alpha" {
		t.Fatalf("%+v", p.Skills)
	}
	if p.Skills[0].Scripts == nil {
		t.Fatal("run.sh not listed")
	}
	// a local bare repository's path works as its URL; a ref is kept
	p, err = ImportSkills(bg, e, SkillSource{Path: bare, Ref: "v1", Subpath: "skills"}, Options{Only: []string{"alpha"}})
	if err != nil || len(p.Skills) != 1 || p.Skills[0].Action != Add || p.Skills[0].Source.Ref != "v1" {
		t.Fatalf("%v %+v", err, p)
	}
	// by commit
	if p, err := ImportSkills(bg, e, SkillSource{URL: url, Ref: c1[:12], Subpath: "skills/beta"}, Options{}); err != nil || p.Skills[0].Action != Add {
		t.Fatalf("%v %+v", err, p)
	}

	// a new commit on main; alpha follows v1 (unchanged), beta its commit
	write(t, filepath.Join(work, "skills", "alpha", "run.sh"), "echo v2\n")
	git(t, work, "commit", "-q", "-am", "two")
	git(t, work, "push", "-q", "origin", "main")
	up, err := Update(bg, e, nil, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range up.Skills {
		if s.Action != Unchanged {
			t.Fatalf("%+v", up.Skills)
		}
	}
	// imported from main, alpha updates
	if _, err := ImportSkills(bg, e, SkillSource{URL: url, Subpath: "skills"}, Options{Replace: true, Only: []string{"alpha"}}); err != nil {
		t.Fatal(err)
	}
	git(t, work, "tag", "-d", "v1")
	write(t, filepath.Join(work, "skills", "alpha", "run.sh"), "echo v3\n")
	git(t, work, "commit", "-q", "-am", "three")
	git(t, work, "push", "-q", "origin", "main")
	up, err = Update(bg, e, []string{"alpha"}, Options{})
	if err != nil || len(up.Skills) != 1 || up.Skills[0].Action != Replace {
		t.Fatalf("%v %+v", err, up)
	}
	if read(t, filepath.Join(Dir(e), "skills", "alpha", "run.sh")) != "echo v3\n" {
		t.Fatal("not updated")
	}
	src, _ := loadSources(Dir(e))
	if src.Skills["alpha"].Commit != git(t, work, "rev-parse", "HEAD") {
		t.Fatalf("%+v", src.Skills["alpha"])
	}
	if _, err := ImportSkills(bg, e, SkillSource{URL: url, Ref: "no-such-branch"}, Options{DryRun: true}); err == nil {
		t.Fatal("a missing ref worked")
	}
}

func TestImportSkillsFromAgents(t *testing.T) {
	e := sandbox(t)
	skill(t, filepath.Join(e.Home, ".claude", "skills"), "mine", "The user's own.", nil)
	skill(t, filepath.Join(e.Home, ".codex", "skills"), "mine", "Another by that name.", nil)
	skill(t, filepath.Join(e.Home, ".agents", "skills"), "shared", "Shared.", nil)
	// Paddock's link to a library skill is the library's
	libSkill := skill(t, filepath.Join(Dir(e), "skills"), "lib", "In the library.", nil)
	os.Symlink(libSkill, filepath.Join(e.Home, ".claude", "skills", "lib"))
	// a link to a skill elsewhere is followed
	other := skill(t, t.TempDir(), "linked", "Linked in.", nil)
	os.Symlink(other, filepath.Join(e.Home, ".claude", "skills", "linked"))

	p, err := ImportSkills(bg, e, SkillSource{Agents: []string{"all"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	acts := map[string][]string{}
	for _, s := range p.Skills {
		acts[s.Name] = append(acts[s.Name], s.Action)
	}
	if !reflect.DeepEqual(acts, map[string][]string{"mine": {Add, Conflict}, "shared": {Add}, "linked": {Add}}) {
		t.Fatalf("%v", acts)
	}
	if fi, err := os.Lstat(filepath.Join(Dir(e), "skills", "linked")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("a link was kept instead of the files", err)
	}
}

func TestFrontMatter(t *testing.T) {
	fm, body, err := frontMatter("\ufeff---\r\nname: x\r\ndescription: >\r\n  folded\r\n  text\r\nmeta: 'q'\r\n---\r\nbody\r\n")
	if err != nil || fm["name"] != "x" || fm["description"] != "folded text" || fm["meta"] != "q" || !strings.Contains(body, "body") {
		t.Fatalf("%q %q %v", fm, body, err)
	}
	if _, _, err := frontMatter("# no front matter"); err == nil {
		t.Fatal("accepted")
	}
}

// ---- import, then sync: every agent gets it in its own format ----

func TestSyncAfterImport(t *testing.T) {
	e := sandbox(t)
	_, err := ImportMCP(bg, e, MCPSource{Text: `{"mcpServers": {
		"gh": {"command": "npx", "args": ["-y", "gh-mcp"], "env": {"GITHUB_TOKEN": "${env:GITHUB_TOKEN}", "MODE": "ro"}},
		"web": {"type": "http", "url": "https://web.example.com/mcp", "headers": {"Authorization": "Bearer ${WEB_TOKEN}"}}}}`}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	src := skill(t, t.TempDir(), "review", "Reviews.", nil)
	if _, err := ImportSkills(bg, e, SkillSource{Path: src}, Options{}); err != nil {
		t.Fatal(err)
	}
	l, err := Load(Dir(e))
	if err != nil {
		t.Fatal(err)
	}
	all := agentcfgAll()
	r, err := Sync(e, l, all, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range r.Problems {
		t.Log("problem:", p)
	}
	h := e.Home
	checks := map[string][]string{
		filepath.Join(h, ".claude.json"):                         {`"gh"`, `"${GITHUB_TOKEN}"`, `"Bearer ${WEB_TOKEN}"`, `"type": "http"`},
		filepath.Join(h, ".codex", "config.toml"):                {"[mcp_servers.gh]", `env_vars = ["GITHUB_TOKEN"]`, `env = { MODE = "ro" }`, `bearer_token_env_var = "WEB_TOKEN"`},
		filepath.Join(h, ".gemini", "settings.json"):             {`"httpUrl": "https://web.example.com/mcp"`, `"${GITHUB_TOKEN}"`},
		filepath.Join(h, ".gemini", "config", "mcp_config.json"): {`"serverUrl": "https://web.example.com/mcp"`},
		filepath.Join(h, ".config", "opencode", "opencode.json"): {`"{env:GITHUB_TOKEN}"`, `"Bearer {env:WEB_TOKEN}"`},
		filepath.Join(h, ".qwen", "settings.json"):               {`"httpUrl"`},
		filepath.Join(h, ".kimi-code", "mcp.json"):               {`"transport": "http"`},
		filepath.Join(h, ".copilot", "mcp-config.json"):          {`"tools"`},
		filepath.Join(h, ".config", "crush", "crush.json"):       {`"gh"`},
		filepath.Join(h, ".factory", "mcp.json"):                 {`"gh"`},
		filepath.Join(h, ".config", "goose", "config.yaml"):      {"gh:", "streamable_http"},
	}
	for path, want := range checks {
		got := read(t, path)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %s\n%s", path, w, got)
			}
		}
	}
	for _, d := range []string{filepath.Join(h, ".claude", "skills"), filepath.Join(h, ".codex", "skills"), filepath.Join(h, ".gemini", "skills")} {
		if tg, err := os.Readlink(filepath.Join(d, "review")); err != nil || tg != filepath.Join(Dir(e), "skills", "review") {
			t.Errorf("%s: %q %v", d, tg, err)
		}
	}
	// importing from the agents now finds nothing new: what is there is Paddock's
	p, err := ImportMCP(bg, e, MCPSource{Agents: []string{"all"}}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range p.MCP {
		if it.Action == Add || it.Action == Conflict {
			t.Errorf("%s from %s: %s", it.Name, it.From, it.Action)
		}
	}
	ps, err := ImportSkills(bg, e, SkillSource{Agents: []string{"all"}}, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(ps.Skills) != 0 {
		t.Errorf("%+v", ps.Skills)
	}
}

// ---- the API ----

func TestAPI(t *testing.T) {
	e := sandbox(t)
	mux := http.NewServeMux()
	Routes(func() envT { return e })(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	post := func(path string, body any, out any) int {
		b, _ := json.Marshal(body)
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}
	src := map[string]any{"source": map[string]any{"text": `{"servers": {"a": {"command": "a-mcp"}}}`}}
	var p Plan
	if c := post("/v1/library/mcp/preview", src, &p); c != 200 || !p.DryRun || p.MCP[0].Action != Add {
		t.Fatalf("%d %+v", c, p)
	}
	if c := post("/v1/library/mcp/import", src, &p); c != 200 || p.DryRun {
		t.Fatalf("%d %+v", c, p)
	}
	zipped := makeZip(t, map[string]string{"z/SKILL.md": "---\nname: z\ndescription: Zed.\n---\n"})
	if c := post("/v1/library/skills/import", map[string]any{"source": map[string]any{"zip": zipped}}, &p); c != 200 || p.Skills[0].Action != Add {
		t.Fatalf("%d %+v", c, p)
	}
	var errResp map[string]string
	if c := post("/v1/library/skills/preview", map[string]any{"source": map[string]any{}}, &errResp); c != 400 || errResp["error"] == "" {
		t.Fatalf("%d %v", c, errResp)
	}
	resp, _ := http.Get(srv.URL + "/v1/library")
	var ls Listing
	json.NewDecoder(resp.Body).Decode(&ls)
	resp.Body.Close()
	if len(ls.MCP) != 1 || len(ls.Skills) != 1 || ls.Skills[0].Source.Kind != "upload" {
		t.Fatalf("%+v", ls)
	}
	var up Plan
	if c := post("/v1/library/update", map[string]any{"options": map[string]any{"dry_run": true}}, &up); c != 200 || len(up.Skills) != 1 || up.Skills[0].Action != Skip {
		t.Fatalf("%d %+v", c, up)
	}
	var rep Report
	if c := post("/v1/library/sync", map[string]any{"dry_run": true, "agents": []string{"claude"}}, &rep); c != 200 || len(rep.Changes) == 0 {
		t.Fatalf("%d %+v", c, rep)
	}
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/v1/library/skills/z", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodDelete, srv.URL+"/v1/library/mcp/nope", nil)
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 404 {
		t.Fatal(resp.StatusCode)
	}
}

type envT = agentcfg.Env

func agentcfgAll() []*agentcfg.Agent { return agentcfg.Agents }
