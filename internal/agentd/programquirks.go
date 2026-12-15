package agentd

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/proc"
)

// Factory Droid reports a shell command that failed as completed, with
// the exit in its output's last line (agentcfg's ShellExit; Orca's droid
// dialect): the call is marked failed, as the program meant.

var (
	shellExited = regexp.MustCompile(`(?:^|\n)\[Process exited with code (-?\d+)\]\s*$`)
	shellFailed = regexp.MustCompile(`(?m)^Error: Command failed \(exit code: -?\d+\)`)
)

// shellExitFailed reports whether out, a shell call's output, says the
// command failed.
func shellExitFailed(out string) bool {
	if g := shellExited.FindStringSubmatch(out); g != nil {
		return g[1] != "0"
	}
	return shellFailed.MatchString(out)
}

// fixShellExit marks a completed shell call of an agent with ShellExit
// failed when its output says so; u is changed in place, Raw included.
func fixShellExit(agent string, u *acp.SessionUpdate) {
	tc := u.ToolCall
	if tc == nil || tc.Status != "completed" || (tc.Kind != "" && tc.Kind != "execute") {
		return
	}
	if a := agentcfg.Find(agentcfg.CanonicalID(agent)); a == nil || !a.ShellExit {
		return
	}
	var out strings.Builder
	for _, c := range tc.Content {
		if c.Content != nil && c.Content.Type == "text" {
			out.WriteString(c.Content.Text)
		}
	}
	if len(tc.RawOutput) > 0 {
		var s string
		if json.Unmarshal(tc.RawOutput, &s) == nil {
			out.WriteString("\n" + s)
		}
	}
	if !shellExitFailed(strings.TrimSpace(out.String())) {
		return
	}
	tc.Status = "failed"
	var m map[string]json.RawMessage
	if json.Unmarshal(u.Raw, &m) != nil {
		return
	}
	m["status"] = json.RawMessage(`"failed"`)
	if b, err := json.Marshal(m); err == nil {
		u.Raw = b
	}
}

// preferredAuth is the first of the agent's AuthPrefer it offers, whose
// variable is set (in its environment or Paddock's); "" none.
func preferredAuth(a Agent, offered []acp.AuthMethod) string {
	c := agentcfg.Find(agentcfg.CanonicalID(a.ID))
	if c == nil {
		return ""
	}
	for _, p := range c.AuthPrefer {
		if p.IfEnv != "" && strings.TrimSpace(a.Env[p.IfEnv]) == "" && strings.TrimSpace(os.Getenv(p.IfEnv)) == "" {
			continue
		}
		for _, m := range offered {
			if m.ID == p.Method {
				return m.ID
			}
		}
	}
	return ""
}

// resumesFirst: the agent prefers session/resume to session/load
// (agentcfg's ResumeFirst) and offers it.
func resumesFirst(a Agent, c *acp.Client) bool {
	cfg := agentcfg.Find(agentcfg.CanonicalID(a.ID))
	return cfg != nil && cfg.ResumeFirst && c.Has("resume")
}

// absMCP names each stdio MCP server's command by its absolute path for
// an agent that takes no other (agentcfg's AbsMCP: Qoder CLI China,
// DeepSeek Harness); a server whose command is not found is left out.
func absMCP(agent string, servers []acp.McpServer) []acp.McpServer {
	c := agentcfg.Find(agentcfg.CanonicalID(agent))
	if c == nil || !c.AbsMCP {
		return servers
	}
	out := servers[:0:0]
	for _, s := range servers {
		if s.Command != "" && !filepath.IsAbs(s.Command) {
			p, err := exec.LookPath(s.Command)
			if err != nil {
				continue
			}
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			s.Command = p
		}
		out = append(out, s)
	}
	return out
}

// listedModels keeps each program's model listing (agentcfg's
// ListModels) a while: running it costs a second or two.
var listedModels = struct {
	sync.Mutex
	at   map[string]time.Time
	list map[string][]acp.ModelInfo
	def  map[string]string
}{at: map[string]time.Time{}, list: map[string][]acp.ModelInfo{}, def: map[string]string{}}

// listModels gives a session whose agent names no models over ACP the
// ones its listing command names (Qoder CLI China's --list-models).
func (m *Manager) listModels(a Agent, c *acp.Client, sid string) {
	cfg := agentcfg.Find(agentcfg.CanonicalID(a.ID))
	if cfg == nil || len(cfg.ListModels) == 0 || sid == "" {
		return
	}
	if avail, _ := c.Models(sid); len(avail) > 0 {
		return
	}
	listedModels.Lock()
	list, def, at := listedModels.list[a.ID], listedModels.def[a.ID], listedModels.at[a.ID]
	listedModels.Unlock()
	if time.Since(at) > 10*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := proc.Hide(exec.CommandContext(ctx, cfg.ListModels[0], cfg.ListModels[1:]...))
		cmd.Env = os.Environ()
		for k, v := range a.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		out, err := cmd.Output()
		if err != nil {
			m.log.Info("model listing failed", "agent", a.ID, "err", err)
			return
		}
		rows, d := agentcfg.ParseModelList(string(out))
		list, def = nil, d
		for _, r := range rows {
			list = append(list, acp.ModelInfo{ModelID: r.ID, Name: r.Name})
		}
		listedModels.Lock()
		listedModels.list[a.ID], listedModels.def[a.ID], listedModels.at[a.ID] = list, def, time.Now()
		listedModels.Unlock()
	}
	c.ListedModels(sid, list, def)
}

// hasBypassArgs: a session of a with meta starts with a's bypass
// arguments (programArgs).
func hasBypassArgs(a Agent, meta Meta) bool {
	c := agentcfg.Find(agentcfg.CanonicalID(meta.Agent))
	return c != nil && len(c.BypassArgs) > 0 && a.Native == "" && meta.PermissionMode == ModeBypass
}

// bypassChanged starts the program again when the session's mode no
// longer matches the bypass arguments it runs with (Grok Build's
// --always-approve asks nothing whatever its mode): now when idle, else
// once the turn ends (bypassAfterTurn).
func (s *Session) bypassChanged() {
	meta := s.Meta()
	c := agentcfg.Find(agentcfg.CanonicalID(meta.Agent))
	if c == nil || len(c.BypassArgs) == 0 {
		return
	}
	s.mu.Lock()
	want := hasBypassArgs(s.agent, s.meta)
	if want == s.bypassRun || !s.ready || s.stopped {
		s.bypassFix = false
		s.mu.Unlock()
		return
	}
	idle := s.meta.Status == StatusIdle
	s.bypassFix = !idle
	s.mu.Unlock()
	if idle {
		go s.m.relaunchMode(meta.ID)
	}
}

// bypassAfterTurn starts the program again if bypassChanged asked to;
// it reports whether it did.
func (s *Session) bypassAfterTurn() bool {
	s.mu.Lock()
	fix := s.bypassFix && hasBypassArgs(s.agent, s.meta) != s.bypassRun
	s.bypassFix = false
	if fix {
		s.moving = true
	}
	id := s.meta.ID
	s.mu.Unlock()
	if fix {
		go s.m.relaunchMode(id)
	}
	return fix
}

// relaunchMode stops session id's program and resumes its conversation
// in a new one, started for the session's mode now.
func (m *Manager) relaunchMode(id string) {
	s := m.get(id)
	if s == nil {
		return
	}
	s.mu.Lock()
	queue := slices.Clone(s.queue)
	s.queue = nil
	s.mu.Unlock()
	s.stop()
	if _, err := m.Resume(context.Background(), id); err != nil {
		m.log.Warn("starting again for the mode", "session", id, "err", err)
		return
	}
	ns := m.get(id)
	if ns == nil {
		return
	}
	ns.publish(EventNotice, map[string]string{"message": ns.agent.Name + " started again for the new mode."})
	for _, p := range queue {
		_ = ns.enqueue(p, false)
	}
}
