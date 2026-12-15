package tempfiles

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ClaudePrefix begins the name of every folder the Claude bridge
// (internal/claudebridge) makes in the system's temporary folder: a run's
// (system prompt), a tap's, a warm-up's. Each carries the pid of the
// process that made it: paddock-claude-<pid>-…, paddock-claude-tap-<pid>-…,
// paddock-claude-warm-<pid>-….
const ClaudePrefix = "paddock-claude-"

// claudeAge is how old a leftover bridge folder must be before it is
// removed.
const claudeAge = 24 * time.Hour

// SweepClaude removes what earlier Claude bridges left in the temporary folder (a
// gateway killed while its runs were alive): the folders named as the
// bridge names them, of this user, more than a day old, whose process is
// gone. A link is never followed nor removed; it returns how many
// folders it removed.
func SweepClaude() int { return sweepClaude(os.TempDir(), time.Now()) }

func sweepClaude(dir string, now time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		rest, ok := strings.CutPrefix(name, ClaudePrefix)
		if !ok || rest == "" {
			continue
		}
		path := filepath.Join(dir, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || !ownedByMe(fi) || now.Sub(fi.ModTime()) < claudeAge {
			continue
		}
		if pid, ok := tempPid(rest); ok && (pid == os.Getpid() || alive(pid)) {
			continue
		}
		if os.RemoveAll(path) == nil {
			n++
		}
	}
	return n
}

// tempPid is the pid a folder's name (after ClaudePrefix) carries; a name
// of an older Paddock (paddock-claude-<random>) carries none.
func tempPid(rest string) (int, bool) {
	rest = strings.TrimPrefix(strings.TrimPrefix(rest, "tap-"), "warm-")
	p, tail, ok := strings.Cut(rest, "-")
	if !ok || tail == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(p)
	return pid, err == nil && pid > 0
}
