package team

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/convimport"
	"paddock/internal/store"
)

// Turns typed in terminal mode (the agent's own interface in a PTY, see
// agentd's SetView) never pass through ACP, so agentd's event log does
// not have them. The agent writes them to its own history, which is read
// into the conversation tree:
//
//   - Claude Code: its session file (~/.claude/projects/<dir>/<id>.jsonl)
//     is followed while the interface runs, from where it ended when
//     terminal mode began; complete turns are appended as they land,
//     batched (one transaction per read).
//   - Codex: its rollout file is read once the interface exits, and the
//     messages it did not have when terminal mode began are appended.
//
// Following is a stat of one file with a backoff (1 s, doubling to 8 s
// while nothing changes); nothing is written while nothing is typed.

const (
	tailMin = time.Second
	tailMax = 8 * time.Second
)

// termTail follows one session's history while it is in terminal mode.
type termTail struct {
	h       *Hub
	session string
	agent   string
	conv    string
	dir     string
	path    string // found when it exists
	offset  int64
	partial []byte
	reader  *convimport.ClaudeReader
	known   map[string]bool // Codex: message ids there before
	stop    chan struct{}
	done    chan struct{}
}

// TerminalMode is agentd telling that a session's agent interface started
// (on) or exited.
func (h *Hub) TerminalMode(meta agentd.Meta, conv string, on bool) {
	if meta.Agent != "claude" && meta.Agent != "codex" {
		return
	}
	r := h.recs()
	if on {
		t := &termTail{h: h, session: meta.ID, agent: meta.Agent, conv: conv, dir: meta.Dir, stop: make(chan struct{}), done: make(chan struct{})}
		t.begin()
		r.mu.Lock()
		old := r.tails[meta.ID]
		r.tails[meta.ID] = t
		r.mu.Unlock()
		if old != nil {
			old.finish()
		}
		go t.run()
		return
	}
	r.mu.Lock()
	t := r.tails[meta.ID]
	delete(r.tails, meta.ID)
	r.mu.Unlock()
	if t != nil {
		go t.finish() // the exit handler must not wait on the store
	}
}

func (r *records) stopTail(id string) {
	r.mu.Lock()
	t := r.tails[id]
	delete(r.tails, id)
	r.mu.Unlock()
	if t != nil {
		t.finish()
	}
}

func (r *records) stopTails() {
	r.mu.Lock()
	all := r.tails
	r.tails = map[string]*termTail{}
	r.mu.Unlock()
	for _, t := range all {
		t.finish()
	}
}

// claudeHome is Claude Code's config dir.
func claudeHome() string { return historyLocations().Claude }

// findHistory locates the session's history file ("" if not there yet).
func (t *termTail) findHistory() string {
	if t.conv == "" {
		return ""
	}
	switch t.agent {
	case "claude":
		dirs := []string{t.dir}
		if real, err := filepath.EvalSymlinks(t.dir); err == nil && real != t.dir {
			dirs = append(dirs, real)
		}
		for _, d := range dirs {
			p := filepath.Join(convimport.ClaudeProjectDir(claudeHome(), d), t.conv+".jsonl")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	case "codex":
		matches, _ := filepath.Glob(filepath.Join(historyLocations().Codex, "sessions", "*", "*", "*", "rollout-*"+t.conv+".jsonl"))
		if len(matches) > 0 {
			return matches[len(matches)-1]
		}
	}
	return ""
}

// begin notes where the history is when terminal mode starts.
func (t *termTail) begin() {
	t.path = t.findHistory()
	switch t.agent {
	case "claude":
		t.reader = convimport.NewClaudeReader(t.conv)
		if t.path != "" {
			if fi, err := os.Stat(t.path); err == nil {
				t.offset = fi.Size()
			}
		}
	case "codex":
		t.known = map[string]bool{}
		if t.path != "" {
			if cs, err := convimport.ReadFile(t.path, convimport.Codex); err == nil {
				for _, m := range cs[0].Messages {
					t.known[m.ID] = true
				}
			}
		}
	}
}

func (t *termTail) run() {
	defer close(t.done)
	if t.agent != "claude" {
		select {
		case <-t.stop:
		case <-t.h.ctx.Done():
		}
		t.readCodex()
		return
	}
	wait := tailMin
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-t.stop:
			t.readClaude(true)
			return
		case <-t.h.ctx.Done():
			return
		case <-timer.C:
		}
		if t.readClaude(false) {
			wait = tailMin
		} else {
			wait = min(wait*2, tailMax)
		}
		timer.Reset(wait)
	}
}

// finish stops following, after a last read.
func (t *termTail) finish() {
	select {
	case <-t.stop:
	default:
		close(t.stop)
	}
	<-t.done
}

// readClaude reads what was appended to the session file and adds the
// complete turns to the tree; final takes the last turn too. It reports
// whether the file grew.
func (t *termTail) readClaude(final bool) bool {
	if t.path == "" {
		// A new conversation's file appears with its first prompt.
		if t.path = t.findHistory(); t.path == "" {
			return false
		}
		t.offset = 0
	}
	fi, err := os.Stat(t.path)
	if err != nil {
		return false
	}
	grew := fi.Size() > t.offset
	if fi.Size() < t.offset {
		t.offset, t.partial = 0, nil // rewritten
	}
	if grew {
		f, err := os.Open(t.path)
		if err != nil {
			return false
		}
		buf := make([]byte, fi.Size()-t.offset)
		n, err := f.ReadAt(buf, t.offset)
		f.Close()
		if err != nil && err != io.EOF {
			return false
		}
		t.offset += int64(n)
		data := append(t.partial, buf[:n]...)
		end := bytes.LastIndexByte(data, '\n')
		if end < 0 {
			t.partial = data
			data = nil
		} else {
			t.partial = append([]byte(nil), data[end+1:]...)
			data = data[:end]
		}
		for _, line := range bytes.Split(data, []byte("\n")) {
			t.reader.Line(line)
		}
	}
	t.add(t.reader.Take(final))
	return grew
}

// readCodex adds the messages the rollout file got during terminal mode.
func (t *termTail) readCodex() {
	if t.path == "" {
		t.path = t.findHistory()
	}
	if t.path == "" {
		return
	}
	cs, err := convimport.ReadFile(t.path, convimport.Codex)
	if err != nil {
		return
	}
	var add []store.Message
	for _, m := range cs[0].Messages {
		if !t.known[m.ID] {
			m.Parent = "" // onto the conversation's head
			add = append(add, m)
		}
	}
	t.add(add)
}

// add appends turns typed in the terminal to the session's tree, in one
// transaction, each onto the one before (the first onto the head). They
// get fresh ids: the deterministic ones belong to an import of the same
// history file as a conversation of its own.
func (t *termTail) add(msgs []store.Message) {
	if len(msgs) == 0 {
		return
	}
	for i := range msgs {
		msgs[i].ID, msgs[i].Parent = "", ""
		t.h.storeImages(&msgs[i])
	}
	t.h.hold.Lock()
	out, err := t.h.db.AppendMessages(t.session, msgs)
	t.h.hold.Unlock()
	if err != nil {
		t.h.log.Warn("terminal turns not recorded", "session", t.session, "err", err)
		return
	}
	row, _ := t.h.db.Session(t.session)
	t.h.teamEvent(row.Team, "terminal_turns", map[string]any{"session": t.session, "messages": len(out), "head": row.Head})
}
