package tempfiles

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// SweepClaude removes this user's leftover folders a day old whose process is
// gone, of the bridge's names alone; never a link nor what it points at.
func TestSweepClaude(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	mk := func(name string, age time.Time) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(p, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "system.md"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, age, age); err != nil {
			t.Fatal(err)
		}
		return p
	}
	dead := deadPid(t)
	live := strconv.Itoa(os.Getppid())
	gone := []string{
		mk("paddock-claude-1003797446", old),        // an older Paddock's: no pid
		mk("paddock-claude-"+dead+"-123", old),      // its process is gone
		mk("paddock-claude-tap-"+dead+"-456", old),  // a tap's
		mk("paddock-claude-warm-"+dead+"-789", old), // a warm-up's
	}
	kept := []string{
		mk("paddock-claude-55555555", time.Now()),                 // too young
		mk("paddock-claude-"+live+"-1", old),                      // its process runs
		mk("paddock-claude-"+strconv.Itoa(os.Getpid())+"-2", old), // this process's
		mk("paddock-claudex-1", old),                              // not the bridge's name
		mk("other-1", old),
	}
	// a link named as the bridge names its folders, to a folder elsewhere
	target := filepath.Join(outside, "keep")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "precious"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "paddock-claude-"+dead+"-9")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(target, old, old)
	// a file of that name
	file := filepath.Join(dir, "paddock-claude-"+dead+"-10")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(file, old, old)

	if n := sweepClaude(dir, time.Now()); n != len(gone) {
		t.Errorf("removed %d, want %d", n, len(gone))
	}
	for _, p := range gone {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s left: %v", filepath.Base(p), err)
		}
	}
	for _, p := range append(kept, link, file, filepath.Join(target, "precious")) {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s removed: %v", p, err)
		}
	}
}

// deadPid is the pid of a process that has ended.
func deadPid(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a Unix process table")
	}
	for pid := 4000000; pid > 3000000; pid -= 7919 {
		if !alive(pid) {
			return strconv.Itoa(pid)
		}
	}
	t.Skip("no free pid found")
	return ""
}
