package claudebridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/config"
)

// Suspended sessions outlive the bridge (magpie's keepShelf, loadShelf):
// Close suspends the runs kept idle and writes every suspension to a file
// in Paddock's home, leaving their transcripts on disk; the next bridge
// reads it as it serves its first turn, so a conversation goes on in its
// session after a restart rather than being told it all again. A
// suspension past SuspendKeep, or whose transcript is gone, is let go.

const suspendedFileVersion = 1

type suspendedFile struct {
	Version   int             `json:"version"`
	Suspended []suspendedJSON `json:"suspended"`
}

type suspendedJSON struct {
	SID       string    `json:"sid"`
	Projects  string    `json:"projects"`
	Dir       string    `json:"dir"`
	Model     string    `json:"model"`
	Effort    string    `json:"effort,omitempty"`
	Fast      bool      `json:"fast,omitempty"`
	ThinkOff  bool      `json:"think_off,omitempty"`
	SysHash   string    `json:"sys_hash"`
	ToolsHash string    `json:"tools_hash"`
	Web       string    `json:"web,omitempty"`
	Reply     string    `json:"reply"`
	At        time.Time `json:"at"`
	Print     bool      `json:"print,omitempty"`
}

// suspendedPath is the file suspensions are kept in across restarts.
func (b *Bridge) suspendedPath() string {
	dir := b.opt.StateDir
	if dir == "" {
		dir = filepath.Join(config.Home(), "claude-bridge")
	}
	return filepath.Join(dir, "suspended.json")
}

// keepSuspended suspends the runs kept idle and writes every suspension
// to the file; it says whether it did (Close). b.mu not held.
func (b *Bridge) keepSuspended() bool {
	var now []*suspended
	b.mu.Lock()
	for r := range b.runs {
		r.mu.Lock()
		if s := r.suspensionLocked(); s != nil {
			r.state = stDead
			r.stopTimer()
			now = append(now, s)
		}
		r.mu.Unlock()
	}
	b.mu.Unlock()
	for _, s := range now {
		b.addSuspended(s)
	}
	b.mu.Lock()
	f := suspendedFile{Version: suspendedFileVersion}
	for _, s := range b.suspended {
		f.Suspended = append(f.Suspended, suspendedJSON{SID: s.sid, Projects: s.projects, Dir: s.dir, Model: s.model, Effort: s.effort,
			Fast: s.fast, ThinkOff: s.thinkOff, SysHash: s.sysHash, ToolsHash: s.toolsHash, Web: s.web, Reply: s.reply, At: s.at, Print: s.print})
	}
	b.mu.Unlock()
	path := b.suspendedPath()
	data, _ := json.Marshal(f)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	b.opt.Log.Info("claude bridge: suspended sessions kept for the next start", "sessions", len(f.Suspended))
	return true
}

// loadSuspended takes up the suspensions an earlier bridge left, once:
// the file is removed as it is read, so no two bridges take one.
func (b *Bridge) loadSuspended() {
	b.loadOnce.Do(func() {
		path := b.suspendedPath()
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		_ = os.Remove(path)
		var f suspendedFile
		if json.Unmarshal(data, &f) != nil || f.Version != suspendedFileVersion {
			return
		}
		n := 0
		for _, j := range f.Suspended {
			s := &suspended{sid: j.SID, projects: j.Projects, dir: j.Dir, model: j.Model, effort: j.Effort, fast: j.Fast, thinkOff: j.ThinkOff,
				sysHash: j.SysHash, toolsHash: j.ToolsHash, web: j.Web, reply: j.Reply, at: j.At, print: j.Print}
			if s.sid == "" || s.projects == "" {
				continue
			}
			if time.Since(s.at) >= b.opt.SuspendKeep {
				s.drop()
				continue
			}
			b.addSuspended(s)
			n++
		}
		if n > 0 {
			b.opt.Log.Info("claude bridge: suspended sessions taken up from the last start", "sessions", n)
		}
	})
}
