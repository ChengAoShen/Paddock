package agentd

// MCP servers installed while a conversation runs. Claude Code and Codex
// read their MCP servers only when their program starts (~/.claude.json,
// ~/.codex/config.toml: where the Extensions page writes them, as do the
// person and the programs' own `mcp add`), so a conversation that was
// running when a server was added would never see it. agentd reads the
// servers a session's program starts on (mcpView). When a prompt is about
// to go to it and they have changed since, the program is started again
// first on the same conversation, the way the idle stop and a resume do,
// and a quiet line says what changed. Never mid-turn: only when nothing
// runs, waits for an answer, works in the background or holds the
// session, and never for a program that cannot load its conversation
// again.

import (
	"context"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/library"
)

// mcpView is what a session's program read of its MCP servers when it
// started: the file, its time and size then, and its servers by name with
// a digest of each entry.
type mcpView struct {
	path    string
	key     []string
	mod     time.Time
	size    int64
	servers map[string]string
}

// MCPChange is a notice's "mcp": the servers added, removed and changed
// since the program last started.
type MCPChange struct {
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Changed []string `json:"changed,omitempty"`
}

func (c MCPChange) empty() bool { return len(c.Added)+len(c.Removed)+len(c.Changed) == 0 }

// text is the notice's line in English (convfold words it in the page's
// language).
func (c MCPChange) text() string {
	var parts []string
	for _, p := range []struct {
		names []string
		how   string
	}{{c.Added, " added"}, {c.Removed, " removed"}, {c.Changed, " changed"}} {
		if len(p.names) > 0 {
			parts = append(parts, strings.Join(p.names, ", ")+p.how)
		}
	}
	return "MCP servers updated: " + strings.Join(parts, "; ")
}

// mcpDiff is what changed from old to now.
func mcpDiff(old, now map[string]string) MCPChange {
	var c MCPChange
	for n, d := range now {
		switch od, ok := old[n]; {
		case !ok:
			c.Added = append(c.Added, n)
		case od != d:
			c.Changed = append(c.Changed, n)
		}
	}
	for n := range old {
		if _, ok := now[n]; !ok {
			c.Removed = append(c.Removed, n)
		}
	}
	sort.Strings(c.Added)
	sort.Strings(c.Removed)
	sort.Strings(c.Changed)
	return c
}

// mcpFileOf is the file a session's program reads its MCP servers from
// and the key they are under, with getenv its environment; "" when it has
// none Paddock knows. A test points it elsewhere.
var mcpFileOf = func(meta Meta, getenv func(string) string) (string, []string) {
	c := agentcfg.Find(agentcfg.CanonicalID(meta.Agent))
	if c == nil || c.Files == nil {
		return "", nil
	}
	e := agentcfg.System()
	e.Getenv = getenv
	f := c.Files(e)
	return f.MCP, f.MCPKey
}

// mcpRead is the servers read of one file as it was (its time and size).
type mcpRead struct {
	mod     time.Time
	size    int64
	servers map[string]string
}

// mcpReads keeps the last read of each file, so the sessions of one
// program read a file that changed once, not each.
var mcpReads = struct {
	sync.Mutex
	m map[string]mcpRead
}{m: map[string]mcpRead{}}

func statOf(path string) (time.Time, int64) {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}, -1
	}
	return fi.ModTime(), fi.Size()
}

// serversIn is library.ServersIn of path as it is at mod and size.
func serversIn(path string, key []string, mod time.Time, size int64) (map[string]string, error) {
	mcpReads.Lock()
	r, ok := mcpReads.m[path]
	mcpReads.Unlock()
	if ok && r.mod.Equal(mod) && r.size == size {
		return r.servers, nil
	}
	servers, err := library.ServersIn(path, key)
	if err != nil {
		return nil, err
	}
	mcpReads.Lock()
	mcpReads.m[path] = mcpRead{mod, size, servers}
	mcpReads.Unlock()
	return servers, nil
}

// mcpViewFor reads the MCP servers session meta's program is about to
// start on with sl; nil for a program whose servers it cannot follow.
func mcpViewFor(meta Meta, sl SessionLaunch) *mcpView {
	path, key := mcpFileOf(meta, func(k string) string {
		if slices.Contains(sl.Unset, k) {
			return ""
		}
		if v, ok := sl.Env[k]; ok {
			return v
		}
		return os.Getenv(k)
	})
	if path == "" {
		return nil
	}
	mod, size := statOf(path) // before the read: a write after it is a change
	servers, err := serversIn(path, key, mod, size)
	if err != nil {
		return nil
	}
	return &mcpView{path: path, key: key, mod: mod, size: size, servers: servers}
}

// mcpReloadableLocked: a prompt waits and the session could start its
// program again without cutting anything short: no turn, approval,
// background task, compaction, hold or move; a mode grant (which a
// restart ends) or a running goal (which a restart pauses) waits too.
// The caller holds s.mu.
func (s *Session) mcpReloadableLocked() bool {
	return s.mcp != nil && s.client != nil && len(s.queue) > 0 && s.idleLocked() &&
		s.pending == 0 && !s.tasksRunningLocked() && s.meta.ACPSession != "" &&
		s.meta.ModeGrant == nil && (s.meta.Goal == nil || s.meta.Goal.State != GoalRunning)
}

// mcpReload starts the program again, before the prompt that waits, when
// the MCP servers it started on have changed. It reports whether it did:
// the session is then moving and the program started again takes the
// prompts. Run on the session's loop, between turns.
func (s *Session) mcpReload() bool {
	s.mu.Lock()
	v, c := s.mcp, s.client
	ok := s.mcpReloadableLocked()
	s.mu.Unlock()
	if !ok {
		return false
	}
	mod, size := statOf(v.path)
	if mod.Equal(v.mod) && size == v.size {
		return false
	}
	now, err := serversIn(v.path, v.key, mod, size)
	if err != nil {
		return false // half written, say: the next prompt looks again
	}
	change := mcpDiff(v.servers, now)
	if change.empty() {
		s.mu.Lock()
		v.mod, v.size = mod, size // the file changed, its servers did not
		s.mu.Unlock()
		return false
	}
	if !c.CanLoad() && !resumesFirst(s.agent, c) {
		return false // started again it would lose the conversation
	}
	id := s.Meta().ID
	s.mu.Lock()
	ok = s.mcpReloadableLocked() && s.mcp == v
	if ok {
		// A terminal the agent runs in its folder goes on only while the
		// program does (as the idle stop holds it).
		s.m.mu.Lock()
		for key, t := range s.m.terms {
			if strings.HasPrefix(key, id+"/") && t.Running() {
				ok = false
				break
			}
		}
		s.m.mu.Unlock()
	}
	if ok {
		s.moving = true
	}
	s.mu.Unlock()
	if !ok {
		return false
	}
	go s.m.relaunchForMCP(id, change)
	return true
}

// mcpRetryAfter is how long a failed restart waits to try once more.
var mcpRetryAfter = 2 * time.Second

// relaunchForMCP stops session id's program and resumes its conversation
// in a new one, which reads its MCP servers afresh; the line saying what
// changed comes before the prompts that waited.
func (m *Manager) relaunchForMCP(id string, change MCPChange) {
	s := m.get(id)
	if s == nil {
		return
	}
	s.stop()
	// Taken after the stop: nothing is queued on the old session after it.
	s.mu.Lock()
	queue := slices.Clone(s.queue)
	s.queue = nil
	s.mu.Unlock()
	_, err := m.Resume(context.Background(), id)
	if err != nil {
		// Once more after a moment: a program that just exited may still
		// hold its conversation.
		time.Sleep(mcpRetryAfter)
		_, err = m.Resume(context.Background(), id)
	}
	if err != nil {
		m.log.Warn("starting again for the MCP servers", "session", id, "err", err)
		// The prompts that waited are never dropped in silence: the
		// conversation says what was not sent, so the person sends it
		// again (a message resumes the conversation).
		var texts []string
		for _, p := range queue {
			if t := strings.TrimSpace(p.Text); t != "" {
				texts = append(texts, t)
			}
		}
		msg := "Could not restart the agent for its new MCP servers: " + err.Error()
		if len(texts) > 0 {
			msg += "\nNot sent, send it again:\n" + strings.Join(texts, "\n")
		}
		if os := m.get(id); os != nil {
			os.publish(EventError, map[string]any{"message": msg})
		}
		return
	}
	ns := m.get(id)
	if ns == nil {
		return
	}
	ns.publish(EventNotice, map[string]any{"message": change.text(), "note": "mcp", "mcp": change})
	for _, p := range queue {
		_ = ns.enqueue(p, false)
	}
}
