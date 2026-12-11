package agentd

import (
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Rule is an approval rule: requests matching every field set are
// answered with Decision ("allow" or "reject") without asking. Scope
// fields (Agent, Project, Device, Session, Team, Task) say where it
// applies; match fields (Tool, Kind, Command, Dir, URL) what. Command is a
// glob over each simple command ("npm install *"), Dir a directory every
// path must be inside, URL a glob over URLs or a bare host. Empty fields
// match anything. rules.go has the matching; internal/store keeps them.
type Rule struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Agent    string    `json:"agent,omitempty"`
	Project  string    `json:"project,omitempty"`
	Device   string    `json:"device,omitempty"`
	Session  string    `json:"session,omitempty"`
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Command  string    `json:"command,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	URL      string    `json:"url,omitempty"`
	Note     string    `json:"note,omitempty"`
	Source   string    `json:"source,omitempty"`   // always (an "always allow" answer), manual, api
	Approval string    `json:"approval,omitempty"` // the approval an "always" answer came from
	Hits     int       `json:"hits"`
	LastUsed time.Time `json:"last_used,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
}

// ErrNotFound is a RuleStore's answer for a rule it does not have
// (internal/store's ErrNotFound is this error).
var ErrNotFound = errors.New("not found")

// RuleStore keeps approval rules (internal/store's approval_rules table,
// installed by the team layer on the Hub). Without one, "always" answers
// are passed to the agent as they are and nothing is matched here.
type RuleStore interface {
	Rules() ([]Rule, error)
	Rule(id string) (Rule, error)
	PutRule(Rule) (Rule, error)
	DeleteRule(id string) error
	TouchRule(id string) error
}

func (svc *approvalSvc) SetRules(rs RuleStore) { svc.rules.Store(&rs) }

func (svc *approvalSvc) ruleStore() RuleStore {
	if p := svc.rules.Load(); p != nil {
		return *p
	}
	return nil
}

// Rule scopes for "always allow" answers (AnswerRequest.Scope).
const (
	ScopeCommand = "command" // this exact command
	ScopePrefix  = "prefix"  // this kind of command: its first words then *, e.g. "npm install *"
	ScopeTool    = "tool"    // this tool (or tool kind)
	ScopeDir     = "dir"     // this kind of request inside a directory
	ScopeURL     = "url"     // this host
	ScopeSession = "session" // everything in this session
)

// ruleSubject is what a rule is matched against.
type ruleSubject struct {
	Facts
	Agent, Project, Checkout, Dir, Device, Session, Team, Task string
}

func subjectOf(a Approval, meta Meta) ruleSubject {
	dev := meta.Node
	if dev == "" {
		dev = "local"
	}
	return ruleSubject{Facts: a.Facts, Agent: a.Agent, Project: a.Project, Checkout: meta.Checkout, Dir: meta.Dir, Device: dev,
		Session: a.Session, Team: a.Team, Task: a.Task}
}

// matchRules finds the first matching rule: reject rules before allow
// rules (a "never" wins over an "always").
func matchRules(rules []Rule, x ruleSubject) (Rule, bool) {
	for _, pass := range []string{"reject", "allow"} {
		for _, r := range rules {
			d := r.Decision
			if d == "" {
				d = "allow"
			}
			if d == pass && ruleMatches(r, x) {
				return r, true
			}
		}
	}
	return Rule{}, false
}

// ruleMatches: every field the rule sets matches.
func ruleMatches(r Rule, x ruleSubject) bool {
	eq := func(want, have string) bool { return want == "" || want == "*" || strings.EqualFold(want, have) }
	if !eq(r.Agent, x.Agent) || !eq(r.Device, x.Device) || !eq(r.Session, x.Session) || !eq(r.Team, x.Team) || !eq(r.Task, x.Task) {
		return false
	}
	// Project: the team layer's project id, or a path the session's
	// checkout or directory is in.
	if r.Project != "" && r.Project != "*" && r.Project != x.Project &&
		!(x.Checkout != "" && samePath(r.Project, x.Checkout)) && !(filepathAbs(r.Project) && x.Dir != "" && within(x.Dir, r.Project)) {
		return false
	}
	if r.Kind != "" && !strings.EqualFold(r.Kind, x.Kind) {
		return false
	}
	if r.Tool != "" {
		t := x.Tool
		if t == "" {
			t = x.Kind
		}
		if !strings.EqualFold(r.Tool, t) && !glob(strings.ToLower(r.Tool), strings.ToLower(t)) {
			return false
		}
	}
	if r.Command != "" {
		if len(x.Commands) == 0 {
			return false
		}
		// The whole line exactly, or every simple command by the pattern
		// (so "npm install *" never covers "npm install x && rm -rf y").
		if strings.TrimSpace(x.Command) != strings.TrimSpace(r.Command) {
			for _, c := range x.Commands {
				if !glob(r.Command, c) {
					return false
				}
			}
		}
	}
	if r.Dir != "" {
		dir := filepath.Clean(expandHome(r.Dir))
		paths := x.Paths
		if x.Kind == "execute" && x.Cwd != "" {
			paths = append(append([]string(nil), paths...), x.Cwd)
		}
		if len(paths) == 0 {
			return false
		}
		for _, p := range paths {
			if !within(p, dir) {
				return false
			}
		}
	}
	if r.URL != "" {
		if len(x.URLs) == 0 {
			return false
		}
		for _, u := range x.URLs {
			if !urlMatches(r.URL, u) {
				return false
			}
		}
	}
	return true
}

// urlMatches: a glob over the URL, or a host (example.com matches it and
// its subdomains).
func urlMatches(pattern, u string) bool {
	if strings.Contains(pattern, "/") {
		return glob(pattern, u)
	}
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := strings.ToLower(pu.Hostname())
	p := strings.ToLower(strings.TrimPrefix(pattern, "*."))
	return h == p || strings.HasSuffix(h, "."+p) || glob(strings.ToLower(pattern), h)
}

var globCache sync.Map

// glob matches s against a pattern where * is any run of characters
// (spaces and slashes included) and ? one character.
func glob(pattern, s string) bool {
	if !strings.ContainsAny(pattern, "*?") {
		return pattern == s
	}
	v, ok := globCache.Load(pattern)
	if !ok {
		var b strings.Builder
		b.WriteString("^")
		for _, r := range pattern {
			switch r {
			case '*':
				b.WriteString(".*")
			case '?':
				b.WriteString(".")
			default:
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
		b.WriteString("$")
		v, _ = globCache.LoadOrStore(pattern, regexp.MustCompile(b.String()))
	}
	return v.(*regexp.Regexp).MatchString(strings.TrimSpace(s))
}

// ruleFor makes the rule an "always" answer stands for. Scope says how
// wide; default: the exact command for commands, the host for fetches,
// else the tool. The rule applies to the same agent in the same project
// (any session) unless the scope is the session.
func ruleFor(a Approval, meta Meta, scope, dir string) (Rule, error) {
	f := a.Facts
	r := Rule{Decision: "allow", Agent: a.Agent, Project: a.Project, Source: "always", Approval: a.ID}
	if r.Project == "" {
		r.Project = meta.Checkout
		if r.Project == "" {
			r.Project = meta.Dir
		}
	}
	if scope == "" {
		switch {
		case len(f.Commands) > 0:
			scope = ScopeCommand
		case len(f.URLs) > 0 && f.Kind == "fetch":
			scope = ScopeURL
		default:
			scope = ScopeTool
		}
	}
	tool := f.Tool
	if tool == "" {
		tool = f.Kind
	}
	switch scope {
	case ScopeCommand:
		if f.Command == "" {
			return r, errors.New("this request has no command")
		}
		r.Command = f.Command
	case ScopePrefix:
		if len(f.Commands) == 0 {
			return r, errors.New("this request has no command")
		}
		if len(f.Commands) > 1 {
			r.Command = f.Command
			break
		}
		w := stripPrefixes(Words(f.Commands[0]))
		if len(w) == 0 {
			return r, errors.New("empty command")
		}
		p := w[0]
		if len(w) > 1 && !strings.HasPrefix(w[1], "-") && !looksLikePath(w[1]) {
			p += " " + w[1]
		}
		r.Command = p + " *"
	case ScopeTool:
		if tool == "" {
			return r, errors.New("this request names no tool")
		}
		r.Tool = tool
	case ScopeDir:
		if dir == "" {
			dir = commonDir(append(append([]string(nil), f.Paths...), cwdIf(f)...))
		}
		if dir == "" {
			return r, errors.New("this request touches no directory; give dir")
		}
		r.Dir, r.Kind = filepath.Clean(expandHome(dir)), f.Kind
	case ScopeURL:
		if len(f.URLs) == 0 {
			return r, errors.New("this request has no URL")
		}
		u, err := url.Parse(f.URLs[0])
		if err != nil || u.Hostname() == "" {
			return r, errors.New("bad URL")
		}
		r.URL = u.Hostname()
	case ScopeSession:
		r.Session, r.Project = a.Session, ""
	default:
		return r, errors.New("unknown scope " + scope + " (command, prefix, tool, dir, url, session)")
	}
	return r, nil
}

func cwdIf(f Facts) []string {
	if f.Kind == "execute" && f.Cwd != "" {
		return []string{f.Cwd}
	}
	return nil
}

// commonDir is the deepest directory containing every path (files count
// by their directory).
func commonDir(paths []string) string {
	var dir string
	for i, p := range paths {
		d := p
		if filepath.Ext(p) != "" {
			d = filepath.Dir(p)
		}
		if i == 0 {
			dir = d
			continue
		}
		for !within(d, dir) {
			parent := filepath.Dir(dir)
			if parent == dir {
				return ""
			}
			dir = parent
		}
	}
	return dir
}

func filepathAbs(p string) bool { return filepath.IsAbs(p) }

// SetRules installs the rule store. Rules are evaluated where the store
// is: on the Hub, for its own sessions and (from the relayed permission
// events) for its nodes' sessions.
func (m *Manager) SetRules(rs RuleStore) {
	m.approvalSvc.SetRules(rs)
}
