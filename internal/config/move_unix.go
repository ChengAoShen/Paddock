//go:build unix

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	"paddock/internal/proc"
)

// lockDir holds dir's lock (flock on the folder itself) until the
// returned function is called.
func lockDir(dir string) func() {
	f, err := os.Open(dir)
	if err != nil {
		return func() {}
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX) != nil {
		f.Close()
		return func() {}
	}
	return func() {
		_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		f.Close()
	}
}

// liveUse says what of another Paddock process still uses dir, "" when
// nothing does: its Hub (hub.lock), a CLI service whose record in run/
// names a live Paddock process, a database another process has open (the
// locks SQLite holds on it), Paddock's browser on its profile.
func liveUse(dir string) string {
	if flocked(filepath.Join(dir, "hub.lock")) {
		return "its Hub runs: hub.lock is held"
	}
	if s := liveService(dir); s != "" {
		return s
	}
	if f := openDatabase(dir); f != "" {
		return f + " is open in another process"
	}
	if browserRuns(dir) {
		return "Paddock's browser runs on its profile"
	}
	return ""
}

func flocked(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.Is(err, unix.EWOULDBLOCK)
	}
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return false
}

// liveService: a record in run/ (selfupdate.RecordService) of a process
// that lives and is Paddock.
func liveService(dir string) string {
	es, _ := os.ReadDir(filepath.Join(dir, "run"))
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "run", e.Name()))
		if err != nil {
			continue
		}
		var s struct {
			Name string `json:"name"`
			PID  int    `json:"pid"`
		}
		if json.Unmarshal(b, &s) != nil || s.PID <= 0 || s.PID == os.Getpid() || !alive(s.PID) {
			continue
		}
		if strings.Contains(strings.ToLower(ps(s.PID, "comm=")), "paddock") {
			return fmt.Sprintf("its %s service runs (pid %d)", s.Name, s.PID)
		}
	}
	return ""
}

// openDatabase is a database file of dir (or a folder in it) that
// another process holds a lock on, "" when none: SQLite in WAL mode holds
// one on the -shm file for as long as a connection is open.
func openDatabase(dir string) string {
	var found string
	check := func(sub string) {
		es, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range es {
			n := e.Name()
			if found != "" || e.IsDir() || !(strings.HasSuffix(n, ".db") || strings.HasSuffix(n, "-shm") || strings.HasSuffix(n, "-wal")) {
				continue
			}
			if fcntlLocked(filepath.Join(dir, sub, n)) {
				found = filepath.Join(sub, n)
			}
		}
	}
	check("")
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.IsDir() && e.Name() != "browser" { // the browser's own databases: browserRuns
			check(e.Name())
		}
	}
	return found
}

// fcntlLocked: another process holds a POSIX lock on path (F_GETLK only
// asks; it takes nothing).
func fcntlLocked(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		if f, err = os.Open(path); err != nil {
			return false
		}
	}
	defer f.Close()
	lk := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	if unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lk) != nil {
		return false
	}
	return lk.Type != unix.F_UNLCK
}

// browserRuns: Chrome's SingletonLock in the profile names a live process
// started on that profile.
func browserRuns(dir string) bool {
	profile := filepath.Join(dir, "browser", "profile")
	t, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return false
	}
	i := strings.LastIndex(t, "-")
	pid, err := strconv.Atoi(t[i+1:])
	if err != nil || pid <= 0 || !alive(pid) {
		return false
	}
	return strings.Contains(ps(pid, "args="), profile)
}

func alive(pid int) bool {
	err := unix.Kill(pid, 0)
	return err == nil || errors.Is(err, unix.EPERM)
}

func ps(pid int, field string) string {
	out, _ := proc.Hide(exec.Command("ps", "-o", field, "-p", strconv.Itoa(pid))).Output()
	return strings.TrimSpace(string(out))
}
