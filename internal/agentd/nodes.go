package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"paddock/internal/acp"
	"paddock/internal/worktree"
)

// NodeRouter serves the sessions that run on other machines (nodes) so
// that this agentd (the Hub) shows every machine's sessions as its own;
// internal/nodes implements it. A node's session ids are namespaced:
// "<node>_<id on the node>", and so are its approval ids.
type NodeRouter interface {
	// Owns reports whether a session or approval id belongs to a node.
	Owns(id string) bool
	// Pick resolves where a new session of agent runs: node is a node
	// name or "auto" (by load); "" means this machine.
	Pick(node, agent string) (string, error)
	Create(ctx context.Context, node string, req CreateRequest) (Meta, error)
	Session(id string) (Meta, error)
	Sessions() []Meta
	Resume(ctx context.Context, id string) (Meta, error)
	Prompt(ctx context.Context, id string, req PromptRequest) error
	Cancel(ctx context.Context, id string) error
	Unqueue(ctx context.Context, id, qid string) error
	// SessionDo sends a request about the session to its node's API:
	// method on /v1/sessions/<its id there>/<sub>, with body as JSON (the
	// queue's send, move and resume, and a cancel that keeps the queue).
	SessionDo(ctx context.Context, id, method, sub string, body any) error
	Stop(ctx context.Context, id string) error
	Events(ctx context.Context, id string, since int64) (<-chan Event, error)
	Approvals() []Approval
	Answer(ctx context.Context, id, decision string) error
	Checkpoints(id string) ([]worktree.Checkpoint, error)
	Diff(id string, n int) (string, error)
	Restore(id string, n int) (worktree.Checkpoint, error)
	// Publish adds an event to the session's log on its node; it must not
	// block (it is called with the team layer's locks held).
	Publish(id, kind string, data any) bool
	ReadFile(id, path string) ([]byte, error)
	WriteFile(id, path string, data []byte) error
	// API is a client of a connected node's agentd API (its own session
	// ids, without the namespace): what has no method here goes through it
	// (terminals, snapshots, clones).
	API(node string) (*Remote, error)
}

// Machine is a computer a team's agents run on, as the board shows it
// (docs/archive/CONCEPTS-愿景-2026-11.md §3 "多机器的可视化"): the Hub itself ("local") or a node.
// internal/nodes lists them and the team layer counts its agents on each
// (team.Machine is this type).
type Machine struct {
	Name     string `json:"name"` // "local" for the Hub, else the node's name
	Kind     string `json:"kind"` // hub | ssh | dial-in
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os,omitempty"`
	Arch     string `json:"arch,omitempty"`
	This     bool   `json:"this,omitempty"` // the Hub
	// Online is the connection to the Hub; Status is online | connecting
	// | offline (with Error).
	Online   bool      `json:"online"`
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
	LastSeen time.Time `json:"last_seen,omitzero"`
	// LatencyMS is the round trip to the node over its connection (0 for
	// the Hub or unknown).
	LatencyMS float64 `json:"latency_ms,omitempty"`
	CPUs      int     `json:"cpus,omitempty"`
	Load      float64 `json:"load"`               // 1-minute load average
	MemUsed   float64 `json:"mem_used,omitempty"` // 0..1 (0: unknown)
	MemTotal  uint64  `json:"mem_total,omitempty"`
	// Sessions are the live sessions on the machine (every team);
	// Agents are this team's agents on it (in TeamStatus).
	Sessions int `json:"sessions"`
	Agents   int `json:"agents"`
}

// SetNodes installs the router for other machines' sessions.
func (m *Manager) SetNodes(r NodeRouter) { m.nodesR.Store(&r) }

func (m *Manager) router() NodeRouter {
	if p := m.nodesR.Load(); p != nil {
		return *p
	}
	return nil
}

// remote returns the router when id is a session (or approval) on
// another machine.
func (m *Manager) remote(id string) NodeRouter {
	if r := m.router(); r != nil && r.Owns(id) {
		return r
	}
	return nil
}

// IsLocalNode reports whether a node name means this machine.
func IsLocalNode(node string) bool {
	switch node {
	case "", "local", "this", "hub":
		return true
	}
	return false
}

// AddRoutes registers more endpoints on the API (besides the
// extension's), e.g. the Hub's /v1/nodes. Call it before Handler.
func (m *Manager) AddRoutes(f func(mux *http.ServeMux)) {
	m.mu.Lock()
	m.routes = append(m.routes, f)
	m.mu.Unlock()
}

// Relay hands an event of a session on another machine to the extension
// (the team layer imports it like a local one).
func (m *Manager) Relay(e Event) {
	if x := m.extension(); x != nil {
		x.Event(e)
	}
	switch e.Kind {
	case EventPermission:
		var a Approval
		if json.Unmarshal(e.Data, &a) == nil {
			m.enrich(&a)
			raw, _ := json.Marshal(a)
			m.feed(FeedApproval, e.Session, json.RawMessage(raw))
			go m.NodeApproval(a)
		}
	case EventResolved:
		var r Resolution
		if json.Unmarshal(e.Data, &r) == nil {
			m.mu.Lock()
			delete(m.autoSeen, r.ID)
			m.mu.Unlock()
		}
		m.feedEvent(e)
	default:
		m.feedEvent(e)
	}
}

// NodeApproval runs the Hub's rules on a pending request of a node's
// session (namespaced ids). Rules live on the Hub, so they are evaluated
// here; the node already applied the session's mode and its guard, and
// the Hub checks its own guard again before a rule may allow anything.
func (m *Manager) NodeApproval(a Approval) {
	rs := m.ruleStore()
	if rs == nil || a.Type != ApprovalPermission && a.Type != "" || len(a.Danger) > 0 {
		return
	}
	m.mu.Lock()
	seen := m.autoSeen[a.ID]
	m.autoSeen[a.ID] = true
	if len(m.autoSeen) > 4096 {
		clear(m.autoSeen)
	}
	m.mu.Unlock()
	if seen {
		return
	}
	meta, err := m.Session(a.Session)
	if err != nil {
		return
	}
	m.enrich(&a)
	hits := m.guard.Check(a.Facts, guardScope(meta))
	rules, err := rs.Rules()
	if err != nil {
		return
	}
	r, ok := matchRules(rules, subjectOf(a, meta))
	if !ok || r.Decision != "reject" && len(hits) > 0 {
		return
	}
	_ = rs.TouchRule(r.ID)
	d := acp.AllowOnce
	if r.Decision == "reject" {
		d = acp.RejectOnce
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.AnswerWith(ctx, a.ID, AnswerRequest{Decision: d, By: "rule", RuleID: r.ID}); err != nil {
		m.log.Warn("rule answer for node approval failed", "approval", a.ID, "err", err)
	}
}

// MCPServers are the MCP servers a session with meta gets: the
// extension's (the team bus) and those its create request carried.
func (m *Manager) MCPServers(meta Meta) []acp.McpServer { return m.mcpServers(meta) }

// SessionStore is where sessions are kept on disk; the Hub keeps its
// copies of other machines' sessions there too.
func (m *Manager) SessionStore() *Store { return m.store }

// ReadFile reads a file in a session's working directory (path relative
// to it, or absolute inside it), on whichever machine runs the session.
func (m *Manager) ReadFile(id, path string) ([]byte, error) {
	if r := m.remote(id); r != nil {
		return r.ReadFile(id, path)
	}
	meta, err := m.Session(id)
	if err != nil {
		return nil, err
	}
	full, err := acp.Confine(meta.Dir, path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	if fi.Size() > MaxAttachment {
		return nil, fmt.Errorf("%s is too large (%d bytes)", path, fi.Size())
	}
	return os.ReadFile(full)
}

// WriteFile writes a file in a session's working directory.
func (m *Manager) WriteFile(id, path string, data []byte) error {
	if r := m.remote(id); r != nil {
		return r.WriteFile(id, path, data)
	}
	meta, err := m.Session(id)
	if err != nil {
		return err
	}
	full, err := acp.Confine(meta.Dir, path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o644)
}

// requestMCP resolves the MCP servers a create request carried: an empty
// command means this executable (the Hub does not know where a node
// keeps its binary).
func requestMCP(list []acp.McpServer) []acp.McpServer {
	out := make([]acp.McpServer, 0, len(list))
	for _, s := range list {
		if s.Command == "" && s.URL == "" {
			if exe, err := os.Executable(); err == nil {
				s.Command = exe
			}
		}
		out = append(out, s)
	}
	return out
}

func sortMetas(list []Meta) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
}

var errNoNodes = errors.New("no other machines are connected to this agentd")
