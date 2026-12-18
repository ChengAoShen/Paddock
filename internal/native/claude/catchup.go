package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/claudetui"
	"paddock/internal/config"
)

// Catching up on a run that went on while Paddock was closed (as Orca's
// transcripts/ does). The driver keeps the uuid of the last line of the
// main conversation it handled in a small file per session. On
// session/load it reads the session's transcript backward to that row,
// and tells the assistant messages and tool results written after it, as
// the live run would have. Prompts are not told: Paddock keeps the
// prompts it sent itself. The read is bounded (catchUpBytes, catchUpRows);
// a row not found within them means no catch-up.
//
// agentd drops the updates a session/load sends (they are history it
// keeps already), so the rows are told after the load returns: before
// the session's next request, or after catchUpDelay.

const (
	catchUpBytes = 16 << 20
	catchUpRows  = 5000
	catchUpChunk = 64 << 10
	catchUpDelay = time.Second
)

// seenPath is the file that keeps session sid's last seen uuid, in
// Options.SeenDir; "" for a session with no ACP connection.
func (s *session) seenPath() string {
	if s.a.sink != nil || s.a.conn == nil {
		return ""
	}
	dir := s.a.opts.SeenDir
	if dir == "" {
		dir = filepath.Join(config.Home(), "claude-seen")
	}
	return filepath.Join(dir, s.id)
}

// account is the Claude config folder the session runs under ("" the
// default).
func account(env []string) string {
	dir := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "CLAUDE_CONFIG_DIR="); ok {
			dir = v
		}
	}
	return dir
}

// saw keeps uuid as the last line of the conversation handled.
func (s *session) saw(uuid string) {
	if uuid == "" {
		return
	}
	s.mu.Lock()
	if s.seen == uuid {
		s.mu.Unlock()
		return
	}
	s.seen = uuid
	path := s.seenFile
	s.mu.Unlock()
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(uuid), 0o600); err != nil && os.IsNotExist(err) {
		if os.MkdirAll(filepath.Dir(path), 0o700) == nil {
			_ = os.WriteFile(path, []byte(uuid), 0o600)
		}
	}
}

// prepareCatchUp reads, before a loaded session's child starts, the
// transcript rows written after the last one this driver saw.
func (s *session) prepareCatchUp() {
	path := s.seenPath()
	s.mu.Lock()
	s.seenFile = path
	s.mu.Unlock()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return
	}
	last := string(bytes.TrimSpace(b))
	s.mu.Lock()
	s.seen = last
	s.mu.Unlock()
	file := ""
	for _, home := range claudeHomes(s.env()) {
		if file = claudetui.Transcript(filepath.Join(home, "projects"), s.id); file != "" {
			break
		}
	}
	if file == "" {
		return
	}
	rows, ok := rowsAfter(file, last, catchUpBytes, catchUpRows)
	if !ok || len(rows) == 0 {
		return
	}
	s.catchUpMu.Lock()
	s.catchUp = rows
	s.catchUpMu.Unlock()
}

// claudeHomes are the Claude config folders a session's transcript may be
// in: its account's, then the default one.
func claudeHomes(env []string) []string {
	var out []string
	if dir := account(env); dir != "" {
		out = append(out, dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".claude"))
	}
	return out
}

// rowsAfter reads file backward and returns its complete lines after the
// row whose uuid is last, oldest first. False when that row is not within
// the last maxBytes, or more than maxRows lines come after it. A last line
// without its newline is still being written, and is left out.
func rowsAfter(file, last string, maxBytes int64, maxRows int) ([][]byte, bool) {
	f, err := os.Open(file)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false
	}
	end := fi.Size()
	var newest [][]byte // newest first
	var rest []byte     // the start of a line whose beginning is not read yet
	first := true
	for pos := end; ; {
		if end-pos >= maxBytes {
			return nil, false
		}
		n := min(int64(catchUpChunk), pos)
		pos -= n
		buf := make([]byte, n, int(n)+len(rest))
		if _, err := f.ReadAt(buf, pos); err != nil && err != io.EOF {
			return nil, false
		}
		buf = append(buf, rest...)
		lines := bytes.Split(buf, []byte("\n"))
		if first {
			// the part after the last newline: not complete
			lines = lines[:len(lines)-1]
			first = false
		}
		rest = nil
		if pos > 0 {
			rest, lines = lines[0], lines[1:]
		}
		for i := len(lines) - 1; i >= 0; i-- {
			l := bytes.TrimSpace(lines[i])
			if len(l) == 0 {
				continue
			}
			var r struct {
				UUID string `json:"uuid"`
			}
			if json.Unmarshal(l, &r) == nil && r.UUID == last {
				for a, b := 0, len(newest)-1; a < b; a, b = a+1, b-1 {
					newest[a], newest[b] = newest[b], newest[a]
				}
				return newest, true
			}
			if len(newest) >= maxRows {
				return nil, false
			}
			newest = append(newest, append([]byte(nil), l...))
		}
		if pos == 0 {
			return nil, false
		}
	}
}

// flushCatchUp tells the rows prepareCatchUp read, once: assistant
// messages and tool results of the main conversation, as updates. A tool
// call they start that has no result there ended with the run: it is
// told failed.
func (s *session) flushCatchUp() {
	s.catchUpMu.Lock()
	defer s.catchUpMu.Unlock()
	if s.catchUpDone {
		return
	}
	s.catchUpDone = true
	rows := s.catchUp
	s.catchUp = nil
	if len(rows) == 0 {
		return
	}
	var started []string
	last := ""
	for _, b := range rows {
		var r struct {
			Type        string          `json:"type"`
			UUID        string          `json:"uuid"`
			IsSidechain bool            `json:"isSidechain"`
			IsMeta      bool            `json:"isMeta"`
			Message     json.RawMessage `json:"message"`
		}
		if json.Unmarshal(b, &r) != nil || r.IsSidechain {
			continue
		}
		if r.UUID != "" && (r.Type == "user" || r.Type == "assistant") {
			last = r.UUID
		}
		if r.IsMeta {
			continue
		}
		switch r.Type {
		case "assistant":
			var m struct {
				Content []block `json:"content"`
			}
			_ = json.Unmarshal(r.Message, &m)
			for _, c := range m.Content {
				if c.Type == "tool_use" && c.ID != "" && c.Name != "TodoWrite" {
					started = append(started, c.ID)
				}
			}
			s.assistant("", r.Message)
		case "user":
			if !claudetui.IsPrompt(r.Message) {
				s.user("", r.Message)
			}
		}
	}
	for _, id := range started {
		s.mu.Lock()
		t := s.tools[id]
		open := t != nil && !t.done
		s.mu.Unlock()
		if open {
			s.toolUpdate(acp.UpdateToolCallUpdate, acp.ToolCall{ToolCallID: id, Status: acp.ToolFailed})
		}
	}
	s.saw(last)
}
