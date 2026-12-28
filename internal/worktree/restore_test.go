package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A restore writes only the files that differ (the others keep their
// times), however many there are, and takes away those made since.
func TestRestoreWritesWhatDiffers(t *testing.T) {
	dir := newRepo(t)
	at := func(name string) string { return filepath.Join(dir, name) }
	many := func(text string) {
		for i := range 450 {
			write(t, at(fmt.Sprintf("many %d.txt", i)), text)
		}
	}
	write(t, at("same.txt"), "same\n")
	write(t, at("run.sh"), "#!/bin/sh\n")
	many("before\n")
	cp, _, err := Snapshot(dir, "s", "before")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(at("same.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	many("after\n")
	write(t, at("new.txt"), "new\n")
	if err := os.Remove(at("run.sh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(at("many 0.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(dir, "s", cp.N); err != nil {
		t.Fatal(err)
	}
	for i := range 450 {
		if got := read(t, at(fmt.Sprintf("many %d.txt", i))); got != "before\n" {
			t.Fatalf("file %d is %q", i, got)
		}
	}
	if fi, _ := os.Stat(at("many 0.txt")); fi.Mode()&0o111 != 0 {
		t.Error("still executable")
	}
	if fi, err := os.Stat(at("same.txt")); err != nil || !fi.ModTime().Equal(old) {
		t.Error("a file that did not differ was written")
	}
	if _, err := os.Stat(at("new.txt")); err == nil {
		t.Error("new.txt stayed")
	}
	if read(t, at("run.sh")) == "" {
		t.Error("run.sh is not back")
	}
}
