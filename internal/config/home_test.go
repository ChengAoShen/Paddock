package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Windows, iOS and Android keep the folder they had: nothing moves, not
// even with the old folder there and ~/.paddock free.
func TestOtherSystemsUnchanged(t *testing.T) {
	for _, goos := range []string{"windows", "ios", "android"} {
		dir := t.TempDir()
		old := filepath.Join(dir, ".config", "paddock")
		if err := os.MkdirAll(old, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(old, "paddock.db"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := (&mover{user: dir, goos: goos}).settle(); got != old || lexists(filepath.Join(dir, ".paddock")) {
			t.Fatalf("%s: %s", goos, got)
		}
		xdg := filepath.Join(dir, "xdg")
		if got := (&mover{user: dir, xdg: xdg, goos: goos}).settle(); got != filepath.Join(xdg, "paddock") {
			t.Fatalf("%s: %s", goos, got)
		}
		if !isDir(old) {
			t.Fatalf("%s: the folder moved", goos)
		}
	}
}
