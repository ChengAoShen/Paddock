package agentd

import (
	"errors"
	"os"
	"path/filepath"
)

// The lock between the processes that write a session's log (agentd,
// `paddock run`: each with a Store of its own) and the seal that moves the
// log's tail into its archive (logarchive.go). A writer holds the shared
// lock of <session>/events.lock while it writes, and writes to the file
// that is events.jsonl at that moment (a writer that holds the log open
// from before a seal opens it again: eventLog.flushLocked). A seal takes
// the exclusive lock, without waiting, for the moment it renames the
// tail: no write is under way then, and every write after it goes to the
// new tail. So no line lands in a file a seal is taking away. The lock
// file is never renamed or removed while its session exists.

const logLockName = "events.lock"

// errLogBusy: another process writes the session's log right now.
var errLogBusy = errors.New("the session's log is being written")

// logLock is a held lock of a session's log.
type logLock struct{ f *os.File }

// lockLog takes the lock of the session log in dir: exclusive for a
// seal, shared for a writer; try does not wait (errLogBusy).
func lockLog(dir string, exclusive, try bool) (*logLock, error) {
	f, err := os.OpenFile(filepath.Join(dir, logLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f, exclusive, try); err != nil {
		f.Close()
		return nil, err
	}
	return &logLock{f}, nil
}

func (l *logLock) release() {
	if l == nil {
		return
	}
	unlockFile(l.f)
	l.f.Close()
}

// sameFile reports whether the open f is the file at path now.
func sameFile(f *os.File, path string) bool {
	a, err := f.Stat()
	if err != nil {
		return false
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}
