// Package library keeps instructions, MCP servers and skills in one place,
// ~/.paddock/library, and syncs them into every agent's own files:
//
//	library/AGENTS.md         instructions, written into CLAUDE.md, AGENTS.md,
//	                          GEMINI.md… inside a marked block
//	library/mcp.json          {"servers": {name: {command, args, env} |
//	                          {url, transport, headers}}}, in each agent's schema
//	library/skills/<name>/    skill folders (SKILL.md), linked into each
//	                          agent's skills folder
//	library/mcp-off.json      the programs a server is switched off for
//	                          (switches.go); not there: on for all
//	library/sources.json      where imported servers and skills came from
//	                          (sources.go), for `paddock library update`
//
// A value may reference an environment variable as ${VAR}; each agent is
// given it in the spelling it reads (Codex: env_vars, bearer_token_env_var,
// env_http_headers; OpenCode: {env:VAR}; the rest ${VAR} as written).
// Imports (mcpimport.go, skillimport.go) are planned before anything is
// written, and api.go serves them on agentd's local API.
//
// Only what Paddock put there is ever changed or removed: an agent's own
// server or skill of the same name is left alone and reported. What was
// given to which agent is recorded in library-state.json beside the
// library, so a server or skill dropped from the library is taken out.
package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
)

// Server is one MCP server: a command (stdio) or a URL (http/sse).
type Server struct {
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"` // http (default for url) | sse
	Headers   map[string]string `json:"headers,omitempty"`
}

func (s Server) remote() bool { return s.URL != "" }

func (s Server) transport() string {
	switch {
	case !s.remote():
		return "stdio"
	case s.Transport == "sse":
		return "sse"
	}
	return "http"
}

// Library is the library's contents.
type Library struct {
	Dir          string
	Instructions string
	Servers      map[string]Server
	Skills       []string // folder names under skills/
	// Off are the programs each server is switched off for (switches.go).
	Off map[string][]string
}

// Load reads the library at dir; missing parts are empty.
func Load(dir string) (*Library, error) {
	l := &Library{Dir: dir, Servers: map[string]Server{}}
	b, err := edit.Read(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		return nil, err
	}
	l.Instructions = strings.TrimSpace(string(b))
	if b, err = edit.Read(filepath.Join(dir, "mcp.json")); err != nil {
		return nil, err
	}
	if b != nil {
		var f struct {
			Servers    map[string]Server `json:"servers"`
			MCPServers map[string]Server `json:"mcpServers"` // pasted from Claude Code
		}
		if err := json.Unmarshal(edit.StripJSONC(b), &f); err != nil {
			return nil, fmt.Errorf("library mcp.json: %w", err)
		}
		for n, s := range f.MCPServers {
			l.Servers[n] = s
		}
		for n, s := range f.Servers {
			l.Servers[n] = s
		}
	}
	if l.Off, err = loadOff(dir); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(filepath.Join(dir, "skills"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range ents {
		if _, err := os.Stat(filepath.Join(dir, "skills", e.Name(), "SKILL.md")); err == nil {
			l.Skills = append(l.Skills, e.Name())
		}
	}
	return l, nil
}

// given is what the library gave one agent.
type given struct {
	Instructions string   `json:"instructions,omitempty"` // the file holding Paddock's block
	Created      bool     `json:"created,omitempty"`      // Paddock created that file
	MCP          []string `json:"mcp,omitempty"`
	// MCPSum is a digest of each server as last written: unchanged in the
	// library means left as it is in the agent.
	MCPSum map[string]string `json:"mcp_sum,omitempty"`
	Skills []string          `json:"skills,omitempty"`
	// Own are the library's servers and skills this agent already has one
	// of its own by that name ("mcp:name", "skill:name"), left alone.
	Own []string `json:"own,omitempty"`
}

func statePath(e agentcfg.Env) string { return filepath.Join(e.Paddock, "library-state.json") }

func loadState(e agentcfg.Env) (map[string]*given, error) {
	st := map[string]*given{}
	b, err := edit.Read(statePath(e))
	if err != nil || b == nil {
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

// Change is one thing a sync did (or would do).
type Change struct {
	Agent string
	Path  string
	What  string // e.g. "instructions", "mcp +github", "skill -old"
}

// Report is what a sync did.
type Report struct {
	Changes  []Change
	Problems []string
	// Backup is the folder holding a copy of each file the sync changed,
	// with manifest.json saying where each came from; "" when none.
	Backup string `json:",omitempty"`
	bk     *backup
}

func (r *Report) problem(f string, a ...any) { r.Problems = append(r.Problems, fmt.Sprintf(f, a...)) }

// Sync gives the library to agents. With dry set nothing is written.
func Sync(e agentcfg.Env, l *Library, agents []*agentcfg.Agent, dry bool) (*Report, error) {
	st, err := loadState(e)
	if err != nil {
		return nil, err
	}
	r := &Report{}
	if !dry {
		r.bk = newBackup(e)
	}
	ids := map[string]bool{}
	for _, a := range agents {
		ids[a.ID] = true
	}
	for _, a := range agents {
		g := st[a.ID]
		if g == nil {
			g = &given{}
			st[a.ID] = g
		}
		if !dry {
			g.Own = nil
		}
		f := a.Files(e)
		if f.Instructions != "" {
			if err := syncInstructions(a, f.Instructions, l, g, r, dry); err != nil {
				r.problem("%s: instructions: %v", a.Name, err)
			}
		}
		if f.MCP != "" {
			if err := syncMCP(e, a, f, l, g, r, dry); err != nil {
				r.problem("%s: MCP: %v", a.Name, err)
			}
		}
		// an agent that reads another's skills folder gets them there
		if f.Skills != "" && !ids[f.SkillsAlso] {
			syncSkills(e, a, f.Skills, l, g, r, dry)
		}
	}
	if dry {
		return r, nil
	}
	if err := r.bk.finish(); err != nil {
		r.problem("backup: %v", err)
	}
	r.Backup = r.bk.used()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return r, err
	}
	b = append(b, '\n')
	if old, _ := edit.Read(statePath(e)); string(old) == string(b) {
		return r, nil // a sync that changed nothing writes nothing
	}
	return r, edit.WriteAtomic(statePath(e), b)
}

// ---- instructions: a marked block in the agent's own file ----

const (
	blockBegin = "<!-- paddock:library begin — written by `paddock library sync`; edit ~/.paddock/library/AGENTS.md instead -->"
	blockEnd   = "<!-- paddock:library end -->"
	// oldBegin is the line before Paddock's home moved (0.0.8).
	oldBegin = "<!-- paddock:library begin — written by `paddock library sync`; edit ~/.config/paddock/library/AGENTS.md instead -->"
)

// withBlock returns text with Paddock's block set to body ("" removes it).
func withBlock(text, body string) string {
	i := strings.Index(text, blockBegin)
	if i < 0 {
		i = strings.Index(text, oldBegin)
	}
	j := strings.Index(text, blockEnd)
	if i >= 0 && j > i {
		end := j + len(blockEnd)
		if strings.HasPrefix(text[end:], "\n") {
			end++
		}
		if body == "" {
			start := i
			if start > 0 && strings.HasSuffix(text[:start], "\n\n") {
				start-- // the blank line Paddock put before its block
			}
			return text[:start] + text[end:]
		}
		return text[:i] + blockBegin + "\n" + body + "\n" + blockEnd + "\n" + text[end:]
	}
	if body == "" {
		return text
	}
	sep := ""
	if text != "" {
		sep = "\n"
		if !strings.HasSuffix(text, "\n") {
			sep = "\n\n"
		}
	}
	return text + sep + blockBegin + "\n" + body + "\n" + blockEnd + "\n"
}

func syncInstructions(a *agentcfg.Agent, path string, l *Library, g *given, r *Report, dry bool) error {
	cur, err := edit.Read(path)
	if err != nil {
		return err
	}
	next := withBlock(string(cur), l.Instructions)
	if next == string(cur) {
		return nil
	}
	r.Changes = append(r.Changes, Change{Agent: a.ID, Path: path, What: "instructions"})
	if dry {
		return nil
	}
	if cur == nil {
		g.Created = true
	}
	if err := r.bk.keep(a.ID, path, cur); err != nil {
		return err
	}
	if strings.TrimSpace(next) == "" && g.Created {
		g.Instructions, g.Created = "", false
		return os.Remove(path)
	}
	g.Instructions = path
	return edit.WriteAtomic(path, []byte(next))
}

// ---- MCP servers, in each agent's schema ----

func syncMCP(e agentcfg.Env, a *agentcfg.Agent, f agentcfg.Files, l *Library, g *given, r *Report, dry bool) error {
	orig, err := edit.Read(f.MCP)
	if err != nil {
		return err
	}
	if orig == nil && len(l.Servers) == 0 && len(g.MCP) == 0 {
		return nil
	}
	d, err := edit.Open(edit.FormatOf(f.MCP), orig)
	if err != nil {
		return err
	}
	key := f.MCPKey
	if a.ID == "opencode" && !agentcfg.OpenCodeV2(agentcfg.Detect(e, a).Version, d) {
		key = []string{"mcp"} // OpenCode 1 keeps servers straight under mcp
	}
	at := func(n string) []string { return append(append([]string{}, key...), n) }
	mine := map[string]bool{}
	for _, n := range g.MCP {
		mine[n] = true
	}
	var kept []string
	gone := map[string]bool{} // given before, switched off for this agent now
	for _, n := range sortedKeys(l.Servers) {
		if slices.Contains(l.Off[n], a.ID) {
			gone[n] = mine[n]
			continue // one of the agent's own by that name stays too
		}
		want := entry(f.MCPFormat, n, forOS(e.GOOS, l.Servers[n]))
		if d.Has(at(n)...) && !mine[n] {
			r.problem("%s: kept its own MCP server %q (the library has one by that name)", a.Name, n)
			if !dry {
				g.Own = append(g.Own, "mcp:"+n)
			}
			continue
		}
		kept = append(kept, n)
		if d.Has(at(n)...) && g.MCPSum[n] == digest(want) {
			continue
		}
		if err := d.Delete(at(n)...); err != nil {
			return err
		}
		if err := d.Set(want, at(n)...); err != nil {
			return err
		}
		r.Changes = append(r.Changes, Change{Agent: a.ID, Path: f.MCP, What: "mcp +" + n})
	}
	for _, n := range g.MCP {
		if _, ok := l.Servers[n]; (!ok || gone[n]) && d.Has(at(n)...) {
			if err := d.Delete(at(n)...); err != nil {
				return err
			}
			r.Changes = append(r.Changes, Change{Agent: a.ID, Path: f.MCP, What: "mcp -" + n})
		}
	}
	if dry {
		return nil
	}
	g.MCP, g.MCPSum = kept, map[string]string{}
	for _, n := range kept {
		g.MCPSum[n] = digest(entry(f.MCPFormat, n, forOS(e.GOOS, l.Servers[n])))
	}
	if out := d.Bytes(); string(out) != string(orig) {
		if err := r.bk.keep(a.ID, f.MCP, orig); err != nil {
			return err
		}
		return edit.WriteAtomic(f.MCP, out)
	}
	return nil
}

func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// entry is server s in an agent's MCP schema.
func entry(format, name string, s Server) map[string]any {
	m := map[string]any{}
	put := func(k string, v any) {
		switch t := v.(type) {
		case map[string]string:
			if len(t) == 0 {
				return
			}
		case []string:
			if t == nil {
				v = []string{}
			}
		}
		m[k] = v
	}
	stdio := func(cmd, args, env string) {
		put(cmd, s.Command)
		put(args, s.Args)
		put(env, s.Env)
	}
	switch format {
	case "claude", "crush": // Claude Code, Droid, Crush
		m["type"] = s.transport()
		if s.remote() {
			put("url", s.URL)
			put("headers", s.Headers)
		} else {
			stdio("command", "args", "env")
		}
	case "codex": // a ${VAR} becomes Codex's own keys naming the variable
		if s.remote() {
			put("url", s.URL)
			lit, byVar := map[string]string{}, map[string]string{}
			for k, v := range s.Headers {
				if n, ok := wholeRef(strings.TrimPrefix(v, "Bearer ")); ok && strings.EqualFold(k, "authorization") && strings.HasPrefix(v, "Bearer ") {
					m["bearer_token_env_var"] = n
				} else if n, ok := wholeRef(v); ok {
					byVar[k] = n
				} else {
					lit[k] = v
				}
			}
			put("http_headers", lit)
			put("env_http_headers", byVar)
		} else {
			put("command", s.Command)
			put("args", s.Args)
			lit := map[string]string{}
			var pass []string
			for k, v := range s.Env {
				if n, ok := wholeRef(v); ok && n == k {
					pass = append(pass, k)
				} else {
					lit[k] = v
				}
			}
			put("env", lit)
			if len(pass) > 0 {
				sort.Strings(pass)
				m["env_vars"] = pass
			}
		}
	case "gemini": // Gemini CLI, Qwen Code
		switch s.transport() {
		case "http":
			put("httpUrl", s.URL)
			put("headers", s.Headers)
		case "sse":
			put("url", s.URL)
			put("headers", s.Headers)
		default:
			stdio("command", "args", "env")
		}
	case "opencode": // references are {env:VAR}
		s.Env, s.Headers = openCodeRefs(s.Env), openCodeRefs(s.Headers)
		m["enabled"] = true
		if s.remote() {
			m["type"] = "remote"
			put("url", s.URL)
			put("headers", s.Headers)
		} else {
			m["type"] = "local"
			put("command", append([]string{s.Command}, s.Args...))
			put("environment", s.Env)
		}
	case "kimi":
		if s.remote() {
			put("url", s.URL)
			put("transport", s.transport())
			put("headers", s.Headers)
		} else {
			stdio("command", "args", "env")
		}
	case "copilot":
		m["tools"] = []string{"*"}
		if s.remote() {
			m["type"] = s.transport()
			put("url", s.URL)
			put("headers", s.Headers)
		} else {
			m["type"] = "local"
			stdio("command", "args", "env")
		}
	case "antigravity":
		if s.remote() {
			put("serverUrl", s.URL)
			put("headers", s.Headers)
		} else {
			stdio("command", "args", "env")
		}
	case "goose":
		m["enabled"], m["name"], m["timeout"] = true, name, 300
		switch s.transport() {
		case "http":
			m["type"] = "streamable_http"
			put("uri", s.URL)
			put("headers", s.Headers)
		case "sse":
			m["type"] = "sse"
			put("uri", s.URL)
		default:
			m["type"] = "stdio"
			stdio("cmd", "args", "envs")
		}
	default: // the common {command, args, env} / {url, headers}
		if s.remote() {
			put("url", s.URL)
			put("headers", s.Headers)
		} else {
			stdio("command", "args", "env")
		}
	}
	return m
}

// wholeRef is VAR when v is just ${VAR}.
func wholeRef(v string) (string, bool) {
	if m := refLib.FindStringSubmatch(v); m != nil && m[0] == v {
		return m[1], true
	}
	return "", false
}

func openCodeRefs(m map[string]string) map[string]string {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = refLib.ReplaceAllString(v, "{env:$1}")
	}
	return out
}

// ---- skills: a link per skill in the agent's skills folder ----

func syncSkills(e agentcfg.Env, a *agentcfg.Agent, dir string, l *Library, g *given, r *Report, dry bool) {
	want := map[string]bool{}
	var kept []string
	for _, n := range l.Skills {
		want[n] = true
		src := filepath.Join(l.Dir, "skills", n)
		dst := filepath.Join(dir, n)
		if ours(dst, src) {
			kept = append(kept, n)
			if e.GOOS == "windows" && !dry { // a copy: refresh it
				if err := placeCopy(src, dst); err != nil {
					r.problem("%s: skill %q: %v", a.Name, n, err)
				}
			}
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			r.problem("%s: kept its own skill %q (the library has one by that name)", a.Name, n)
			if !dry {
				g.Own = append(g.Own, "skill:"+n)
			}
			continue
		}
		kept = append(kept, n)
		r.Changes = append(r.Changes, Change{Agent: a.ID, Path: dst, What: "skill +" + n})
		if dry {
			continue
		}
		if err := link(e, src, dst); err != nil {
			r.problem("%s: skill %q: %v", a.Name, n, err)
		}
	}
	for _, n := range g.Skills {
		dst := filepath.Join(dir, n)
		if want[n] || !ours(dst, filepath.Join(l.Dir, "skills", n)) {
			continue
		}
		r.Changes = append(r.Changes, Change{Agent: a.ID, Path: dst, What: "skill -" + n})
		if !dry {
			if err := unplace(e, dst); err != nil {
				r.problem("%s: skill %q: %v", a.Name, n, err)
				kept = append(kept, n) // still ours: taken away next time
			}
		}
	}
	if !dry {
		g.Skills = kept
	}
}

// ours reports whether dst is Paddock's link (or copy) of src.
func ours(dst, src string) bool {
	if t, err := os.Readlink(dst); err == nil {
		return t == src
	}
	_, err := os.Stat(filepath.Join(dst, copyMark))
	return err == nil
}

// link links dst to src; on Windows, where links need privileges, it
// copies the folder and marks the copy as Paddock's.
func link(e agentcfg.Env, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if e.GOOS != "windows" {
		return os.Symlink(src, dst)
	}
	return placeCopy(src, dst)
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
