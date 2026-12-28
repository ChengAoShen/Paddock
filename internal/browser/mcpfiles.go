package browser

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// mcpFilesDir is where Playwright MCP puts the files it names itself, in
// the folder the agent works in: a snapshot of the page and a console log
// at nearly every call, which the agent reads by path. (Kept there: a
// file outside the agent's folder is one more thing it asks the person
// to allow.)
const mcpFilesDir = ".playwright-mcp"

// mcpFilesKeep is how old a snapshot is before a later session takes it
// for one left by a session that was killed.
const mcpFilesKeep = 24 * time.Hour

// mcpFiles keeps that folder out of the person's project: git ignores it
// from the first call, and the snapshots and logs go when the session's
// tools end, the folder with them when nothing else is in it. A
// screenshot stays: it may be what the person asked for.
type mcpFiles struct {
	dir   string
	since time.Time
	used  bool
}

func newMCPFiles(cwd string) *mcpFiles {
	return &mcpFiles{dir: filepath.Join(cwd, mcpFilesDir), since: time.Now()}
}

// use is called before each tool call; the first makes the folder.
func (f *mcpFiles) use() {
	if f.used {
		return
	}
	f.used = true
	if os.MkdirAll(f.dir, 0o755) != nil {
		return // not writable: Playwright MCP uses the temp folder then
	}
	f.drop(func(at time.Time) bool { return time.Since(at) > mcpFilesKeep })
	ignore := filepath.Join(f.dir, ".gitignore")
	if _, err := os.Stat(ignore); os.IsNotExist(err) {
		_ = os.WriteFile(ignore, []byte("*\n"), 0o644)
	}
}

// done is called when the tools end.
func (f *mcpFiles) done() {
	if !f.used {
		return
	}
	// A second of room: a file system may keep whole seconds.
	f.drop(func(at time.Time) bool { return !at.Before(f.since.Add(-time.Second)) })
	left, err := os.ReadDir(f.dir)
	if err != nil {
		return
	}
	ignore := filepath.Join(f.dir, ".gitignore")
	if len(left) == 1 && left[0].Name() == ".gitignore" {
		if b, err := os.ReadFile(ignore); err == nil && string(b) == "*\n" {
			_ = os.Remove(ignore)
		}
	}
	_ = os.Remove(f.dir) // only when empty
}

// drop removes the snapshots and logs whose time old says so.
func (f *mcpFiles) drop(old func(time.Time) bool) {
	list, _ := os.ReadDir(f.dir)
	for _, e := range list {
		n := e.Name()
		if !strings.HasPrefix(n, "page-") && !strings.HasPrefix(n, "console-") || !strings.HasSuffix(n, ".yml") && !strings.HasSuffix(n, ".log") {
			continue
		}
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() && old(i.ModTime()) {
			_ = os.Remove(filepath.Join(f.dir, n))
		}
	}
}
