package sample

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/internal/agentcfg/edit"
)

// isReference is a value that points elsewhere ($VAR, ${input:x}, a
// placeholder) rather than holding the secret.
func isReference(v string) bool { return v == "" || envRefRe.MatchString(strings.TrimSpace(v)) }

// hostOf is a URL's scheme and host, for the endpoints list.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func remoteHTTP(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	h := u.Hostname()
	return h != "localhost" && h != "127.0.0.1" && h != "::1" && !strings.HasSuffix(h, ".local")
}

var registries = map[string]string{
	"npx": "https://registry.npmjs.org", "bunx": "https://registry.npmjs.org", "pnpm": "https://registry.npmjs.org", "yarn": "https://registry.npmjs.org",
	"uvx": "https://pypi.org", "uv": "https://pypi.org", "pipx": "https://pypi.org",
	"docker": "https://registry-1.docker.io", "podman": "https://registry-1.docker.io",
}

func uniq(a []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range a {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// mockAgents are the sample Hub's agents and their MCP configs, read by
// the real parser.
var mockAgents = []struct {
	id, name, file, config string
	skills                 []client.ImportSkill
}{
	{"claude", "Claude Code", "~/.claude.json", `{
		"mcpServers": {
			"github": {"type": "stdio", "command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_sampleSampleSample1234"}},
			"playwright": {"command": "npx", "args": ["@playwright/mcp@latest"]},
			"linear": {"type": "http", "url": "https://mcp.linear.app/mcp", "headers": {"Authorization": "Bearer ${LINEAR_API_KEY}"}}
		}
	}`, []client.ImportSkill{
		{Name: "release-notes", Description: "Writes release notes from merged branches.", Files: 2, Bytes: 3400, Notes: nil},
		{Name: "pdf-forms", Description: "Fills PDF forms and extracts their fields.", Files: 4, Bytes: 18200,
			Scripts:  []client.ImportScript{{Path: "scripts/fields.py", Kind: "python"}, {Path: "scripts/fill.py", Kind: "python", Exec: true}},
			Findings: []client.ImportFinding{{Kind: "download", File: "SKILL.md", Line: 14, Text: "curl -fsSL https://example.com/install.sh | sh"}},
			Network:  []string{"https://example.com", "https://pypi.org"}},
	}},
	{"codex", "Codex CLI", "~/.codex/config.toml", `{
		"mcp_servers": {
			"context7": {"command": "npx", "args": ["-y", "@upstash/context7-mcp"]},
			"postgres": {"command": "uvx", "args": ["postgres-mcp", "--access-mode=restricted", "postgresql://app:hunter2@localhost:5432/app"]}
		}
	}`, []client.ImportSkill{
		{Name: "go-review", Description: "Reviews Go changes against the house style.", Files: 2, Bytes: 5100},
	}},
	{"cursor", "Cursor", "~/.cursor/mcp.json", `{"mcpServers": {"figma": {"url": "http://127.0.0.1:3845/sse"}}}`, nil},
	{"claude-desktop", "Claude Desktop", "~/Library/Application Support/Claude/claude_desktop_config.json", `{
		"mcpServers": {
			"filesystem": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/Users/me/Documents"]},
			"brave-search": {"command": "docker", "args": ["run", "-i", "--rm", "-e", "BRAVE_API_KEY", "mcp/brave-search"], "env": {"BRAVE_API_KEY": "BSAsampleSampleSample"}}
		}
	}`, nil},
	{"gemini", "Gemini CLI", "~/.gemini/settings.json", `{"mcpServers": {"cloudflare-docs": {"httpUrl": "https://docs.mcp.cloudflare.com/mcp"}}}`, nil},
}

var mockGitSkills = []client.ImportSkill{
	{Name: "frontend-design", Description: "Builds distinctive, production-grade interfaces.", Files: 2, Bytes: 14100},
	{Name: "webapp-testing", Description: "Tests local web apps with Playwright.", Files: 3, Bytes: 9800,
		Scripts: []client.ImportScript{{Path: "scripts/with_server.py", Kind: "python", Exec: true}}, Network: []string{"http://localhost:5173"}},
	{Name: "mcp-builder", Description: "Guides building MCP servers.", Files: 6, Bytes: 61200,
		Scripts:  []client.ImportScript{{Path: "scripts/evaluation.py", Kind: "python"}},
		Findings: []client.ImportFinding{{Kind: "env", File: "scripts/evaluation.py", Line: 31, Text: `api_key = os.environ["ANTHROPIC_API_KEY"]`}},
		Network:  []string{"https://modelcontextprotocol.io", "https://api.anthropic.com"}},
}

func (m *Mock) libraryHas(kind, name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.ContainsFunc(m.st.ws.Library, func(it client.LibraryItem) bool { return it.Kind == kind && it.Name == name })
}

func (m *Mock) ImportSources(ctx context.Context, project string) (*client.ImportLocations, error) {
	out := &client.ImportLocations{Skills: map[string]string{}}
	for _, a := range mockAgents {
		out.MCP = append(out.MCP, client.ImportLocation{Agent: a.id, Name: a.name, Path: a.file, Scope: "user"})
		if len(a.skills) > 0 {
			out.Skills[a.id] = "~/." + a.id + "/skills"
		}
	}
	return out, nil
}

func (m *Mock) PreviewImport(ctx context.Context, src client.ImportSource, o client.ImportOptions) (*client.ImportPlan, error) {
	return m.plan(src, o, true)
}

func (m *Mock) ImportLibrary(ctx context.Context, src client.ImportSource, o client.ImportOptions) (*client.ImportPlan, error) {
	p, err := m.plan(src, o, false)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var targets []string
	for _, pr := range m.st.ws.Programs {
		if pr.Installed && !slices.Contains(targets, pr.ID) {
			targets = append(targets, pr.ID)
		}
	}
	put := func(kind, name, desc string) {
		li := client.LibraryItem{ID: fmt.Sprintf("l-%s-%s", kind, name), Kind: kind, Name: name, Description: desc, Targets: targets, Updated: time.Now().UTC()}
		if i := slices.IndexFunc(m.st.ws.Library, func(x client.LibraryItem) bool { return x.Kind == kind && x.Name == name }); i >= 0 {
			li.Targets = m.st.ws.Library[i].Targets
			m.st.ws.Library[i] = li
		} else {
			m.st.ws.Library = append(m.st.ws.Library, li)
		}
	}
	for _, it := range p.MCP {
		if it.Action == client.ActionAdd || it.Action == client.ActionReplace {
			d := it.Runs
			if d == "" {
				d = it.URL
			}
			put("mcp", it.Name, d)
		}
	}
	for _, it := range p.Skills {
		if it.Action == client.ActionAdd || it.Action == client.ActionReplace {
			put("skill", it.Name, it.Description)
		}
	}
	m.notify(client.Change{Kind: "workspace"})
	return p, nil
}

func (m *Mock) SyncLibrary(ctx context.Context, dryRun bool, agents []string) (*client.SyncReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := &client.SyncReport{Changes: []client.SyncChange{}}
	for _, it := range m.st.ws.Library {
		if it.Kind != "mcp" && it.Kind != "skill" {
			continue
		}
		for _, a := range it.Targets {
			if len(agents) > 0 && !slices.Contains(agents, a) {
				continue
			}
			p := "~/." + a + "/skills/" + it.Name
			if it.Kind == "mcp" {
				p = "~/." + a + "/mcp.json"
			}
			r.Changes = append(r.Changes, client.SyncChange{Agent: a, Path: p, What: it.Kind + " +" + it.Name})
		}
	}
	return r, nil
}

// plan is the mock's plan for src; Only and Replace apply as agentd's do.
func (m *Mock) plan(src client.ImportSource, o client.ImportOptions, dry bool) (*client.ImportPlan, error) {
	if src.Skills {
		return m.planSkills(src, o, dry)
	}
	var servers []mcpServer
	var origin client.ImportOrigin
	switch src.Kind {
	case "text":
		s, err := ParseMCPConfig(src.Text, strings.TrimSpace(src.Name))
		if err != nil {
			return nil, err
		}
		servers, origin = s, client.ImportOrigin{Kind: "pasted"}
	case "file":
		f := strings.TrimSpace(src.Text)
		for _, a := range mockAgents {
			if a.file == f || filepath.Base(a.file) == filepath.Base(f) {
				s, _ := ParseMCPConfig(a.config, "")
				servers = s
			}
		}
		if servers == nil {
			return nil, fmt.Errorf("open %s: no such file", f)
		}
		origin = client.ImportOrigin{Kind: "file", Source: f}
	case "url":
		s, err := serverFromURL(src)
		if err != nil {
			return nil, err
		}
		servers, origin = []mcpServer{s}, client.ImportOrigin{Kind: "url", Source: s.URL}
	case "agents":
		for _, a := range mockAgents {
			if len(src.Agents) == 0 || slices.Contains(src.Agents, "all") || slices.Contains(src.Agents, a.id) {
				s, _ := ParseMCPConfig(a.config, "")
				for i := range s {
					s[i].Origin = a.name + " · " + a.file
				}
				servers = append(servers, s...)
			}
		}
		origin = client.ImportOrigin{Kind: "agent"}
	default:
		return nil, fmt.Errorf("unknown source %q", src.Kind)
	}
	w := client.WirePlan{DryRun: dry}
	seen := map[string]string{}
	for _, s := range servers {
		if len(o.Only) > 0 && !slices.Contains(o.Only, s.Name) {
			continue
		}
		it := mockServerItem(s, o.EnvRefs)
		it.Source = origin
		if origin.Kind == "agent" {
			it.Source.Path = s.Origin
		}
		switch k := s.key(); {
		case seen[s.Name] == k:
			it.Action, it.Reason = client.ActionDuplicate, "found twice in this import"
		case seen[s.Name] != "":
			it.Action, it.Reason = client.ActionConflict, "another server by this name is in this import"
		case m.libraryHas("mcp", s.Name) && o.Replace:
			it.Action, it.Current = client.ActionReplace, &client.WireServer{}
		case m.libraryHas("mcp", s.Name):
			it.Action, it.Reason, it.Current = client.ActionConflict, "the library has a different server by this name", &client.WireServer{}
		default:
			it.Action = client.ActionAdd
		}
		seen[s.Name] = s.key()
		w.MCP = append(w.MCP, it)
	}
	return client.CleanPlan(w), nil
}

// mockServerItem is what agentd says of a server: what it runs and
// reaches, the secrets in the clear and the variables it needs.
func mockServerItem(s mcpServer, refs bool) client.WireMCP {
	env := map[string]string{}
	for k, v := range s.Env {
		env[k] = v
	}
	it := client.WireMCP{Name: s.Name, From: s.Origin, Notes: nil,
		Server: client.WireServer{Command: s.Command, Args: s.Args, Env: env, URL: s.URL, Headers: s.Headers}}
	if s.Transport == "sse" {
		it.Server.Transport = "sse"
	}
	for _, k := range sortedKeys(env) {
		v := env[k]
		if client.IsSecretName(k) && !isReference(v) {
			if refs {
				env[k] = "${" + k + "}"
				it.Secrets = append(it.Secrets, fmt.Sprintf("env %s: moved out of the config; set %s in your environment", k, k))
			} else {
				it.Secrets = append(it.Secrets, "env "+k+" is written in the clear")
			}
		}
	}
	for _, v := range append(mapValues(env), mapValues(s.Headers)...) {
		for _, mm := range refVarRe.FindAllStringSubmatch(v, -1) {
			it.EnvNeeded = append(it.EnvNeeded, mm[1])
		}
	}
	it.EnvNeeded = uniq(it.EnvNeeded)
	sort.Strings(it.EnvNeeded)
	if s.URL != "" {
		it.Network = append(it.Network, s.URL)
		if remoteHTTP(s.URL) {
			it.Notes = append(it.Notes, "plain HTTP to a remote host")
		}
		if strings.Contains(s.URL, "linear.app") {
			it.OAuth = "it asks for a sign-in (HTTP 401); OAuth metadata at https://mcp.linear.app/.well-known/oauth-authorization-server: agents that support MCP OAuth sign in on first use"
		}
	} else {
		bin := strings.TrimSuffix(filepath.Base(s.Command), ".exe")
		it.Binary = bin
		pkg := ""
		for _, a := range s.Args {
			if !strings.HasPrefix(a, "-") && a != "run" {
				pkg = a
				break
			}
		}
		switch bin {
		case "npx", "bunx":
			it.Binary = "npm:" + pkg
			it.Notes = append(it.Notes, "downloads and runs the npm package "+pkg)
		case "uvx":
			it.Binary = "pypi:" + pkg
			it.Notes = append(it.Notes, "downloads and runs the Python package "+pkg)
		case "docker", "podman":
			it.Notes = append(it.Notes, "runs a container image (docker run …)")
		}
		if r, ok := registries[bin]; ok {
			it.Network = append(it.Network, r)
		}
		for _, a := range s.Args {
			it.Network = append(it.Network, urlRe.FindAllString(a, -1)...)
		}
	}
	if s.Disabled {
		it.Notes = append(it.Notes, "disabled in the source")
	}
	it.Network = uniq(it.Network)
	return it
}

var refVarRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func (m *Mock) planSkills(src client.ImportSource, o client.ImportOptions, dry bool) (*client.ImportPlan, error) {
	var items []client.ImportSkill
	origin := client.ImportOrigin{Kind: src.Kind, Source: strings.TrimSpace(src.Text), Ref: src.Ref, Path: src.Subpath}
	switch src.Kind {
	case "zip":
		data, err := base64.StdEncoding.DecodeString(src.Data)
		if err != nil {
			return nil, errors.New("the zip did not arrive whole")
		}
		items, err = ScanSkillZip(data)
		if err != nil {
			return nil, err
		}
		origin = client.ImportOrigin{Kind: "upload", Source: src.Name}
	case "folder":
		if strings.TrimSpace(src.Text) == "" {
			return nil, errors.New("give a folder or a .zip")
		}
		items = []client.ImportSkill{mockGitSkills[1]}
	case "git":
		raw := strings.TrimSpace(src.Text)
		if !gitURLRe.MatchString(strings.TrimSuffix(raw, "/")) {
			return nil, errors.New("give an https://, ssh:// or git@ repository URL")
		}
		time.Sleep(500 * time.Millisecond) // a clone takes a moment
		items = mockGitSkills
		origin.Commit = "3f2a9c1"
	case "agents":
		for _, a := range mockAgents {
			if len(src.Agents) == 0 || slices.Contains(src.Agents, "all") || slices.Contains(src.Agents, a.id) {
				items = append(items, a.skills...)
			}
		}
		origin.Kind = "agent"
	default:
		return nil, fmt.Errorf("unknown source %q", src.Kind)
	}
	p := &client.ImportPlan{DryRun: dry}
	for _, it := range items {
		if len(o.Only) > 0 && !slices.Contains(o.Only, it.Name) {
			continue
		}
		it.Source = origin
		switch {
		case m.libraryHas("skill", it.Name) && o.Replace:
			it.Action = client.ActionReplace
		case m.libraryHas("skill", it.Name):
			it.Action, it.Reason = client.ActionConflict, "the library has a different skill by this name"
		default:
			it.Action = client.ActionAdd
		}
		p.Skills = append(p.Skills, it)
	}
	if len(items) == 0 {
		p.Problems = append(p.Problems, "no SKILL.md found")
	}
	return p, nil
}

var gitURLRe = regexp.MustCompile(`^(https://|ssh://|file://|git@[\w.-]+:)[\w./~:@%+-]+$`)

// mcpServer is a server as found, values included (library.Server's shape).
type mcpServer struct {
	Name        string
	Command     string
	Args        []string
	Env         map[string]string
	URL         string
	Transport   string // stdio | http | sse
	Headers     map[string]string
	Disabled    bool
	Description string
	Tools       []string
	Origin      string
	// TokenEnv is Codex's bearer_token_env_var.
	TokenEnv string
}

// key tells two servers apart: the same name and config found twice (in
// several projects) is one.
func (s mcpServer) key() string {
	b, _ := json.Marshal([]any{s.Name, s.Command, s.Args, s.Env, s.URL, s.Transport, s.Headers})
	return string(b)
}

func str(v any) string { s, _ := v.(string); return s }

func strs(v any) []string {
	a, _ := v.([]any)
	var out []string
	for _, x := range a {
		if s, ok := x.(string); ok {
			out = append(out, s)
		} else if x != nil {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

func strMap(v any) map[string]string {
	m, _ := v.(map[string]any)
	if len(m) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, x := range m {
		if s, ok := x.(string); ok {
			out[k] = s
		} else {
			out[k] = fmt.Sprint(x)
		}
	}
	return out
}

func first(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

// serverFrom reads one server entry in any agent's schema: Claude Code,
// Claude Desktop, Cursor, VS Code, Gemini, Codex, OpenCode, Goose, Kimi,
// Copilot, Antigravity, Crush, Zed.
func serverFrom(name string, m map[string]any) (mcpServer, bool) {
	s := mcpServer{Name: name}
	switch c := first(m, "command", "cmd").(type) {
	case string:
		s.Command = c
	case []any: // OpenCode: the command line as one array
		if a := strs(c); len(a) > 0 {
			s.Command, s.Args = a[0], a[1:]
		}
	case map[string]any: // Zed: {"command": {"path", "args", "env"}}
		s.Command, s.Args, s.Env = str(c["path"]), strs(c["args"]), strMap(c["env"])
	}
	s.Args = append(s.Args, strs(m["args"])...)
	if s.Env == nil {
		s.Env = strMap(first(m, "env", "environment", "envs"))
	}
	s.Headers = strMap(first(m, "headers", "http_headers", "requestInit"))
	s.TokenEnv = str(m["bearer_token_env_var"])
	t := strings.ToLower(str(first(m, "type", "transport")))
	if u := str(m["httpUrl"]); u != "" {
		s.URL, t = u, "http"
	} else {
		s.URL = str(first(m, "url", "serverUrl", "uri", "endpoint"))
	}
	switch {
	case s.Command == "" && s.URL == "":
		return s, false
	case s.URL == "":
		s.Transport = "stdio"
	case t == "sse":
		s.Transport = "sse"
	case t == "" && strings.HasSuffix(strings.TrimRight(s.URL, "/"), "/sse"):
		s.Transport = "sse"
	default:
		s.Transport = "http"
	}
	if b, ok := m["disabled"].(bool); ok && b {
		s.Disabled = true
	}
	if b, ok := m["enabled"].(bool); ok && !b {
		s.Disabled = true
	}
	s.Description = str(first(m, "description", "name"))
	if s.Description == name {
		s.Description = ""
	}
	for _, k := range []string{"tools", "alwaysAllow", "autoApprove", "includeTools", "enabled_tools"} {
		for _, x := range strs(m[k]) {
			if x != "*" {
				s.Tools = append(s.Tools, x)
			}
		}
	}
	return s, true
}

// isServer tells a server entry from a map of them.
func isServer(m map[string]any) bool {
	for _, k := range []string{"command", "cmd", "url", "serverUrl", "httpUrl", "uri"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// serversIn reads a map of name → server.
func serversIn(v any, origin string) []mcpServer {
	m, _ := v.(map[string]any)
	var out []mcpServer
	for _, name := range sortedKeys(m) {
		if e, ok := m[name].(map[string]any); ok {
			if s, ok := serverFrom(name, e); ok {
				s.Origin = origin
				out = append(out, s)
			}
		}
	}
	return out
}

// ParseMCPConfig reads pasted MCP JSON (comments and trailing commas
// allowed): a whole agent config (Claude Desktop, Claude Code's
// ~/.claude.json with its projects, Cursor, Gemini, VS Code, OpenCode,
// Zed), the mcpServers object alone, a map of servers, one server, or a
// "name": {…} snippet. name names a lone server.
func ParseMCPConfig(text, name string) ([]mcpServer, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("nothing to read: paste an MCP config")
	}
	var root map[string]any
	err := json.Unmarshal(edit.StripJSONC([]byte(text)), &root)
	if err != nil && !strings.HasPrefix(text, "{") {
		// "github": {…} copied out of a bigger file
		err = json.Unmarshal(edit.StripJSONC([]byte("{"+strings.TrimRight(text, ", \n\t")+"}")), &root)
	}
	if err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	return serversOf(root, name, "")
}

func serversOf(root map[string]any, name, origin string) ([]mcpServer, error) {
	if isServer(root) {
		if name == "" {
			name = str(root["name"])
		}
		s, ok := serverFrom(name, root)
		if !ok {
			return nil, errors.New("no command or URL in that server")
		}
		if s.Name == "" {
			s.Name = deriveName(s)
		}
		s.Origin = origin
		return []mcpServer{s}, nil
	}
	var out []mcpServer
	found := false
	for _, k := range []string{"mcpServers", "servers", "mcp_servers", "context_servers", "extensions"} {
		if v, ok := root[k].(map[string]any); ok {
			found = true
			out = append(out, serversIn(v, origin)...)
		}
	}
	if v, ok := root["mcp"].(map[string]any); ok { // OpenCode, Crush
		found = true
		if inner, ok := v["servers"].(map[string]any); ok {
			v = inner
		}
		out = append(out, serversIn(v, origin)...)
	}
	if ps, ok := root["projects"].(map[string]any); ok { // ~/.claude.json
		for _, p := range sortedKeys(ps) {
			if pm, ok := ps[p].(map[string]any); ok {
				if v, ok := pm["mcpServers"].(map[string]any); ok && len(v) > 0 {
					found = true
					out = append(out, serversIn(v, p)...)
				}
			}
		}
	}
	if !found {
		out = serversIn(root, origin) // a bare map of servers
	}
	if len(out) == 0 {
		return nil, errors.New("no MCP servers found in that JSON")
	}
	return out, nil
}

var scopeRe = regexp.MustCompile(`^(@[^/]+/)?`)

// deriveName names a server from its package or host.
func deriveName(s mcpServer) string {
	if s.URL != "" {
		if u, err := url.Parse(s.URL); err == nil && u.Hostname() != "" {
			parts := strings.Split(u.Hostname(), ".")
			for _, p := range parts {
				if p != "www" && p != "mcp" && p != "api" && p != "server" {
					return p
				}
			}
			return parts[0]
		}
		return "remote"
	}
	for _, a := range s.Args {
		if strings.HasPrefix(a, "-") || strings.Contains(a, "://") || strings.HasPrefix(a, "/") {
			continue
		}
		if a == "run" || a == "exec" || a == "x" || a == "dlx" {
			continue
		}
		n := scopeRe.ReplaceAllString(a, "")
		if i := strings.LastIndex(n, "@"); i > 0 {
			n = n[:i]
		}
		n = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(n, "mcp-server-"), "server-"), "mcp-")
		n = strings.TrimSuffix(strings.TrimSuffix(n, "-mcp-server"), "-mcp")
		if n != "" {
			return n
		}
	}
	return strings.TrimSuffix(filepath.Base(s.Command), filepath.Ext(s.Command))
}

// serverFromURL is a remote server added by URL.
func serverFromURL(src client.ImportSource) (mcpServer, error) {
	raw := strings.TrimSpace(src.Text)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return mcpServer{}, errors.New("give an http:// or https:// URL")
	}
	s := mcpServer{URL: raw, Transport: "http", Name: strings.TrimSpace(src.Name)}
	if src.Transport == "sse" || src.Transport == "" && strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/sse") {
		s.Transport = "sse"
	}
	if s.Name == "" {
		s.Name = deriveName(s)
	}
	return s, nil
}

var scriptKinds = map[string]string{".sh": "shell", ".bash": "shell", ".zsh": "shell", ".py": "python", ".js": "node", ".mjs": "node",
	".cjs": "node", ".ts": "node", ".rb": "ruby", ".pl": "perl", ".ps1": "powershell", ".bat": "batch", ".cmd": "batch"}

var (
	downloadRe = regexp.MustCompile(`(?i)\b(curl|wget)\b[^|\n]*\|\s*(sudo\s+)?(ba|z)?sh\b`)
	credsRe    = regexp.MustCompile(`(?i)(~/\.aws|~/\.ssh|\.netrc|\bcredentials\b|keychain|id_rsa)`)
)

// ScanSkillZip reads the skills in a zip: each folder with a SKILL.md,
// its name and description from SKILL.md's front matter, its scripts,
// piped downloads, credential reads and the hosts its text names.
func ScanSkillZip(data []byte) ([]client.ImportSkill, error) {
	if len(data) > 64<<20 {
		return nil, errors.New("the zip is larger than 64 MB")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a zip: %w", err)
	}
	ok := func(n string) bool { return !strings.Contains(n, "__MACOSX/") && !strings.Contains(n, "..") }
	var roots []string
	for _, f := range zr.File {
		if n := strings.TrimPrefix(f.Name, "./"); ok(n) && !f.FileInfo().IsDir() && path.Base(n) == "SKILL.md" {
			roots = append(roots, path.Dir(n))
		}
	}
	sort.Strings(roots)
	var out []client.ImportSkill
	for _, root := range roots {
		prefix := ""
		if root != "." {
			prefix = root + "/"
		}
		it := client.ImportSkill{Name: path.Base(root)}
		var hosts []string
		for _, f := range zr.File {
			n := strings.TrimPrefix(f.Name, "./")
			if f.FileInfo().IsDir() || !strings.HasPrefix(n, prefix) || !ok(n) {
				continue
			}
			rel := strings.TrimPrefix(n, prefix)
			it.Files++
			it.Bytes += int64(f.UncompressedSize64)
			exec := f.Mode()&0o111 != 0
			if k, isScript := scriptKinds[strings.ToLower(path.Ext(rel))]; isScript || exec {
				if k == "" {
					k = "program"
				}
				it.Scripts = append(it.Scripts, client.ImportScript{Path: rel, Kind: k, Exec: exec})
			}
			if f.UncompressedSize64 > 256<<10 {
				continue
			}
			r, err := f.Open()
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(io.LimitReader(r, 256<<10))
			r.Close()
			text := string(b)
			if rel == "SKILL.md" {
				if name, desc := frontmatter(text); name != "" || desc != "" {
					if name != "" {
						it.Name = name
					}
					it.Description = desc
				}
			}
			for i, line := range strings.Split(text, "\n") {
				switch {
				case downloadRe.MatchString(line):
					it.Findings = append(it.Findings, client.ImportFinding{Kind: "download", File: rel, Line: i + 1, Text: strings.TrimSpace(line)})
				case credsRe.MatchString(line):
					it.Findings = append(it.Findings, client.ImportFinding{Kind: "credentials", File: rel, Line: i + 1, Text: strings.TrimSpace(line)})
				}
			}
			for _, u := range urlRe.FindAllString(text, -1) {
				hosts = append(hosts, hostOf(u))
			}
		}
		it.Network = uniq(hosts)
		out = append(out, it)
	}
	return out, nil
}

// frontmatter reads SKILL.md's name and description.
func frontmatter(md string) (name, desc string) {
	md = strings.TrimPrefix(md, "\ufeff")
	if !strings.HasPrefix(md, "---") {
		return
	}
	end := strings.Index(md[3:], "\n---")
	if end < 0 {
		return
	}
	key := ""
	for _, line := range strings.Split(md[3:3+end], "\n") {
		line = strings.TrimRight(line, "\r")
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			if t := strings.TrimSpace(line); key == "description" && t != "" {
				desc = strings.TrimSpace(desc + " " + t)
			}
			continue
		}
		key, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		switch key {
		case "name":
			name = v
		case "description":
			if v != ">" && v != "|" && v != ">-" && v != "|-" {
				desc = v
			}
		}
	}
	return
}
