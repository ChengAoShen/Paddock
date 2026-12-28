// Package agentd runs agent sessions on this machine: it starts coding
// agents over ACP, keeps them running whether or not a client is
// connected, logs every event to disk, queues their permission requests
// for any client to answer, checkpoints their working trees and serves all
// of it over a local HTTP API (see Handler).
package agentd

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/changed"
)

// DefaultListen is where agentd serves its API.
const DefaultListen = "127.0.0.1:3536"

// Options configure a Manager.
type Options struct {
	// Self is the executable that serves "acp-native" (Paddock's built-in
	// drivers); empty is this process's own.
	Self string
	// Home is Paddock's directory (config.Home()); sessions go under
	// Home/sessions and attachments under Home/attachments.
	Home string
	// Gateway is the gateway's base URL, e.g. http://127.0.0.1:3535: every
	// session's agent is pointed at it unless created with Direct (on a
	// node, the Hub's gateway through the uplink).
	Gateway string
	// Registry lists the agents; nil loads Home/agents.json over the
	// built-ins.
	Registry *Registry
	// WorktreeDir is the parent directory for session worktrees; empty
	// means <repo>/.paddock/worktrees.
	WorktreeDir string
	// Shell is the program a session's shell terminal runs (with
	// ShellArgs); default $SHELL (Unix) or PowerShell (Windows).
	Shell     string
	ShellArgs []string
	// Scrollback is how much recent output each terminal keeps for
	// viewers that attach later (default DefaultScrollback).
	Scrollback int
	// CheckoutDir is where projects are cloned on this machine when a
	// task is placed here without a checkout (default ~/paddock).
	CheckoutDir string
	Log         *slog.Logger
	// SignIn reads who Claude Code's default home is signed in as (nil:
	// not signed in); nil reads its state file (tests give their own).
	SignIn func() *SignIn
}

// Manager owns the sessions.
type Manager struct {
	keptMu   sync.Mutex // the kept messages of sessions that do not run (kept.go)
	opts     Options
	store    *Store
	att      *Attachments
	reg      *Registry
	installs installs // one-click installs of agents (install.go)
	log      *slog.Logger

	ext atomic.Pointer[Extension]
	// promptHook may rewrite the text of a prompt before it is delivered
	// (the Hub adds its pending notes to the secretary's next message).
	promptHook  atomic.Pointer[func(id, text string) string]
	hidden      atomic.Pointer[func() map[string]bool]   // SetHidden (dirs.go)
	setup       atomic.Pointer[func(repo string) string] // SetWorktreeSetup (wtsetup.go)
	nodesR      atomic.Pointer[NodeRouter]
	approvalSvc *approvalSvc

	signIns signInCache // who Claude Code's default home is signed in as

	mu     sync.Mutex
	live   map[string]*Session
	routes []func(*http.ServeMux)
	terms  map[string]*Term // session + "/" + terminal name
	views  viewers          // clients following sessions' events (idle.go)

	// starting counts sessions' start goroutines: Close waits for them, so
	// none writes a session's files after agentd has stopped. closed (under
	// saveMu, held for reading by every meta save) makes later saves of
	// sessions' goroutines still finishing (a turn's end, a mode change)
	// no-ops.
	starting sync.WaitGroup
	saveMu   sync.RWMutex
	closed   bool

	waitTimers []*time.Timer // allowance waits kept from before a restart (allowance.go)

	changes changes        // OnChange listeners (changes.go)
	signal  changed.Signal // notified with every change (Changes)
}

// Extension adds to agentd from outside the package (the team bus in
// internal/team): MCP servers for each session, a feed of every event,
// context to put before a prompt, and more API routes.
type Extension interface {
	// MCPServers are added to the session's ACP session (new or loaded).
	MCPServers(meta Meta) []acp.McpServer
	// Event sees every event, in order for each session. It runs with the
	// session locked, so it must not block or call back into the session.
	Event(e Event)
	// PromptPrefix is text sent to the agent before the next prompt of a
	// session (e.g. a rewind note or unread team messages); "" for none.
	PromptPrefix(session string) string
	// Routes registers more endpoints on the API (Handler wraps them in
	// the same loopback-only check).
	Routes(mux *http.ServeMux)
}

// SessionEnver is an Extension that also gives each session's agent
// process environment variables of its own (the team bus's address and
// the session's token, for `paddock team send` and the like).
type SessionEnver interface {
	SessionEnv(meta Meta) map[string]string
}

// Extend installs x. Call it before creating or resuming sessions.
func (m *Manager) Extend(x Extension) { m.ext.Store(&x) }

func (m *Manager) extension() Extension {
	if p := m.ext.Load(); p != nil {
		return *p
	}
	return nil
}

// New makes a Manager. Sessions that were live when a previous agentd
// ended are marked exited; Resume brings them back.
func New(opts Options) (*Manager, error) {
	if opts.Home == "" {
		return nil, errors.New("agentd: no home directory")
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	store, err := NewStore(filepath.Join(opts.Home, "sessions"))
	if err != nil {
		return nil, err
	}
	reg := opts.Registry
	if reg == nil {
		if reg, err = LoadRegistry(opts.Home); err != nil {
			return nil, fmt.Errorf("agents.json: %w", err)
		}
	}
	m := &Manager{opts: opts, store: store, att: NewAttachments(filepath.Join(opts.Home, "attachments")), reg: reg, log: opts.Log,
		live: map[string]*Session{}, terms: map[string]*Term{}}
	m.approvalSvc = newApprovalSvc(m)
	store.saved = func() { m.Changed(ChangeMeta) }
	m.approvalSvc.guard.changed = func() { m.Changed(ChangeGuard) }
	m.keepWaits()
	// What earlier versions wrote into the agents' own files and this one
	// no longer wants (Kimi's ask rules).
	if err := agentcfg.Upgrade(m.defaultsEnv()); err != nil {
		m.log.Warn("tidying the agents' files", "err", err)
	}
	m.undoUnchosenWiring()
	return m, nil
}

// Agents lists the known agents.
func (m *Manager) Agents() []Agent {
	list := m.reg.List()
	d, _ := m.Defaults()
	reportedMu.Lock()
	rep := m.loadReported()
	reportedMu.Unlock()
	for i := range list {
		v, ok := d[list[i].ID]
		if ok {
			list[i].Defaults = &v
		}
		if r, ok := rep[reportedKey(list[i].ID, driverOf(list[i].ID, ""))]; ok {
			list[i].Reported = &r
		}
		list[i].Tunable = agentcfg.Supports(list[i].ID)
		if claudeCode(list[i]) {
			list[i].UserDefaultMode = userClaudeDefaultMode()
		}
		// A program with no threshold of its own, whose sessions listed a
		// compact command: Paddock runs it between turns (autoCompact).
		if t := &list[i].Tunable; t.Compact == "" && !agentcfg.NativeCompact(list[i].ID) && list[i].Reported != nil && list[i].Reported.Compact != "" {
			t.Compact, t.CompactToggle, t.CompactVia = "percent", true, list[i].Reported.Compact
		}
	}
	return list
}

// mcpServers are the MCP servers given to a session: the extension's
// (the team bus, the `paddock` MCP server).
func (m *Manager) mcpServers(meta Meta) []acp.McpServer {
	if a, ok := m.reg.Get(meta.Agent); ok && a.NoMCP {
		return nil // it refuses session/new with any (Codewhale)
	}
	var out []acp.McpServer
	if x := m.extension(); x != nil {
		out = x.MCPServers(meta)
	}
	return absMCP(meta.Agent, append(out, requestMCP(meta.MCP)...)) // programquirks.go
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// self is the executable of the built-in drivers.
func (m *Manager) self() string {
	if m.opts.Self != "" {
		return m.opts.Self
	}
	exe, _ := os.Executable()
	return exe
}
