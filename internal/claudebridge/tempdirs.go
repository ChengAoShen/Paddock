package claudebridge

import (
	"os"
	"strconv"
	"time"

	"paddock/internal/tempfiles"
)

// tempPrefix begins the name of every folder the bridge makes in the
// system's temporary folder (tempfiles.ClaudePrefix, which sweeps them).
const tempPrefix = tempfiles.ClaudePrefix

// tempDir makes a folder of the bridge's own, kind "" (a run), "tap-" or
// "warm-".
func tempDir(kind string) (string, error) {
	return os.MkdirTemp("", tempPrefix+kind+strconv.Itoa(os.Getpid())+"-")
}

// Close ends the bridge's runs and removes their folders: a gateway that
// stops leaves none behind. Its idle runs are suspended first, and every
// suspension is kept for the next start (persist.go).
func (b *Bridge) Close() {
	b.dropQuestions()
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
		// the run's own goroutine takes it off the list too, a moment later
		b.mu.Lock()
		delete(b.runs, r)
		delete(b.byToken, r.token)
		b.mu.Unlock()
	}
	if !kept {
		b.dropSuspended()
	}
	b.dropAllEnded()
}
