package client

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Importing into the library (docs/archive/CONCEPTS-愿景-2026-11.md §4, Library): MCP servers from
// pasted config, a config file, a URL or the installed agents; skills from
// a folder, a zip, a git repository or the agents' skills folders. Every
// import is a plan first: a dry run (preview) says, per item, what the
// import would do (add, replace, unchanged, conflict, duplicate…), what it
// runs and fetches, the hosts it reaches, the secrets written in the clear
// and the variables it needs. The import is the same call with the names
// the user picked (Options.Only); syncing to the agents is a separate call.
//
// Live talks to agentd's Library API (docs/archive/PLAN-旧版.md, "Library API";
// internal/library/api.go). The plan agentd returns carries each server's
// full config; the pages get it without values: environment and header
// names only, credential-like arguments and URL parts masked.

// LibraryImporter is what a source does to import into the library. A
// source without it cannot import.
type LibraryImporter interface {
	// ImportSources lists where servers and skills can be imported from
	// on the Hub; project adds that project's MCP locations.
	ImportSources(ctx context.Context, project string) (*ImportLocations, error)
	// PreviewImport plans an import of src (Kind says MCP or skills) and
	// writes nothing.
	PreviewImport(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error)
	// ImportLibrary imports src; o.Only takes just the names picked.
	ImportLibrary(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error)
	// SyncLibrary gives the library to the agents (all present when agents
	// is empty).
	SyncLibrary(ctx context.Context, dryRun bool, agents []string) (*SyncReport, error)
}

// ImportSource is where an import reads from.
type ImportSource struct {
	// Kind: text | file | url | agents (MCP); folder | zip | git | agents
	// (skills, with Skills set).
	Kind   string `json:"kind"`
	Skills bool   `json:"skills,omitempty"`
	// Text is the pasted config, the file's or folder's path, or the URL
	// (a remote MCP server, a git repository or a zip link).
	Text string `json:"text,omitempty"`
	// Name names a URL's server or a lone pasted one.
	Name string `json:"name,omitempty"`
	// Transport is a URL's: http, sse or "" to ask the server.
	Transport string `json:"transport,omitempty"`
	// Data is an uploaded zip, base64.
	Data string `json:"data,omitempty"`
	// Ref and Subpath pick a git branch, tag or commit and a folder in it.
	Ref     string `json:"ref,omitempty"`
	Subpath string `json:"subpath,omitempty"`
	// Agents are agent ids, or "all".
	Agents  []string `json:"agents,omitempty"`
	Project string   `json:"project,omitempty"`
}

// ImportOptions steer an import.
type ImportOptions struct {
	// Replace replaces what the library has by the same name (conflicts).
	Replace bool `json:"replace,omitempty"`
	// EnvRefs moves secrets written in the clear out as ${VAR} references.
	EnvRefs bool     `json:"env_refs,omitempty"`
	Only    []string `json:"only,omitempty"`
}

// Plan actions.
const (
	ActionAdd       = "add"
	ActionReplace   = "replace"
	ActionUnchanged = "unchanged"
	ActionConflict  = "conflict"
	ActionDuplicate = "duplicate"
	ActionInvalid   = "invalid"
	ActionSkip      = "skip"
)

// ImportPlan is what an import does (DryRun: would do).
type ImportPlan struct {
	DryRun   bool          `json:"dry_run"`
	MCP      []ImportMCP   `json:"mcp,omitempty"`
	Skills   []ImportSkill `json:"skills,omitempty"`
	Problems []string      `json:"problems,omitempty"`
	// Sync is what giving the changed library to the programs did (the
	// Hub does it by itself after an import).
	Sync *SyncReport `json:"sync,omitempty"`
}

// ImportMCP is one server in a plan, without values.
type ImportMCP struct {
	Name   string `json:"name"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
	// Transport is stdio, http or sse; URL a remote server's (masked).
	Transport string `json:"transport"`
	URL       string `json:"url,omitempty"`
	// Runs is the command line a stdio server starts (masked); Binary its
	// program or package.
	Runs   string `json:"runs,omitempty"`
	Binary string `json:"binary,omitempty"`
	// Env and Headers are names only.
	Env     []string `json:"env,omitempty"`
	Headers []string `json:"headers,omitempty"`
	// Network is every endpoint it reaches that the config names.
	Network []string `json:"network,omitempty"`
	// Secrets say which values are written in the clear (or were moved
	// out, with EnvRefs).
	Secrets []string `json:"secrets,omitempty"`
	// EnvNeeded are the variables each agent needs in its environment.
	EnvNeeded []string `json:"env_needed,omitempty"`
	// OAuth says the server asks for a sign-in.
	OAuth string   `json:"oauth,omitempty"`
	Notes []string `json:"notes,omitempty"`
	// Tools are what a stdio server listed when it was started to check
	// it; CheckError why it could not be.
	Tools      []string `json:"tools,omitempty"`
	CheckError string   `json:"check_error,omitempty"`
	// Current: the library has a server by that name.
	Current bool         `json:"current,omitempty"`
	From    string       `json:"from"`
	Source  ImportOrigin `json:"source"`
}

// ImportSkill is one skill in a plan.
type ImportSkill struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Action      string          `json:"action"`
	Reason      string          `json:"reason,omitempty"`
	Files       int             `json:"files"`
	Bytes       int64           `json:"bytes"`
	Scripts     []ImportScript  `json:"scripts,omitempty"`
	Findings    []ImportFinding `json:"findings,omitempty"`
	Network     []string        `json:"network,omitempty"`
	Notes       []string        `json:"notes,omitempty"`
	Source      ImportOrigin    `json:"source"`
}

// ImportScript is a script in a skill.
type ImportScript struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // shell | python | node | ruby | perl | powershell | batch | program | script
	Exec bool   `json:"exec"`
}

// ImportFinding is a line in a skill worth a look.
type ImportFinding struct {
	Kind string `json:"kind"` // download | credentials | hidden | env
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Text string `json:"text"`
}

// ImportOrigin is where an item came from.
type ImportOrigin struct {
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Path   string `json:"path,omitempty"`
	Scope  string `json:"scope,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// ImportLocations are where the Hub's agents keep MCP servers and skills.
type ImportLocations struct {
	MCP    []ImportLocation  `json:"mcp"`
	Skills map[string]string `json:"skills"` // agent id → skills folder
}

// ImportLocation is one agent's MCP config file.
type ImportLocation struct {
	Agent string `json:"agent"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Scope string `json:"scope,omitempty"` // user | project:<dir>
}

// SyncReport is what a sync did.
type SyncReport struct {
	Changes  []SyncChange `json:"changes"`
	Problems []string     `json:"problems,omitempty"`
}

// SyncChange is one change a sync made to an agent's files.
type SyncChange struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
	What  string `json:"what"`
}

// ---- agentd's shapes (internal/library) ----

type wireServer struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	Transport string            `json:"transport"`
	Headers   map[string]string `json:"headers"`
}

type wireMCP struct {
	Name      string       `json:"name"`
	Action    string       `json:"action"`
	Reason    string       `json:"reason"`
	Server    wireServer   `json:"server"`
	Current   *wireServer  `json:"current"`
	From      string       `json:"from"`
	Runs      string       `json:"runs"`
	Binary    string       `json:"binary"`
	Network   []string     `json:"network"`
	Secrets   []string     `json:"secrets"`
	EnvNeeded []string     `json:"env_needed"`
	OAuth     string       `json:"oauth"`
	Notes     []string     `json:"notes"`
	Source    ImportOrigin `json:"source"`
	Tools     []string     `json:"tools"`
	CheckErr  string       `json:"check_error"`
}

type wirePlan struct {
	DryRun   bool          `json:"dry_run"`
	MCP      []wireMCP     `json:"mcp"`
	Skills   []ImportSkill `json:"skills"`
	Problems []string      `json:"problems"`
	Sync     *wireReport   `json:"sync"`
}

type wireMCPSource struct {
	Text      string   `json:"text,omitempty"`
	File      string   `json:"file,omitempty"`
	URL       string   `json:"url,omitempty"`
	Transport string   `json:"transport,omitempty"`
	Name      string   `json:"name,omitempty"`
	Agents    []string `json:"agents,omitempty"`
	Project   string   `json:"project,omitempty"`
}

type wireSkillSource struct {
	Path    string   `json:"path,omitempty"`
	URL     string   `json:"url,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Subpath string   `json:"subpath,omitempty"`
	Zip     []byte   `json:"zip,omitempty"`
	Agents  []string `json:"agents,omitempty"`
}

type wireReport struct {
	Changes []struct {
		Agent, Path, What string
	}
	Problems []string
}

// wireSource is src in agentd's request shape.
func wireSource(src ImportSource) (any, error) {
	text := strings.TrimSpace(src.Text)
	if src.Skills {
		s := wireSkillSource{Ref: strings.TrimSpace(src.Ref), Subpath: strings.Trim(strings.TrimSpace(src.Subpath), "/"), Agents: src.Agents}
		switch src.Kind {
		case "folder":
			s.Path = text
		case "git":
			s.URL = text
		case "zip":
			b, err := base64.StdEncoding.DecodeString(src.Data)
			if err != nil {
				return nil, errors.New("the zip did not arrive whole")
			}
			s.Zip = b
		case "agents":
			if len(s.Agents) == 0 {
				s.Agents = []string{"all"}
			}
		default:
			return nil, errors.New("unknown source " + src.Kind)
		}
		return s, nil
	}
	s := wireMCPSource{Name: strings.TrimSpace(src.Name), Project: src.Project, Agents: src.Agents}
	switch src.Kind {
	case "text":
		s.Text = src.Text
	case "file":
		s.File = text
	case "url":
		s.URL, s.Transport = text, src.Transport
	case "agents":
		if len(s.Agents) == 0 {
			s.Agents = []string{"all"}
		}
	default:
		return nil, errors.New("unknown source " + src.Kind)
	}
	return s, nil
}

// cleanPlan is the plan without values.
func cleanPlan(w wirePlan) *ImportPlan {
	p := &ImportPlan{DryRun: w.DryRun, Problems: w.Problems, Skills: w.Skills}
	if w.Sync != nil {
		p.Sync = w.Sync.report()
	}
	for _, m := range w.MCP {
		p.MCP = append(p.MCP, cleanMCP(m))
	}
	for i := range p.Skills {
		for j := range p.Skills[i].Findings {
			p.Skills[i].Findings[j].Text = maskText(p.Skills[i].Findings[j].Text)
		}
		p.Skills[i].Network = maskURLs(p.Skills[i].Network)
	}
	return p
}

func cleanMCP(m wireMCP) ImportMCP {
	s := m.Server
	it := ImportMCP{Name: m.Name, Action: m.Action, Reason: m.Reason, From: m.From, Binary: m.Binary,
		Network: maskURLs(m.Network), Secrets: m.Secrets, EnvNeeded: m.EnvNeeded, OAuth: m.OAuth, Notes: m.Notes, Tools: m.Tools, CheckError: m.CheckErr,
		Source: m.Source, Current: m.Current != nil, Env: sortedKeys(s.Env), Headers: sortedKeys(s.Headers)}
	switch {
	case s.URL == "":
		it.Transport = "stdio"
		it.Runs = strings.TrimSpace(strings.Join(append([]string{quoteArg(s.Command)}, quoteArgs(maskArgs(s.Args))...), " "))
	case s.Transport == "sse":
		it.Transport, it.URL = "sse", maskURL(s.URL)
	default:
		it.Transport, it.URL = "http", maskURL(s.URL)
	}
	return it
}

func quoteArgs(a []string) []string {
	out := make([]string, len(a))
	for i, s := range a {
		out[i] = quoteArg(s)
	}
	return out
}

func quoteArg(a string) string {
	if a != "" && !strings.ContainsAny(a, " \t\"'$`\\|&;<>(){}*?") {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

func maskURLs(us []string) []string {
	var out []string
	for _, u := range us {
		out = append(out, maskURL(u))
	}
	return out
}

// maskText hides tokens and URL passwords in a line of text.
func maskText(s string) string {
	s = urlRe.ReplaceAllStringFunc(s, maskURL)
	s = tokenAnyRe.ReplaceAllString(s, masked)
	return assignRe.ReplaceAllStringFunc(s, func(m string) string {
		k, _, _ := strings.Cut(m, "=")
		if isSecretName(k) {
			return k + "=" + masked
		}
		return m
	})
}

var (
	tokenAnyRe = regexp.MustCompile(`\b(sk-|sk_|ghp_|gho_|github_pat_|xox[abpr]-|glpat-|AKIA|AIza|ya29\.)[A-Za-z0-9._\-]{8,}`)
	assignRe   = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*=["']?[^\s"'$][^\s"']{5,}`)
)

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	if len(ks) == 0 {
		return nil
	}
	return ks
}

// ---- what a server needs ----

var (
	secretRe  = regexp.MustCompile(`(?i)(token|secret|passw|pwd|api[_-]?key|apikey|auth|credential|private[_-]?key|access[_-]?key|session|cookie|bearer|\bpat\b|_pat$)`)
	urlRe     = regexp.MustCompile(`(?i)\b(?:https?|wss?|postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis|amqp)://[^\s"'<>()\[\]{}` + "`" + `]+`)
	envRefRe  = regexp.MustCompile(`^\$\{?[A-Za-z_][A-Za-z0-9_]*\}?$|^\$\{(env|input):[^}]+\}$|^<[^>]+>$|^your[-_ ]|^YOUR_|^xxx+$|^\.\.\.$`)
	flagValRe = regexp.MustCompile(`^(--?[A-Za-z0-9][A-Za-z0-9_.-]*)=(.+)$`)
)

func isSecretName(n string) bool { return secretRe.MatchString(n) }

// isReference is a value that points elsewhere ($VAR, ${input:x}, a
// placeholder) rather than holding the secret.
func isReference(v string) bool { return v == "" || envRefRe.MatchString(strings.TrimSpace(v)) }

const masked = "•••"

// maskURL hides a URL's password and credential-like query values.
func maskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	changed := false
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "x")
			changed = true
		}
	}
	q := u.Query()
	for k := range q {
		if isSecretName(k) || strings.EqualFold(k, "key") {
			q.Set(k, "x")
			changed = true
		}
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	s := u.String()
	s = strings.Replace(s, ":x@", ":"+masked+"@", 1)
	return strings.ReplaceAll(s, "=x", "="+masked)
}

// maskArgs hides arguments that look like credentials: --token=…, the
// value after --api-key, passwords in URLs, long opaque tokens.
func maskArgs(args []string) []string {
	out := make([]string, len(args))
	hideNext := false
	for i, a := range args {
		switch {
		case hideNext && !strings.HasPrefix(a, "-"):
			out[i], hideNext = masked, false
			continue
		case strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && isSecretName(a):
			hideNext = true
		default:
			hideNext = false
		}
		if m := flagValRe.FindStringSubmatch(a); m != nil && isSecretName(m[1]) {
			out[i] = m[1] + "=" + masked
			continue
		}
		if urlRe.MatchString(a) {
			out[i] = urlRe.ReplaceAllStringFunc(a, maskURL)
			continue
		}
		if looksLikeToken(a) {
			out[i] = masked
			continue
		}
		if k, _, ok := strings.Cut(a, "="); ok && !strings.HasPrefix(a, "-") && isSecretName(k) && envNameRe.MatchString(k) {
			out[i] = k + "=" + masked // KEY=value passed to env or docker -e
			continue
		}
		out[i] = a
	}
	return out
}

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var tokenPrefixRe = regexp.MustCompile(`^(sk-|sk_|ghp_|gho_|github_pat_|xox[abpr]-|glpat-|AKIA|AIza|ya29\.|eyJ)[A-Za-z0-9._\-]{8,}`)

func looksLikeToken(s string) bool { return tokenPrefixRe.MatchString(s) }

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

// ---- Live: agentd's Library API ----

var _ LibraryImporter = (*Live)(nil)

func (l *Live) ImportSources(ctx context.Context, project string) (*ImportLocations, error) {
	var out ImportLocations
	p := "/v1/library/sources"
	if project != "" {
		p += "?project=" + url.QueryEscape(project)
	}
	if err := l.agentd.do(ctx, "GET", p, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (l *Live) plan(ctx context.Context, src ImportSource, o ImportOptions, dry bool) (*ImportPlan, error) {
	ws, err := wireSource(src)
	if err != nil {
		return nil, err
	}
	kind, verb := "mcp", "import"
	if src.Skills {
		kind = "skills"
	}
	if dry {
		verb = "preview"
	}
	var w wirePlan
	if err := l.agentd.do(ctx, "POST", "/v1/library/"+kind+"/"+verb, map[string]any{"source": ws, "options": o}, &w); err != nil {
		return nil, err
	}
	return cleanPlan(w), nil
}

func (l *Live) PreviewImport(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error) {
	return l.plan(ctx, src, o, true)
}

func (l *Live) ImportLibrary(ctx context.Context, src ImportSource, o ImportOptions) (*ImportPlan, error) {
	return l.plan(ctx, src, o, false)
}

func (l *Live) SyncLibrary(ctx context.Context, dryRun bool, agents []string) (*SyncReport, error) {
	var w wireReport
	if err := l.agentd.do(ctx, "POST", "/v1/library/sync", map[string]any{"dry_run": dryRun, "agents": agents}, &w); err != nil {
		return nil, err
	}
	return w.report(), nil
}

func (w wireReport) report() *SyncReport {
	r := &SyncReport{Problems: w.Problems, Changes: []SyncChange{}}
	for _, c := range w.Changes {
		r.Changes = append(r.Changes, SyncChange{Agent: c.Agent, Path: c.Path, What: c.What})
	}
	return r
}
