package claudebridge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Claude Code's own file locks, taken as it takes them (its bundled
// proper-lockfile: a directory made with mkdir, touched while held, taken
// over once stale), so Paddock never reads a sign-in mid-refresh. Ported
// from magpie's internal/claudelock and provider/claude_lock.go (MIT).

var (
	lockWait  = 20 * time.Second
	lockPoll  = 100 * time.Millisecond
	lockTouch = 2 * time.Second
)

// refreshStale is how long Claude Code's refresh locks may stand untouched.
const refreshStale = 60 * time.Second

// ErrLockHeld is a lock Claude Code held past the wait.
var ErrLockHeld = errors.New("Claude Code is refreshing its sign-in: try again in a moment")

// takeLock makes the lock directory path, waiting while another holds it.
func takeLock(path string, stale time.Duration) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		err := os.Mkdir(path, 0o755)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("take Claude Code's lock %s: %w", path, err)
		}
		if fi, serr := os.Stat(path); serr == nil && time.Since(fi.ModTime()) > stale {
			if os.Remove(path) == nil {
				continue
			}
		}
		if time.Now().After(deadline) {
			return nil, ErrLockHeld
		}
		time.Sleep(lockPoll)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(lockTouch)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				now := time.Now()
				_ = os.Chtimes(path, now, now)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		_ = os.Remove(path)
	}, nil
}

// refreshLocks takes the locks Claude Code refreshes its sign-in under for
// config directory dir: <dir>/.oauth_refresh.lock, then <dir>.lock.
func refreshLocks(dir string) (func(), error) {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return func() {}, nil
	}
	first, err := takeLock(filepath.Join(dir, ".oauth_refresh.lock"), refreshStale)
	if err != nil {
		return nil, err
	}
	resolved := dir
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		resolved = r
	}
	legacy, err := takeLock(resolved+".lock", refreshStale)
	if err != nil {
		first()
		return nil, err
	}
	return func() { legacy(); first() }, nil
}
