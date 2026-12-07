package library

// Imports: MCP servers and skills brought into the library from pasted
// configs, URLs, folders, zips, git repositories and the agents' own
// files. Every import is planned first (the same call with DryRun set is
// the preview), and what it brought is recorded with where it came from
// in library/sources.json, so `update` can pull it again.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
)

// Actions in a plan.
const (
	Add       = "add"       // new to the library
	Replace   = "replace"   // the library has one by that name; it is replaced
	Unchanged = "unchanged" // the library already has exactly this
	Conflict  = "conflict"  // the library (or the same import) has a different one by that name
	Duplicate = "duplicate" // the same thing under another name is already there
	Invalid   = "invalid"   // can't be imported, see Reason
	Skip      = "skip"      // nothing to do (update: no source to pull from)
)

// Provenance is where an imported server or skill came from.
type Provenance struct {
	// Kind: pasted | file | url | agent (MCP); folder | zip | zip-url |
	// upload | git | agent (skills)
	Kind   string `json:"kind"`
	Source string `json:"source,omitempty"` // path, URL or agent id
	Ref    string `json:"ref,omitempty"`    // git branch, tag or commit asked for
	// Path is the skill's folder inside the source (git, zip), the folder
	// itself (folder, agent), or the config file read (MCP from an agent).
	Path   string `json:"path,omitempty"`
	Scope  string `json:"scope,omitempty"`  // MCP from Claude Code: user | project:<dir>
	Commit string `json:"commit,omitempty"` // git commit imported
	Hash   string `json:"hash,omitempty"`   // content as imported, to tell local edits
	// EnvRefs: literal secrets were turned into ${VAR} references, as an
	// update does again.
	EnvRefs bool      `json:"env_refs,omitempty"`
	When    time.Time `json:"imported"`
}

type sources struct {
	MCP    map[string]Provenance `json:"mcp,omitempty"`
	Skills map[string]Provenance `json:"skills,omitempty"`
}

// mu serializes changes to the library made through this package.
var mu sync.Mutex

// Dir is the library's folder.
func Dir(e agentcfg.Env) string { return filepath.Join(e.Paddock, "library") }

func loadSources(dir string) (*sources, error) {
	s := &sources{MCP: map[string]Provenance{}, Skills: map[string]Provenance{}}
	b, err := edit.Read(filepath.Join(dir, "sources.json"))
	if err != nil || b == nil {
		return s, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("library sources.json: %w", err)
	}
	if s.MCP == nil {
		s.MCP = map[string]Provenance{}
	}
	if s.Skills == nil {
		s.Skills = map[string]Provenance{}
	}
	return s, nil
}

func (s *sources) save(dir string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(dir, "sources.json"), append(b, '\n'))
}

// Options steer an import or update.
type Options struct {
	DryRun  bool     `json:"dry_run,omitempty"`
	Replace bool     `json:"replace,omitempty"`  // replace what the library has by the same name (update: overwrite local edits)
	EnvRefs bool     `json:"env_refs,omitempty"` // turn literal secrets into ${VAR} references
	Only    []string `json:"only,omitempty"`     // take only these names
}

func (o Options) wants(name string) bool {
	if len(o.Only) == 0 {
		return true
	}
	for _, n := range o.Only {
		if n == name {
			return true
		}
	}
	return false
}

// Plan is what an import or update does (DryRun: would do).
type Plan struct {
	DryRun   bool        `json:"dry_run"`
	MCP      []MCPItem   `json:"mcp,omitempty"`
	Skills   []SkillItem `json:"skills,omitempty"`
	Problems []string    `json:"problems,omitempty"`
}

func (p *Plan) problem(f string, a ...any) { p.Problems = append(p.Problems, fmt.Sprintf(f, a...)) }

// Changed reports whether the plan adds or replaces anything.
func (p *Plan) Changed() bool {
	for _, m := range p.MCP {
		if m.Action == Add || m.Action == Replace {
			return true
		}
	}
	for _, s := range p.Skills {
		if s.Action == Add || s.Action == Replace {
			return true
		}
	}
	return false
}

// MCPItem is one server in a plan.
type MCPItem struct {
	Name    string  `json:"name"`
	Action  string  `json:"action"`
	Reason  string  `json:"reason,omitempty"`
	Server  Server  `json:"server"`
	Current *Server `json:"current,omitempty"` // the library's, when it has one by that name
	From    string  `json:"from"`              // where it was found, for the reader
	// Runs is the command line a stdio server starts; Binary its program.
	Runs   string `json:"runs,omitempty"`
	Binary string `json:"binary,omitempty"`
	// Network is every endpoint it reaches that the config names.
	Network []string `json:"network,omitempty"`
	// Secrets are values that look like credentials written literally.
	Secrets []string `json:"secrets,omitempty"`
	// EnvNeeded are variables its config references (${VAR}): each agent
	// needs them in its environment.
	EnvNeeded []string   `json:"env_needed,omitempty"`
	OAuth     string     `json:"oauth,omitempty"` // the server asks for a sign-in
	Notes     []string   `json:"notes,omitempty"`
	Source    Provenance `json:"source"`
}

// SkillItem is one skill in a plan.
type SkillItem struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Action      string     `json:"action"`
	Reason      string     `json:"reason,omitempty"`
	Files       int        `json:"files"`
	Bytes       int64      `json:"bytes"`
	Scripts     []Script   `json:"scripts,omitempty"`
	Findings    []Finding  `json:"findings,omitempty"`
	Network     []string   `json:"network,omitempty"`
	Notes       []string   `json:"notes,omitempty"`
	Source      Provenance `json:"source"`
	dir         string     // where its files are while planning
}

// ---- listing and removing ----

// Listing is the library with where each import came from.
type Listing struct {
	Dir          string       `json:"dir"`
	Instructions int          `json:"instructions"` // bytes of AGENTS.md
	MCP          []MCPEntry   `json:"mcp"`
	Skills       []SkillEntry `json:"skills"`
}

// MCPEntry is a library server.
type MCPEntry struct {
	Name   string      `json:"name"`
	Server Server      `json:"server"`
	Runs   string      `json:"runs,omitempty"`
	Source *Provenance `json:"source,omitempty"` // nil: written by hand
}

// SkillEntry is a library skill.
type SkillEntry struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Source      *Provenance `json:"source,omitempty"`
	// Edited: its files differ from what was imported.
	Edited bool `json:"edited,omitempty"`
}

// List is the library at Dir(e).
func List(e agentcfg.Env) (*Listing, error) {
	dir := Dir(e)
	l, err := Load(dir)
	if err != nil {
		return nil, err
	}
	src, err := loadSources(dir)
	if err != nil {
		return nil, err
	}
	out := &Listing{Dir: dir, Instructions: len(l.Instructions), MCP: []MCPEntry{}, Skills: []SkillEntry{}}
	for _, n := range sortedKeys(l.Servers) {
		m := MCPEntry{Name: n, Server: l.Servers[n], Runs: commandLine(l.Servers[n])}
		if p, ok := src.MCP[n]; ok {
			m.Source = &p
		}
		out.MCP = append(out.MCP, m)
	}
	for _, n := range l.Skills {
		sd := filepath.Join(dir, "skills", n)
		s := SkillEntry{Name: n}
		if fm, _, err := readSkillMD(sd); err == nil {
			s.Description = fm["description"]
		}
		if p, ok := src.Skills[n]; ok {
			s.Source = &p
			if h, _, _, err := hashTree(sd); err == nil && p.Hash != "" && h != p.Hash {
				s.Edited = true
			}
		}
		out.Skills = append(out.Skills, s)
	}
	return out, nil
}

// Remove takes a server ("mcp") or a skill ("skill") out of the library.
// The agents lose it on the next Sync.
func Remove(e agentcfg.Env, kind, name string) error {
	mu.Lock()
	defer mu.Unlock()
	dir := Dir(e)
	src, err := loadSources(dir)
	if err != nil {
		return err
	}
	switch kind {
	case "mcp", "server":
		p := filepath.Join(dir, "mcp.json")
		orig, err := edit.Read(p)
		if err != nil {
			return err
		}
		d, err := edit.Open(edit.JSON, orig)
		if err != nil {
			return err
		}
		if !d.Has("servers", name) && !d.Has("mcpServers", name) {
			return &notFound{fmt.Sprintf("no MCP server %q in the library", name)}
		}
		_ = d.Delete("servers", name)
		_ = d.Delete("mcpServers", name)
		if err := edit.WriteAtomic(p, d.Bytes()); err != nil {
			return err
		}
		delete(src.MCP, name)
	case "skill", "skills":
		if !validSkillName(name) {
			return fmt.Errorf("%q isn't a skill name", name)
		}
		sd := filepath.Join(dir, "skills", name)
		if _, err := os.Lstat(sd); errors.Is(err, os.ErrNotExist) {
			return &notFound{fmt.Sprintf("no skill %q in the library", name)}
		}
		if err := os.RemoveAll(sd); err != nil {
			return err
		}
		delete(src.Skills, name)
	default:
		return fmt.Errorf("remove what? mcp or skill, not %q", kind)
	}
	return src.save(dir)
}

func sortedUniq(ss []string) []string {
	sort.Strings(ss)
	out := ss[:0]
	for i, s := range ss {
		if i == 0 || s != ss[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func trimHome(e agentcfg.Env, p string) string {
	if e.Home != "" && strings.HasPrefix(p, e.Home+string(filepath.Separator)) {
		return "~" + p[len(e.Home):]
	}
	return p
}
