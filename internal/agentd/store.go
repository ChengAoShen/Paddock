package agentd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Event kinds in a session's log.
const (
	EventSession    = "session"    // the session was created or resumed: Meta
	EventReady      = "ready"      // the agent is up: agent info, modes, models, configOptions
	EventPrompt     = "prompt"     // the user's prompt: PromptRecord
	EventUpdate     = "update"     // an ACP session/update, as received
	EventPermission = "permission" // the agent asks: Approval
	EventResolved   = "resolved"   // a permission request was answered: Resolution
	EventTurnEnd    = "turn_end"   // a turn ended: {stop_reason, error, usage}
	EventStatus     = "status"     // the session's status changed: {status}
	EventCheckpoint = "checkpoint" // a checkpoint was taken or restored
	EventError      = "error"      // something failed: {message}
	EventNotice     = "notice"     // informational: {message}
	EventBus        = "bus"        // a team bus message to or from the session (internal/team)
	EventTerminal   = "terminal"   // the session switched between conversation and terminal mode: {view, terminal}
	EventQueue      = "queue"      // the prompts waiting for their turn changed: {queue: [QueuedPrompt], paused}
	EventMode       = "mode"       // the session's permission mode changed: ModeEvent
	// EventTermOutput is the output of a command the agent runs in an ACP
	// terminal (terminal/create), as it comes: TermOutput. A tool call
	// names the terminal in its content ({type: "terminal", terminalId}).
	EventTermOutput = "terminal_output"
	EventConfig     = "config" // Paddock changed one of the agent's config options: ConfigEvent
)

// Session statuses.
const (
	StatusStarting = "starting"
	StatusIdle     = "idle"
	StatusRunning  = "running"
	StatusWaiting  = "waiting" // a permission request is pending
	StatusStopped  = "stopped"
	StatusExited   = "exited" // the agent process ended on its own
	StatusError    = "error"
	// StatusTerminal: the agent runs in its own interface in a terminal
	// (terminal mode); its ACP process is stopped meanwhile.
	StatusTerminal = "terminal"
)

// Event is one line of a session's events.jsonl.
type Event struct {
	Seq     int64           `json:"seq"`
	Time    time.Time       `json:"time"`
	Session string          `json:"session"`
	Kind    string          `json:"kind"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Meta describes a session; the index holds one per session.
type Meta struct {
	ID        string `json:"id"`
	Agent     string `json:"agent"`
	AgentName string `json:"agent_name,omitempty"`
	Icon      string `json:"icon,omitempty"`
	// Dir is where the agent works: the worktree when there is one.
	Dir string `json:"dir"`
	// Repo and Branch are set when the session has its own worktree.
	Repo     string `json:"repo,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Branch   string `json:"branch,omitempty"`
	// RepoBranch is the branch the repository's checkout was on when the
	// worktree was made (what the project is on; Branch is the session's).
	RepoBranch string `json:"repo_branch,omitempty"`
	Model      string `json:"model,omitempty"`
	// Driver is "native" when the session runs through Paddock's driver
	// of the agent's own protocol: every Claude Code and Codex session
	// since 0.0.22. One recorded before with their ACP adapters ("") reads
	// as "native" (driverOf) and resumes the same conversation through
	// Paddock's driver: the adapters' session id is the program's own
	// (Claude Code's session id, Codex's thread id), as the driver's is.
	Driver string `json:"driver,omitempty"`
	// Mode is the agent's own ACP mode id (as it last reported it) and
	// PermissionMode Paddock's mode: ask, edit, plan or bypass. ModeGrant
	// is set while a temporary mode (an approved mode request) is on.
	Mode           string     `json:"mode,omitempty"`
	PermissionMode string     `json:"permission_mode,omitempty"`
	ModeGrant      *ModeGrant `json:"mode_grant,omitempty"`
	// WorkMode is the mode a plan's approval switches the session to (a
	// teammate started in plan: the mode it works in); empty means edit.
	WorkMode string `json:"work_mode,omitempty"`
	Effort   string `json:"effort,omitempty"`
	Gateway  bool   `json:"gateway,omitempty"`
	// Only limits the gateway to one kind of subscription ("claude",
	// "codex"): an agent on its own vendor's accounts, switching between
	// them (agentcfg.Default.Switch).
	Only string `json:"only,omitempty"`
	// SignIn is who Claude Code's home was signed in as when a Claude
	// Code session began (identity only), which Claude Code holds the
	// conversation to; SignInNow, filled when the session is read, is who
	// it is signed in as now when that is someone else (signin.go).
	SignIn *SignIn `json:"sign_in,omitempty"`
	// Account is the account a direct session runs on (accounts.go): its
	// sign-in home, chosen when the session starts and moved from when
	// it runs out.
	Account     *SessionAccount `json:"account,omitempty"`
	SignInNow   *SignIn         `json:"sign_in_now,omitempty"`
	AutoApprove bool            `json:"auto_approve,omitempty"`
	ACPSession  string          `json:"acp_session,omitempty"`
	Title       string          `json:"title,omitempty"`
	// TitleKept: the title was given (by whoever made the session, as a
	// team names its agents after their tasks, or by the person): the
	// agent's own titles (session_info_update) do not replace it.
	TitleKept bool      `json:"title_kept,omitempty"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Turns     int       `json:"turns"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	// StopReason says why a stopped session stopped when Paddock stopped
	// it: StopIdle (idle.go). Empty for a stop by the person; cleared when
	// it resumes.
	StopReason string `json:"stop_reason,omitempty"`
	// Browser is the agents' browser of this machine for the session
	// (browser.go): "" when it has none, BrowserReady until it is first
	// used or turned on by hand, BrowserOn from then on.
	Browser string `json:"browser,omitempty"`
	// Bus is the set of `paddock` tools the conversation was first given
	// (mcpbus SetSolo or SetTeam): it keeps that set for its whole life,
	// so its tool list, and the model's prompt cache, never change
	// (internal/team toolset.go). Empty until its server first asks.
	Bus string `json:"bus,omitempty"`
	// Node is the machine the session runs on (a node's name; empty for
	// this one) and Offline is set while that node is disconnected.
	Node    string `json:"node,omitempty"`
	Offline bool   `json:"offline,omitempty"`
	// MCP are MCP servers the create request added.
	MCP []acp.McpServer `json:"mcp,omitempty"`
	// Queue is the prompts waiting for their turn (filled when the
	// session is read; not stored).
	Queue []QueuedPrompt `json:"queue,omitempty"`
	// QueuePaused: the queue waits for the user (a Stop left prompts in
	// it; a resume or the next prompt lets it go on). Steer: the agent
	// takes a prompt for the turn that is running (DeliverSteer). Both are
	// filled when the session is read, like Queue.
	QueuePaused bool `json:"queue_paused,omitempty"`
	Steer       bool `json:"steer,omitempty"`
	// Background is how many background tasks of the session run (filled
	// when the session is read, like Queue): an idle agent with some is
	// still working.
	Background int `json:"background,omitempty"`
	// AutoCompact is set while Paddock compacts the session's context
	// itself between turns (filled when the session is read, like Queue).
	AutoCompact *AutoCompact `json:"auto_compact,omitempty"`
	// Allowance is set while the session waits for allowance: no account
	// can serve its model before Until, when it goes on by itself
	// (allowance.go; filled when the session is read, like Queue).
	Allowance *AllowanceWait `json:"allowance,omitempty"`
	// View is "terminal" while the session is in terminal mode (the
	// agent's own interface runs in its "agent" terminal), else empty
	// (conversation mode, over ACP).
	View string `json:"view,omitempty"`
	// Checkout is the main checkout of the git repository the session
	// works in (on its machine) and Remote that repository's origin URL.
	Checkout string `json:"checkout,omitempty"`
	Remote   string `json:"remote,omitempty"`
	// DirGone: the session's project folder is no longer on this machine
	// (filled in the session list's answer, never stored; folderstate.go).
	DirGone bool `json:"dir_gone,omitempty"`
	// DiskAway: the folder is on a disk that is not connected now
	// (filled like DirGone; folderstate.go).
	DiskAway bool `json:"disk_away,omitempty"`
	// Settings are the working settings the session started with (the
	// agent's defaults then, or the create request's), kept so that a
	// resume starts the agent the same way.
	Settings *agentcfg.Settings `json:"settings,omitempty"`
	// SideOf is set on a side thread (a side question about the work of
	// another session): that session's id. A side thread only reads (every
	// request of it is answered by Paddock: read-only ones allowed, the
	// rest refused, no one asked), is left out of the session list (GET
	// /v1/sessions without side=1) and gets no team tools.
	SideOf string `json:"side_of,omitempty"`
	// Role is set on a session Paddock keeps for a purpose of its own (a
	// Bot: RoleSecretary, RoleAdvisor). What each role may do is its row
	// of the grants table (grants.go); the rest is the team layer's.
	Role string `json:"role,omitempty"`
	// Goal is the session's goal (goal.go): at most one, run by the
	// program's own goal where it has one, else by Paddock's rounds.
	Goal *SessionGoal `json:"goal,omitempty"`
	// Outage is set while the session cannot go on by itself: its program
	// ended on its own, or its model ran out of allowance (outage.go). It
	// is kept with the session, and cleared when it is resumed or a turn
	// of it ends well.
	Outage *Outage `json:"outage,omitempty"`
	// History is the session's status changes, oldest first, bounded
	// (history.go): the board's timeline of what it did when.
	History []StatusMark `json:"history,omitempty"`
}

// Store keeps sessions on disk under root (config.Home()/sessions):
//
//	index.json          every session's Meta
//	<id>/meta.json      the session's Meta
//	<id>/events.jsonl   the live tail of the log: one JSON event per line
//	<id>/events.jsonl.zst          the sealed history: zstd frames of
//	                               whole lines (logarchive.go)
//	<id>/events.jsonl.sealing      a seal in progress or cut short
//	<id>/events.lock    the lock between the processes writing the log
//	                    and a seal (loglock.go)
//	<id>/agent.log      the agent's stderr (agent.log.1 the one before)
//
// A session's events are the archive's, then a .sealing file's, then the
// tail's, in seq order (logarchive.go).
type Store struct {
	root string
	mu   sync.Mutex // index.json and the cache of it below

	// index is index.json as last read or written by this Store and
	// indexStat the file it came from: while the file on disk is that
	// same file (same inode, size and modification time) it is not read
	// again. The UI polls the session list and team status all the time,
	// and parsing the whole index on every poll kept the Hub busy in GC.
	// Other processes (paddock run) writing the index replace the file,
	// which the stat notices.
	index     []Meta
	indexStat os.FileInfo
	// saved, when set, is called after each Save (Manager.OnChange).
	saved func()

	logMu sync.Mutex
	logs  map[string]*eventLog // the sessions' logs open for appending
	open  map[string]int       // how many eventLogs of each session are open
	locks map[string]*sync.Mutex

	seqMu sync.Mutex
	seqs  map[string]*seqIndex     // where in each events.jsonl a seq begins (seqindex.go)
	arcs  map[string]*archiveIndex // each events.jsonl.zst's frames (logarchive.go)

	sealPass sync.Mutex // one seal pass at a time (SealIdle)
}

// NewStore uses root, creating it.
func NewStore(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Dir is a session's directory.
func (s *Store) Dir(id string) string { return filepath.Join(s.root, id) }

// Index lists all sessions, newest first.
func (s *Store) Index() ([]Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readIndex()
}

// readIndex returns the index, from the cache when index.json has not
// changed since it was last read or written. The list is the caller's own
// (a copy of the cache's); the Metas' pointers, maps and slices are
// shared with the cache and must not be changed in place. s.mu is held.
func (s *Store) readIndex() ([]Meta, error) {
	p := filepath.Join(s.root, "index.json")
	st, err := os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		s.index, s.indexStat = nil, nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if s.indexStat != nil && sameIndexFile(s.indexStat, st) {
		return slices.Clone(s.index), nil
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		s.index, s.indexStat = nil, nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Meta
	if err := json.Unmarshal(b, &list); err != nil {
		s.index, s.indexStat = nil, nil
		return nil, err
	}
	for i := range list {
		list[i].Driver = driverOf(list[i].Agent, list[i].Driver)
	}
	// The stat was taken before the read: if the file was replaced in
	// between, the next call sees a different file and reads it again.
	s.index, s.indexStat = list, st
	return slices.Clone(list), nil
}

// writeIndexLocked writes list as index.json and keeps it as the cache.
// s.mu is held.
func (s *Store) writeIndexLocked(list []Meta) error {
	p := filepath.Join(s.root, "index.json")
	b, _ := json.MarshalIndent(list, "", "  ")
	st, err := writeAtomicStat(p, b)
	indexWritten()
	if err != nil {
		s.index, s.indexStat = nil, nil
		return err
	}
	// st is the written file's own (taken before the rename), not the
	// path's after it: another process replacing the index in between
	// must not leave this list cached under its file.
	if st != nil {
		s.index, s.indexStat = slices.Clone(list), st
	} else {
		s.index, s.indexStat = nil, nil
	}
	return nil
}

// indexWritten runs after the Store writes index.json (tests: another
// process writing it at that moment).
var indexWritten = func() {}

func sameIndexFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// Save writes a session's meta.json and its entry in the index. The index
// is re-read each time, so several processes (agentd and `paddock run`)
// can share it.
func (s *Store) Save(m Meta) error {
	err := s.save(m)
	if s.saved != nil {
		s.saved()
	}
	return err
}

func (s *Store) save(m Meta) error {
	if err := os.MkdirAll(s.Dir(m.ID), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := writeAtomic(filepath.Join(s.Dir(m.ID), "meta.json"), b); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.readIndex()
	if err != nil {
		list = nil // a broken index is rebuilt from what we know
	}
	found := false
	for i := range list {
		if list[i].ID == m.ID {
			list[i], found = m, true
		}
	}
	if !found {
		list = append(list, m)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	return s.writeIndexLocked(list)
}

// Load reads a session's meta.json.
func (s *Store) Load(id string) (Meta, error) {
	var m Meta
	if !validID(id) {
		return m, fmt.Errorf("bad session id %q", id)
	}
	b, err := os.ReadFile(filepath.Join(s.Dir(id), "meta.json"))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(b, &m)
	m.Driver = driverOf(m.Agent, m.Driver)
	return m, err
}

// driverOf is the driver a session of agent runs through, recorded as
// driver: "native" for a program Paddock has a driver of (Claude Code,
// Codex), whatever an older session recorded (their ACP adapters, "").
func driverOf(agent, driver string) string {
	if a := agentcfg.Find(agent); a != nil && a.Native != "" {
		return "native"
	}
	return driver
}

// ReadEvents returns a session's events with Seq > since.
// It starts reading where the seq index puts since (seqindex.go), and
// decodes only the lines after it: asking for the events since the last
// one seen reads the end of the log, not the whole of it.
func (s *Store) ReadEvents(id string, since int64) ([]Event, error) {
	var out []Event
	err := s.EachEvent(id, since, func(e Event) bool {
		out = append(out, e)
		return true
	})
	return out, err
}

// EachEvent calls fn with each of a session's events with Seq > since, in
// order, until fn returns false. It reads the log a line at a time: a
// log of tens of megabytes is never held whole (ReadEvents holds what it
// returns).
func (s *Store) EachEvent(id string, since int64, fn func(Event) bool) error {
	return s.EachEventOf(id, since, nil, fn)
}

// EachEventOf is EachEvent for the events of the given kinds only (all,
// when kinds is empty): the lines of other kinds are not decoded.
func (s *Store) EachEventOf(id string, since int64, kinds []string, fn func(Event) bool) error {
	var marks [][]byte
	for _, k := range kinds {
		marks = append(marks, []byte(`"kind":"`+k+`"`))
	}
	stopped := false // fn said stop: the rest is read, not decoded
	_, err := s.scanEvents(id, since, func(line []byte) {
		if stopped || len(marks) > 0 && !containsAny(line, marks) {
			return
		}
		var e Event
		if json.Unmarshal(line, &e) != nil || e.Seq <= since {
			return
		}
		if len(kinds) > 0 && !slices.Contains(kinds, e.Kind) {
			return
		}
		stopped = !fn(e)
	})
	return err
}

// containsAny reports whether line holds one of marks. The Store writes
// its lines compact (json.Marshal), so an event of kind k holds
// "kind":"k"; a mark inside an event's data only costs a decode.
func containsAny(line []byte, marks [][]byte) bool {
	for _, m := range marks {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return false
}

// Append adds events to a session's log as they are (the Hub keeps
// copies of other machines' sessions this way, sequence numbers and all).
func (s *Store) Append(id string, evs ...Event) error {
	s.Flush(id)
	if err := os.MkdirAll(s.Dir(id), 0o700); err != nil {
		return err
	}
	mu := s.sessLock(id) // not while a seal moves the tail away
	mu.Lock()
	defer mu.Unlock()
	lk, err := lockLog(s.Dir(id), false, false) // nor another process's seal (loglock.go)
	if err != nil {
		return err
	}
	defer lk.release()
	f, err := os.OpenFile(filepath.Join(s.Dir(id), logTail), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, e := range evs {
		b, err := json.Marshal(e)
		if err != nil {
			f.Close()
			return err
		}
		buf.Write(append(b, '\n'))
	}
	_, err = f.Write(buf.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// openLog opens a session's event log for appending and returns the last
// sequence number in it. While it is open, this Store's reads of the
// session's events see what waits in it.
func (s *Store) openLog(id string) (*eventLog, int64, error) {
	last, err := s.LastSeq(id)
	if err != nil {
		return nil, 0, err
	}
	// A seal does not take a log that is open (seal).
	mu := s.sessLock(id)
	mu.Lock()
	defer mu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.Dir(id), logTail), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, 0, err
	}
	l := &eventLog{s: s, id: id, f: f}
	s.logMu.Lock()
	if s.logs == nil {
		s.logs = map[string]*eventLog{}
		s.open = map[string]int{}
	}
	if s.logs[id] == nil {
		s.logs[id] = l
	}
	s.open[id]++
	s.logMu.Unlock()
	return l, last, nil
}

// Flush writes what waits in a session's open log (before its events
// are read).
func (s *Store) Flush(id string) {
	s.logMu.Lock()
	l := s.logs[id]
	s.logMu.Unlock()
	if l != nil {
		l.flush()
	}
}

// logFlush is how long an event of a streamed reply waits in memory at
// most before it is written to the session's log.
const logFlush = time.Second

// eventLog is a session's events.jsonl open for appending. The pieces of
// a streamed reply (EventUpdate, EventTermOutput: a message or thought
// chunk, a tool call's progress) wait in memory and go to the file
// together within logFlush; any other event (a prompt, a permission
// request, a turn's end, a status) writes them and itself at once. No
// fsync: a crash of agentd loses at most the last logFlush of a reply's
// pieces, never a prompt or a turn's end.
type eventLog struct {
	s     *Store
	id    string
	mu    sync.Mutex
	f     *os.File
	buf   []byte
	timer *time.Timer
}

// write appends one event's line.
func (l *eventLog) write(kind string, line []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return os.ErrClosed
	}
	l.buf = append(l.buf, line...)
	if (kind != EventUpdate && kind != EventTermOutput) || len(l.buf) >= 256<<10 {
		return l.flushLocked()
	}
	if l.timer == nil {
		l.timer = time.AfterFunc(logFlush, l.flush)
	}
	return nil
}

func (l *eventLog) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.flushLocked()
}

func (l *eventLog) flushLocked() error {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if len(l.buf) == 0 || l.f == nil {
		return nil
	}
	// Under the log's shared lock, to the file that is the tail now: a
	// seal (in another process too) may have moved the one held open
	// away (loglock.go).
	dir := l.s.Dir(l.id)
	lk, err := lockLog(dir, false, false)
	if err != nil {
		return err
	}
	defer lk.release()
	if path := filepath.Join(dir, logTail); !sameFile(l.f, path) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		l.f.Close()
		l.f = f
	}
	_, err = l.f.Write(l.buf)
	logWrites.Add(1)
	l.buf = l.buf[:0]
	return err
}

// logWrites counts the writes to the sessions' logs (the tests' budget).
var logWrites atomic.Int64

// Close writes what waits and closes the file.
func (l *eventLog) Close() error {
	l.mu.Lock()
	var err error
	closed := false
	if l.f != nil {
		err = l.flushLocked()
		if cerr := l.f.Close(); err == nil {
			err = cerr
		}
		l.f, closed = nil, true
	}
	l.mu.Unlock()
	l.s.logMu.Lock()
	if l.s.logs[l.id] == l {
		delete(l.s.logs, l.id)
	}
	if closed {
		if l.s.open[l.id]--; l.s.open[l.id] <= 0 {
			delete(l.s.open, l.id)
		}
	}
	l.s.logMu.Unlock()
	return err
}

func writeAtomic(path string, b []byte) error {
	_, err := writeAtomicStat(path, b)
	return err
}

// writeAtomicStat is writeAtomic that also returns the written file's
// stat, taken before the rename (nil when it could not be taken).
func writeAtomicStat(path string, b []byte) (os.FileInfo, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return nil, err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return nil, err
	}
	st, _ := tmp.Stat()
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	return st, nil
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// MaxAttachment caps one attachment's size: 32 MB, as the app's composers
// (a message's files, a team message's attachments).
const MaxAttachment = 32 << 20

// Attachment is a stored file, named by the SHA-256 of its content.
type Attachment struct {
	Hash string `json:"hash"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
	Path string `json:"path"`
}

// Attachments stores pasted images and files by content hash, so the same
// screenshot sent twice is kept once.
type Attachments struct{ dir string }

// NewAttachments uses dir (config.Home()/attachments).
func NewAttachments(dir string) *Attachments { return &Attachments{dir: dir} }

func extFor(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// Save stores data and returns its attachment.
func (a *Attachments) Save(data []byte, mimeType string) (Attachment, error) {
	if len(data) > MaxAttachment {
		return Attachment{}, fmt.Errorf("attachment is %d bytes; the limit is %d", len(data), MaxAttachment)
	}
	if mimeType == "" {
		mimeType = sniff(data)
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return Attachment{}, err
	}
	path := filepath.Join(a.dir, hash+extFor(mimeType))
	if _, err := os.Stat(path); err != nil {
		if err := writeAtomic(path, data); err != nil {
			return Attachment{}, err
		}
	}
	return Attachment{Hash: hash, Mime: mimeType, Size: int64(len(data)), Path: path}, nil
}

// Open finds a stored attachment by hash and opens its file, for serving
// it without reading it whole.
func (a *Attachments) Open(hash string) (Attachment, *os.File, error) {
	if len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
		return Attachment{}, nil, fmt.Errorf("bad attachment hash %q", hash)
	}
	matches, _ := filepath.Glob(filepath.Join(a.dir, hash+".*"))
	if len(matches) == 0 {
		return Attachment{}, nil, fmt.Errorf("no attachment %s", hash)
	}
	f, err := os.Open(matches[0])
	if err != nil {
		return Attachment{}, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return Attachment{}, nil, err
	}
	return Attachment{Hash: hash, Mime: mime.TypeByExtension(filepath.Ext(matches[0])), Size: fi.Size(), Path: matches[0]}, f, nil
}

// Get finds a stored attachment by hash.
func (a *Attachments) Get(hash string) (Attachment, []byte, error) {
	if len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
		return Attachment{}, nil, fmt.Errorf("bad attachment hash %q", hash)
	}
	matches, _ := filepath.Glob(filepath.Join(a.dir, hash+".*"))
	if len(matches) == 0 {
		return Attachment{}, nil, fmt.Errorf("no attachment %s", hash)
	}
	f, err := os.Open(matches[0])
	if err != nil {
		return Attachment{}, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxAttachment+1))
	if err != nil {
		return Attachment{}, nil, err
	}
	mt := mime.TypeByExtension(filepath.Ext(matches[0]))
	if mt == "" {
		mt = sniff(data)
	}
	return Attachment{Hash: hash, Mime: mt, Size: int64(len(data)), Path: matches[0]}, data, nil
}

func sniff(data []byte) string {
	t := http.DetectContentType(data)
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	return t
}
