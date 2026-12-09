package library

// MCP import: servers from a pasted config (Claude Desktop / Claude Code
// mcpServers, VS Code / Cursor servers, Codex [mcp_servers.*], OpenCode,
// Zed, a bare entry), from a remote endpoint's URL, and from the agents'
// own config files. Each is normalized to the library's Server, with
// references to environment variables in one spelling, ${VAR}.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
	"paddock/internal/netproxy"
)

// MCPSource says where servers are imported from: one of Text, File, URL
// or Agents.
type MCPSource struct {
	Text string `json:"text,omitempty"` // a pasted config (JSON, JSONC or TOML)
	File string `json:"file,omitempty"` // a config file on this machine
	// URL is a remote MCP server's endpoint (streamable HTTP or SSE).
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"` // http | sse; "" asks the server
	Headers   map[string]string `json:"headers,omitempty"`
	NoProbe   bool              `json:"no_probe,omitempty"` // don't contact the URL or start the server
	// Name names a URL's server, or a pasted single entry.
	Name string `json:"name,omitempty"`
	// Agents are agents (ids from the catalog, or claude-desktop, cursor,
	// vscode, windsurf; "all" for every one) whose servers are imported.
	Agents []string `json:"agents,omitempty"`
	// Project is a project folder whose servers are imported too (Claude
	// Code's project scope and .mcp.json, Cursor's .cursor/mcp.json).
	Project string `json:"project,omitempty"`
}

// found is a server read from a source.
type found struct {
	name  string
	s     Server
	from  string
	notes []string
	oauth string
	prov  Provenance
}

// ImportMCP plans an import from src and, unless o.DryRun, writes it to
// the library's mcp.json.
func ImportMCP(ctx context.Context, e agentcfg.Env, src MCPSource, o Options) (*Plan, error) {
	fs, notes, err := readMCPSource(ctx, e, src)
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	p := &Plan{DryRun: o.DryRun, Problems: notes}
	if err := planMCP(e, fs, o, p); err != nil {
		return nil, err
	}
	if !src.NoProbe {
		checkPlan(ctx, p)
	}
	if o.DryRun {
		return p, nil
	}
	return p, applyMCP(e, p)
}

func readMCPSource(ctx context.Context, e agentcfg.Env, src MCPSource) ([]found, []string, error) {
	now := time.Now().UTC().Truncate(time.Second)
	n := 0
	for _, set := range []bool{src.Text != "", src.File != "", src.URL != "", len(src.Agents) > 0} {
		if set {
			n++
		}
	}
	if n != 1 {
		return nil, nil, errors.New("import MCP servers from one of: pasted text, a file, a URL or agents")
	}
	switch {
	case src.Text != "", src.File != "":
		data, from, prov := []byte(src.Text), "pasted", Provenance{Kind: "pasted", When: now}
		if src.File != "" {
			abs, _ := filepath.Abs(src.File)
			b, err := readLimited(abs, maxConfig)
			if err != nil {
				return nil, nil, err
			}
			data, from, prov = b, trimHome(e, abs), Provenance{Kind: "file", Source: abs, When: now}
		}
		fs, err := parseMCPConfig(data, src.Name)
		if err != nil {
			return nil, nil, err
		}
		for i := range fs {
			fs[i].from, fs[i].prov = from, prov
		}
		return fs, nil, nil
	case src.URL != "":
		f, err := fromURL(ctx, src)
		if err != nil {
			return nil, nil, err
		}
		f.prov = Provenance{Kind: "url", Source: f.s.URL, When: now}
		return []found{f}, nil, nil
	}
	return fromAgents(e, src.Agents, src.Project, now)
}

const maxConfig = 8 << 20 // a config file read whole; ~/.claude.json grows large

func readLimited(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%s is larger than %d MiB", path, max>>20)
	}
	return b, nil
}

// ---- configs ----

// decodeConfig reads JSON/JSONC or TOML into a map.
func decodeConfig(data []byte) (map[string]any, error) {
	t := bytes.TrimSpace(data)
	if len(t) == 0 {
		return nil, errors.New("the config is empty")
	}
	if t[0] == '{' {
		var m map[string]any
		if err := json.Unmarshal(edit.StripJSONC(t), &m); err != nil {
			return nil, fmt.Errorf("not valid JSON: %w", err)
		}
		return m, nil
	}
	m, err := decodeTOML(t)
	if err != nil {
		return nil, fmt.Errorf("neither JSON nor TOML: %w", err)
	}
	return m, nil
}

// parseMCPConfig finds the servers in a pasted config of any known shape.
func parseMCPConfig(data []byte, name string) ([]found, error) {
	m, err := decodeConfig(data)
	if err != nil {
		return nil, err
	}
	entries, err := serversIn(m, name)
	if err != nil {
		return nil, err
	}
	return normalizeAll(entries), nil
}

// serversIn is the name→entry map in a config, whatever its shape.
func serversIn(m map[string]any, name string) (map[string]any, error) {
	for _, k := range []string{"mcpServers", "servers", "mcp_servers", "context_servers"} {
		if s, ok := m[k].(map[string]any); ok {
			return s, nil
		}
	}
	if mcp, ok := m["mcp"].(map[string]any); ok { // OpenCode, Crush
		if s, ok := mcp["servers"].(map[string]any); ok {
			return s, nil
		}
		return onlyEntries(mcp), nil
	}
	if looksLikeEntry(m) {
		if name == "" {
			name = guessName(m)
		}
		return map[string]any{name: m}, nil
	}
	if e := onlyEntries(m); len(e) > 0 && len(e) == len(m) {
		return e, nil
	}
	return nil, errors.New("no MCP servers found: expected mcpServers, servers, [mcp_servers.*] or a server entry")
}

func looksLikeEntry(m map[string]any) bool {
	for _, k := range []string{"command", "cmd", "url", "httpUrl", "serverUrl", "uri"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func onlyEntries(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if e, ok := v.(map[string]any); ok && looksLikeEntry(e) {
			out[k] = e
		}
	}
	return out
}

func guessName(m map[string]any) string {
	if u := firstString(m, "url", "httpUrl", "serverUrl", "uri"); u != "" {
		return nameFromURL(u)
	}
	s, _ := normalize(m)
	for _, a := range s.Args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if n := nameFromPackage(a); n != "" {
			return n
		}
	}
	return sanitizeName(filepath.Base(s.Command))
}

var nonName = regexp.MustCompile(`[^a-z0-9_-]+`)

func sanitizeName(s string) string {
	s = strings.Trim(nonName.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		return "server"
	}
	return s
}

// nameFromPackage: @modelcontextprotocol/server-github@1 → github.
func nameFromPackage(a string) string {
	a = strings.TrimPrefix(a, "@")
	if i := strings.LastIndex(a, "@"); i > 0 {
		a = a[:i]
	}
	if i := strings.LastIndex(a, "/"); i >= 0 {
		a = a[i+1:]
	}
	for _, p := range []string{"mcp-server-", "server-", "mcp-"} {
		a = strings.TrimPrefix(a, p)
	}
	a = strings.TrimSuffix(strings.TrimSuffix(a, "-mcp"), "-server")
	return sanitizeName(a)
}

// nameFromURL: https://mcp.linear.app/sse → linear.
func nameFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "remote"
	}
	if net.ParseIP(u.Hostname()) != nil || u.Hostname() == "localhost" {
		return "remote"
	}
	parts := strings.Split(u.Hostname(), ".")
	for len(parts) > 2 && (parts[0] == "www" || parts[0] == "mcp" || parts[0] == "api") {
		parts = parts[1:]
	}
	if len(parts) >= 2 {
		return sanitizeName(parts[len(parts)-2])
	}
	return sanitizeName(parts[0])
}

func normalizeAll(entries map[string]any) []found {
	var out []found
	for _, n := range sortedKeys(entries) {
		f := found{name: n}
		m, ok := entries[n].(map[string]any)
		if !ok {
			f.notes = []string{"not a server entry"}
			out = append(out, f)
			continue
		}
		s, notes := normalize(m)
		f.s, f.notes = s, notes
		if _, ok := m["oauth"]; ok {
			f.oauth = "the source configured OAuth for it: sign in again in each agent"
		}
		out = append(out, f)
	}
	return out
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func strs(v any) []string {
	a, _ := v.([]any)
	var out []string
	for _, x := range a {
		switch t := x.(type) {
		case string:
			out = append(out, t)
		case nil:
		default:
			out = append(out, fmt.Sprint(t))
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
		switch t := x.(type) {
		case string:
			out[k] = t
		case nil:
		default:
			out[k] = fmt.Sprint(t)
		}
	}
	return out
}

// normalize reads one entry of any agent's schema into a Server.
func normalize(m map[string]any) (Server, []string) {
	var s Server
	var notes []string
	switch c := firstOf(m, "command", "cmd").(type) {
	case string:
		s.Command = c
	case []any: // OpenCode: the command and its arguments in one array
		if a := strs(c); len(a) > 0 {
			s.Command, s.Args = a[0], a[1:]
		}
	case map[string]any: // Zed: {path, args, env}
		s.Command = firstString(c, "path", "command")
		s.Args = strs(c["args"])
		s.Env = strMap(c["env"])
	}
	s.Args = append(s.Args, strs(m["args"])...)
	for _, k := range []string{"env", "environment", "envs"} {
		for ek, ev := range strMap(m[k]) {
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env[ek] = ev
		}
	}
	// Codex: variables passed through by name
	envVars, _ := m["env_vars"].([]any)
	for _, v := range envVars {
		n, _ := v.(string)
		if t, ok := v.(map[string]any); ok {
			n, _ = t["name"].(string)
		}
		if n != "" {
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env[n] = "${" + n + "}"
		}
	}
	s.URL = firstString(m, "url", "httpUrl", "serverUrl", "uri", "endpoint")
	for _, k := range []string{"headers", "http_headers"} {
		for hk, hv := range strMap(m[k]) {
			if s.Headers == nil {
				s.Headers = map[string]string{}
			}
			s.Headers[hk] = hv
		}
	}
	for hk, v := range strMap(m["env_http_headers"]) { // Codex: header ← variable
		if s.Headers == nil {
			s.Headers = map[string]string{}
		}
		s.Headers[hk] = "${" + v + "}"
	}
	if v, _ := m["bearer_token_env_var"].(string); v != "" {
		if s.Headers == nil {
			s.Headers = map[string]string{}
		}
		s.Headers["Authorization"] = "Bearer ${" + v + "}"
	}
	t := strings.ToLower(firstString(m, "type", "transport"))
	switch {
	case s.URL == "":
	case t == "sse":
		s.Transport = "sse"
	case t == "" && m["httpUrl"] == nil && strings.HasSuffix(strings.TrimRight(urlPath(s.URL), "/"), "/sse"):
		s.Transport = "sse"
	}
	if s.URL != "" && s.Command != "" {
		notes = append(notes, "has both a command and a URL: the URL is kept")
		s.Command, s.Args, s.Env = "", nil, nil
	}
	if d, _ := m["disabled"].(bool); d {
		notes = append(notes, "disabled in the source")
	}
	if en, ok := m["enabled"].(bool); ok && !en {
		notes = append(notes, "disabled in the source")
	}
	if cwd := firstString(m, "cwd"); cwd != "" {
		notes = append(notes, "the source runs it in "+cwd+"; agents start it in their own folder")
	}
	s.Env, notes = normRefs(s.Env, notes)
	s.Headers, notes = normRefs(s.Headers, notes)
	for i, a := range s.Args {
		s.Args[i] = normRef(a)
	}
	return s, notes
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return nil
}

func urlPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Path
}

var (
	refCursor   = regexp.MustCompile(`\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}`) // Cursor, VS Code
	refOpenCode = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)   // OpenCode
	refBare     = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*)$`)       // $VAR alone
	refLib      = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)     // the library's ${VAR}
	refInput    = regexp.MustCompile(`\$\{input:[^}]*\}`)                  // VS Code prompts
)

// normRef spells every reference to a variable as ${VAR}.
func normRef(v string) string {
	v = refCursor.ReplaceAllString(v, "$${$1}")
	v = refOpenCode.ReplaceAllStringFunc(v, func(s string) string {
		return "${" + refOpenCode.FindStringSubmatch(s)[1] + "}"
	})
	return refBare.ReplaceAllString(v, "$${$1}")
}

func normRefs(m map[string]string, notes []string) (map[string]string, []string) {
	for k, v := range m {
		m[k] = normRef(v)
		if refInput.MatchString(v) {
			notes = append(notes, k+" asks VS Code for an input ("+refInput.FindString(v)+"): set it by hand")
		}
	}
	return m, notes
}

// ---- secrets ----

var (
	secretKey   = regexp.MustCompile(`(?i)(token|secret|passw|api[_-]?key|apikey|access[_-]?key|private[_-]?key|credential|auth|cookie|session|_pat$|^pat$)`)
	secretValue = regexp.MustCompile(`^(gh[pousr]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|glpat-[\w-]{20,}|sk-[\w-]{20,}|sk_(live|test)_\w{10,}|xox[abpr]-[\w-]{10,}|AKIA[0-9A-Z]{16}|AIza[\w-]{30,}|eyJ[\w-]{10,}\.[\w-]{10,}\.[\w-]+|(?i:bearer|token|basic) +[^\s$]{8,})$`)
)

// literalSecret reports whether v under key k looks like a credential
// written in the clear.
func literalSecret(k, v string) bool {
	if v == "" || refLib.MatchString(v) || refInput.MatchString(v) {
		return false
	}
	return secretValue.MatchString(v) || (secretKey.MatchString(k) && len(v) >= 8 && !strings.ContainsAny(v, " /") && v != "true" && v != "false")
}

// envVarName makes a variable name from parts: github + token → GITHUB_TOKEN.
func envVarName(parts ...string) string {
	s := strings.ToUpper(strings.Join(parts, "_"))
	s = regexp.MustCompile(`[^A-Z0-9_]+`).ReplaceAllString(s, "_")
	s = strings.Trim(regexp.MustCompile(`_+`).ReplaceAllString(s, "_"), "_")
	if s == "" || s[0] >= '0' && s[0] <= '9' {
		s = "MCP_" + s
	}
	return s
}

// secretsOf lists literal secrets in s; with refs set it replaces each
// with a ${VAR} reference and lists the variables to set.
func secretsOf(name string, s *Server, refs bool) (lits, vars []string) {
	for _, k := range sortedKeys(s.Env) {
		if literalSecret(k, s.Env[k]) {
			if refs {
				v := envVarName(k)
				s.Env[k] = "${" + v + "}"
				lits = append(lits, fmt.Sprintf("env %s: moved out of the config; set %s in your environment", k, v))
				continue
			}
			lits = append(lits, "env "+k+" is written in the clear")
		}
	}
	for _, k := range sortedKeys(s.Headers) {
		h := s.Headers[k]
		if !literalSecret(k, h) {
			continue
		}
		if refs {
			v := envVarName(name, strings.TrimPrefix(strings.ToLower(k), "x-"))
			if strings.EqualFold(k, "authorization") {
				v = envVarName(name, "token")
			}
			if sch, _, ok := strings.Cut(h, " "); ok && regexp.MustCompile(`(?i)^(bearer|token|basic)$`).MatchString(sch) {
				s.Headers[k] = sch + " ${" + v + "}"
			} else {
				s.Headers[k] = "${" + v + "}"
			}
			lits = append(lits, fmt.Sprintf("header %s: moved out of the config; set %s in your environment", k, v))
			continue
		}
		lits = append(lits, "header "+k+" is written in the clear")
	}
	return lits, referencedVars(*s)
}

func referencedVars(s Server) []string {
	var vars []string
	scan := func(v string) {
		for _, m := range refLib.FindAllStringSubmatch(v, -1) {
			vars = append(vars, m[1])
		}
	}
	for _, v := range s.Env {
		scan(v)
	}
	for _, v := range s.Headers {
		scan(v)
	}
	for _, a := range s.Args {
		scan(a)
	}
	if len(vars) == 0 {
		return nil
	}
	return sortedUniq(vars)
}

// ---- what a server runs and reaches ----

func commandLine(s Server) string {
	if s.remote() {
		return ""
	}
	parts := []string{quoteArg(s.Command)}
	for _, a := range s.Args {
		parts = append(parts, quoteArg(a))
	}
	return strings.Join(parts, " ")
}

func quoteArg(a string) string {
	if a != "" && !strings.ContainsAny(a, " \t\"'$`\\|&;<>(){}*?") {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

var urlInText = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"'<>)\]}]+`)

// binaryOf is the program a stdio server runs and what it fetches: npx
// -y pkg runs pkg from npm.
func binaryOf(s Server) (bin string, notes []string) {
	if s.remote() {
		return "", nil
	}
	bin = filepath.Base(s.Command)
	pkg := ""
	for i, a := range s.Args {
		if strings.HasPrefix(a, "-") {
			if a == "--from" || a == "--package" || a == "-p" { // uvx --from, npx -p
				if i+1 < len(s.Args) {
					pkg = s.Args[i+1]
				}
			}
			continue
		}
		if pkg == "" {
			pkg = a
		}
		break
	}
	switch strings.TrimSuffix(bin, ".cmd") {
	case "npx", "bunx", "pnpx":
		notes = append(notes, "downloads and runs the npm package "+pkg)
	case "uvx", "pipx":
		notes = append(notes, "downloads and runs the Python package "+pkg)
	case "docker", "podman":
		notes = append(notes, "runs a container image (docker run …)")
	case "sh", "bash", "zsh", "cmd", "powershell", "pwsh":
		notes = append(notes, "runs a shell command line")
	}
	return bin, notes
}

func networkOf(s Server) []string {
	var out []string
	if s.URL != "" {
		out = append(out, s.URL)
	}
	for _, a := range s.Args {
		out = append(out, urlInText.FindAllString(a, -1)...)
	}
	for _, v := range s.Env {
		out = append(out, urlInText.FindAllString(v, -1)...)
	}
	if len(out) == 0 {
		return nil
	}
	return sortedUniq(out)
}

// key is what makes two servers the same one: the endpoint, or the
// command line.
func (s Server) key() string {
	if s.remote() {
		return "url " + strings.TrimRight(s.URL, "/")
	}
	return "cmd " + commandLine(s)
}

func sameServer(a, b Server) bool {
	if a.Transport == "http" {
		a.Transport = ""
	}
	if b.Transport == "http" {
		b.Transport = ""
	}
	return digest(a) == digest(b)
}

// ---- planning and writing ----

func planMCP(e agentcfg.Env, fs []found, o Options, p *Plan) error {
	l, err := Load(Dir(e))
	if err != nil {
		return err
	}
	byKey := map[string]string{}
	for _, n := range sortedKeys(l.Servers) {
		byKey[l.Servers[n].key()] = n
	}
	taken := map[string]int{} // name → index of the item taking it in this import
	for _, f := range fs {
		f.s = portable(f.s) // `cmd /c npx …` is the library's `npx …`
		if !o.wants(f.name) {
			continue
		}
		it := MCPItem{Name: f.name, Server: f.s, From: f.from, Notes: f.notes, OAuth: f.oauth, Source: f.prov}
		switch {
		case f.name == "" || f.name != strings.TrimSpace(f.name) || strings.ContainsAny(f.name, "./\\\"'"):
			it.Action, it.Reason = Invalid, fmt.Sprintf("%q can't be a server's name", f.name)
		case f.s.Command == "" && f.s.URL == "":
			it.Action, it.Reason = Invalid, "it has neither a command nor a URL"
		}
		if it.Action == Invalid {
			p.MCP = append(p.MCP, it)
			continue
		}
		refs := o.EnvRefs || f.prov.EnvRefs
		it.Source.EnvRefs = refs
		it.Secrets, it.EnvNeeded = secretsOf(f.name, &it.Server, refs)
		it.Runs = commandLine(it.Server)
		var more []string
		it.Binary, more = binaryOf(it.Server)
		it.Notes = append(it.Notes, more...)
		it.Network = networkOf(it.Server)
		if i, dup := taken[f.name]; dup {
			prev := p.MCP[i]
			if sameServer(prev.Server, it.Server) {
				it.Action, it.Reason = Duplicate, "the same server is also in "+prev.From
			} else {
				it.Action, it.Reason = Conflict, "another server by this name comes from "+prev.From
			}
			p.MCP = append(p.MCP, it)
			continue
		}
		cur, has := l.Servers[f.name]
		switch {
		case has && sameServer(cur, it.Server):
			it.Action = Unchanged
		case has:
			c := cur
			it.Current = &c
			if o.Replace {
				it.Action, it.Reason = Replace, "replaces the library's server by this name"
			} else {
				it.Action, it.Reason = Conflict, "the library has a different server by this name (replace to overwrite)"
			}
		default:
			if other, ok := byKey[it.Server.key()]; ok && other != f.name {
				it.Action, it.Reason = Duplicate, "the library has it as "+other
			} else {
				it.Action = Add
			}
		}
		if it.Action == Add || it.Action == Replace || it.Action == Unchanged {
			taken[f.name] = len(p.MCP)
			byKey[it.Server.key()] = f.name
		}
		p.MCP = append(p.MCP, it)
	}
	if len(p.MCP) == 0 {
		p.problem("no MCP servers to import")
	}
	return nil
}

// serverValue is s as written in mcp.json.
func serverValue(s Server) map[string]any {
	b, _ := json.Marshal(s)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

const mcpTemplate = "{\n  // \"name\": {\"command\": \"npx\", \"args\": [\"-y\", \"pkg\"], \"env\": {}}\n  // \"name\": {\"url\": \"https://…/mcp\", \"transport\": \"http\", \"headers\": {}}\n  \"servers\": {}\n}\n"

func applyMCP(e agentcfg.Env, p *Plan) error {
	if !p.Changed() {
		return nil
	}
	dir := Dir(e)
	path := filepath.Join(dir, "mcp.json")
	orig, err := edit.Read(path)
	if err != nil {
		return err
	}
	if orig == nil {
		orig = []byte(mcpTemplate)
	}
	d, err := edit.Open(edit.JSON, orig)
	if err != nil {
		return err
	}
	src, err := loadSources(dir)
	if err != nil {
		return err
	}
	for _, it := range p.MCP {
		if it.Action != Add && it.Action != Replace {
			continue
		}
		_ = d.Delete("mcpServers", it.Name)
		_ = d.Delete("servers", it.Name)
		if err := d.Set(serverValue(it.Server), "servers", it.Name); err != nil {
			return err
		}
		pv := it.Source
		pv.Hash = digest(it.Server)
		src.MCP[it.Name] = pv
	}
	if err := edit.WriteAtomic(path, d.Bytes()); err != nil {
		return err
	}
	return src.save(dir)
}

// ---- a remote server's URL ----

var probeClient = netproxy.Client(10 * time.Second)

func fromURL(ctx context.Context, src MCPSource) (found, error) {
	u, err := url.Parse(strings.TrimSpace(src.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return found{}, fmt.Errorf("%q isn't an http(s) URL of an MCP server", src.URL)
	}
	if u.User != nil {
		return found{}, errors.New("leave credentials out of the URL: give them as a header")
	}
	f := found{name: src.Name, from: u.String()}
	if f.name == "" {
		f.name = nameFromURL(u.String())
	}
	f.s = Server{URL: u.String(), Headers: map[string]string{}}
	for k, v := range src.Headers {
		f.s.Headers[http.CanonicalHeaderKey(k)] = normRef(v)
	}
	if len(f.s.Headers) == 0 {
		f.s.Headers = nil
	}
	switch strings.ToLower(src.Transport) {
	case "sse":
		f.s.Transport = "sse"
	case "http", "streamable-http", "streamable_http":
	case "":
		if strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/sse") {
			f.s.Transport = "sse"
		}
		if src.NoProbe {
			f.notes = append(f.notes, "not contacted: the transport is guessed from the URL")
			break
		}
		t, notes, oauth := probeMCP(ctx, f.s)
		f.notes, f.oauth = append(f.notes, notes...), oauth
		if t != "" {
			f.s.Transport = t
		}
	default:
		return found{}, fmt.Errorf("transport %q: http or sse", src.Transport)
	}
	if f.s.Transport == "http" {
		f.s.Transport = ""
	}
	return f, nil
}

// probeMCP asks the endpoint which transport it speaks: an initialize
// POST answered is streamable HTTP; a GET answered with an event stream
// is the older SSE transport. A 401 says it wants a sign-in.
func probeMCP(ctx context.Context, s Server) (transport string, notes []string, oauth string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	hdr := func(r *http.Request) {
		for k, v := range s.Headers {
			if !refLib.MatchString(v) { // a reference can't be sent: its value is the agent's
				r.Header.Set(k, v)
			}
		}
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"paddock-library","version":"1"}}}`
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	hdr(req)
	resp, err := probeClient.Do(req)
	if err != nil {
		return "", []string{"couldn't reach it (" + shortErr(err) + "): the transport is guessed from the URL"}, ""
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		oauth = "it asks for a sign-in (HTTP " + fmt.Sprint(resp.StatusCode) + ")"
		if w := resp.Header.Get("WWW-Authenticate"); w != "" {
			if m := regexp.MustCompile(`resource_metadata="?([^",\s]+)`).FindStringSubmatch(w); m != nil {
				oauth += "; OAuth metadata at " + m[1] + ": agents that support MCP OAuth sign in on first use"
			} else {
				oauth += "; give a token as an Authorization header, or sign in from the agent"
			}
		}
		return "", nil, oauth
	case resp.StatusCode/100 == 2 && (strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/event-stream")):
		return "http", []string{"answers streamable HTTP"}, ""
	}
	// the older transport: GET opens an event stream
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	req.Header.Set("Accept", "text/event-stream")
	hdr(req)
	resp, err = probeClient.Do(req)
	if err != nil {
		return "", []string{"couldn't reach it (" + shortErr(err) + ")"}, ""
	}
	defer resp.Body.Close() // an event stream is left unread: closing ends it
	if resp.StatusCode/100 == 2 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return "sse", []string{"answers the SSE transport"}, ""
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return "", nil, "it asks for a sign-in (HTTP 401)"
	}
	return "", []string{fmt.Sprintf("didn't answer as an MCP server (HTTP %d): check the URL", resp.StatusCode)}, ""
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 120 {
		s = s[:120] + "…"
	}
	return s
}

// ---- the agents' own configs ----

// MCPLocation is a config file an agent keeps servers in.
type MCPLocation struct {
	Agent string   `json:"agent"`
	Name  string   `json:"name"`
	Path  string   `json:"path"`
	Scope string   `json:"scope,omitempty"` // user | project:<dir>
	Key   []string `json:"key"`             // where the servers are in it
}

// extraApps are apps outside the agent catalog that keep MCP servers.
var extraApps = []struct{ id, name string }{
	{"claude-desktop", "Claude Desktop"}, {"cursor", "Cursor"}, {"vscode", "VS Code"}, {"windsurf", "Windsurf"},
}

// MCPLocations is every place an agent (or app) here keeps MCP servers,
// with project-scoped ones for project when it is set.
func MCPLocations(e agentcfg.Env, project string) []MCPLocation {
	var out []MCPLocation
	for _, a := range agentcfg.Agents {
		f := a.Files(e)
		if f.MCP == "" || f.MCPFormat == "goose" { // Goose's YAML isn't read here
			continue
		}
		out = append(out, MCPLocation{Agent: a.ID, Name: a.Name, Path: f.MCP, Scope: "user", Key: f.MCPKey})
		if a.ID == "claude" && project != "" {
			out = append(out,
				MCPLocation{Agent: "claude", Name: a.Name, Path: f.MCP, Scope: "project:" + project, Key: []string{"projects", project, "mcpServers"}},
				MCPLocation{Agent: "claude", Name: a.Name, Path: filepath.Join(project, ".mcp.json"), Scope: "project:" + project, Key: []string{"mcpServers"}})
		}
	}
	var desktop, code string
	switch e.GOOS {
	case "darwin":
		desktop = filepath.Join(e.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
		code = filepath.Join(e.Home, "Library", "Application Support", "Code", "User", "mcp.json")
	case "windows":
		appData := filepath.Join(e.Home, "AppData", "Roaming")
		if e.Getenv != nil && e.Getenv("APPDATA") != "" {
			appData = e.Getenv("APPDATA")
		}
		desktop = filepath.Join(appData, "Claude", "claude_desktop_config.json")
		code = filepath.Join(appData, "Code", "User", "mcp.json")
	default:
		desktop = filepath.Join(e.Home, ".config", "Claude", "claude_desktop_config.json")
		code = filepath.Join(e.Home, ".config", "Code", "User", "mcp.json")
	}
	out = append(out,
		MCPLocation{Agent: "claude-desktop", Name: "Claude Desktop", Path: desktop, Scope: "user", Key: []string{"mcpServers"}},
		MCPLocation{Agent: "cursor", Name: "Cursor", Path: filepath.Join(e.Home, ".cursor", "mcp.json"), Scope: "user", Key: []string{"mcpServers"}},
		MCPLocation{Agent: "vscode", Name: "VS Code", Path: code, Scope: "user", Key: []string{"servers"}},
		MCPLocation{Agent: "windsurf", Name: "Windsurf", Path: filepath.Join(e.Home, ".codeium", "windsurf", "mcp_config.json"), Scope: "user", Key: []string{"mcpServers"}})
	if project != "" {
		out = append(out,
			MCPLocation{Agent: "cursor", Name: "Cursor", Path: filepath.Join(project, ".cursor", "mcp.json"), Scope: "project:" + project, Key: []string{"mcpServers"}},
			MCPLocation{Agent: "vscode", Name: "VS Code", Path: filepath.Join(project, ".vscode", "mcp.json"), Scope: "project:" + project, Key: []string{"servers"}})
	}
	return out
}

func knownSource(id string) bool {
	if agentcfg.Find(id) != nil {
		return true
	}
	for _, x := range extraApps {
		if x.id == id {
			return true
		}
	}
	return false
}

func fromAgents(e agentcfg.Env, ids []string, project string, now time.Time) ([]found, []string, error) {
	if project != "" {
		project, _ = filepath.Abs(project)
	}
	all := len(ids) == 1 && ids[0] == "all"
	want := map[string]bool{}
	for _, id := range ids {
		if a := agentcfg.Find(id); a != nil {
			id = a.ID
		} else if !all && !knownSource(id) {
			return nil, nil, fmt.Errorf("unknown agent %q", id)
		}
		want[id] = true
	}
	st, _ := loadState(e)
	var out []found
	var notes []string
	for _, loc := range MCPLocations(e, project) {
		if !all && !want[loc.Agent] {
			continue
		}
		data, err := edit.Read(loc.Path)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", trimHome(e, loc.Path), err))
			continue
		}
		if data == nil {
			continue
		}
		fs, err := serversAt(data, loc)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", trimHome(e, loc.Path), err))
			continue
		}
		mine := map[string]bool{}
		if g := st[loc.Agent]; g != nil && loc.Scope == "user" {
			for _, n := range g.MCP {
				mine[n] = true
			}
		}
		for _, f := range fs {
			if mine[f.name] || f.name == "paddock" { // Paddock's own: the library's already
				continue
			}
			f.from = loc.Name + " (" + trimHome(e, loc.Path)
			if loc.Scope != "user" {
				f.from += ", " + loc.Scope
			}
			f.from += ")"
			f.prov = Provenance{Kind: "agent", Source: loc.Agent, Path: loc.Path, Scope: loc.Scope, When: now}
			out = append(out, f)
		}
	}
	return out, notes, nil
}

// serversAt reads the servers at loc's key in its file's data.
func serversAt(data []byte, loc MCPLocation) ([]found, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	m, err := decodeConfig(data)
	if err != nil {
		return nil, err
	}
	var cur any = m
	for _, k := range loc.Key {
		mm, _ := cur.(map[string]any)
		cur = mm[k]
	}
	entries, _ := cur.(map[string]any)
	if entries == nil && loc.Agent == "opencode" { // OpenCode 1: straight under mcp
		mcp, _ := m["mcp"].(map[string]any)
		entries = onlyEntries(mcp)
	}
	return normalizeAll(entries), nil
}
