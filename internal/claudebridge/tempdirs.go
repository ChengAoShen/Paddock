package claudebridge

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// tempPrefix begins the name of every folder the bridge makes in the
// system's temporary folder: a run's (system prompt), a tap's
// (tapPrefix), a warm-up's. Each carries the pid of the process that made
// it: paddock-claude-<pid>-…, paddock-claude-tap-<pid>-…,
// paddock-claude-warm-<pid>-….
const tempPrefix = "paddock-claude-"

// sweepAge is how old a leftover folder must be before Sweep removes it.
const sweepAge = 24 * time.Hour

// tempDir makes a folder of the bridge's own, kind "" (a run), "tap-" or
// "warm-".
func tempDir(kind string) (string, error) {
	return os.MkdirTemp("", tempPrefix+kind+strconv.Itoa(os.Getpid())+"-")
}

// Close ends the bridge's runs and removes their folders: a gateway that
// stops leaves none behind. Its idle runs are suspended first, and every
// suspension is kept for the next start (persist.go).
func (b *Bridge) Close() {
	kept := b.keepSuspended()
	b.mu.Lock()
	runs := make([]*run, 0, len(b.runs))
	for r := range b.runs {
		runs = append(runs, r)
	}
	b.mu.Unlock()
	for _, r := range runs {
		r.kill()
	}
	for _, r := range runs {
		select {
		case <-r.dead:
		case <-time.After(3 * time.Second):
		}
		_ = os.RemoveAll(r.tmp)
	}
	if !kept {
		b.dropSuspended()
	}
	b.dropAllEnded()
}

// Sweep removes what earlier bridges left in the temporary folder (a
// gateway killed while its runs were alive): the folders named as the
// bridge names them, of this user, more than a day old, whose process is
// gone. A link is never followed nor removed; it returns how many
// folders it removed.
func Sweep() int { return sweep(os.TempDir(), time.Now()) }

func sweep(dir string, now time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		rest, ok := strings.CutPrefix(name, tempPrefix)
		if !ok || rest == "" {
			continue
		}
		path := filepath.Join(dir, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || !ownedByMe(fi) || now.Sub(fi.ModTime()) < sweepAge {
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

// tempPid is the pid a folder's name (after tempPrefix) carries; a name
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
