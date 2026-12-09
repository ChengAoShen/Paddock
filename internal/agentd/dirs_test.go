package agentd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The picker's listing: folders only, by name, hidden ones left out; home
// and below only, links followed before that is decided.
func TestListDirs(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{"Projects/app", "Projects/lib", "Projects/.cache", "Documents", outside} {
		if !filepath.IsAbs(d) {
			d = filepath.Join(home, d)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "Projects", "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(home, "Documents"), filepath.Join(home, "Projects", "docs"))
	_ = os.Symlink(outside, filepath.Join(home, "Projects", "away"))
	_ = os.Symlink(outside, filepath.Join(home, "escape"))

	for path, want := range map[string]string{
		"":                               "Documents Projects",
		"~":                              "Documents Projects",
		"~/Projects":                     "app docs lib",
		"Projects":                       "app docs lib",
		filepath.Join(home, "Projects"):  "app docs lib",
		"~/Projects/docs":                "",
		filepath.Join(home, "Projects/"): "app docs lib",
	} {
		l, err := ListDirs(home, path)
		if err != nil {
			t.Fatalf("ListDirs(%q): %v", path, err)
		}
		if got := strings.Join(l.Dirs, " "); got != want {
			t.Errorf("ListDirs(%q) = %q, want %q", path, got, want)
		}
		if l.Home != home || !filepath.IsAbs(l.Path) {
			t.Errorf("ListDirs(%q): home %q path %q", path, l.Home, l.Path)
		}
	}
	for _, path := range []string{base, "/", "..", "~/..", "~/escape", "~/Projects/away", outside} {
		_, err := ListDirs(home, path)
		var he *httpError
		if !errors.As(err, &he) || he.code != http.StatusForbidden {
			t.Errorf("ListDirs(%q): %v, want refused", path, err)
		}
	}
	if _, err := ListDirs(home, "~/nope"); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := ListDirs(home, "~/Projects/notes.txt"); err == nil {
		t.Errorf("a file is no folder to list")
	}
}

// A folder the system does not let be read answers at once with why (a
// picker on another device turned until its request timed out).
func TestListDirsRefused(t *testing.T) {
	home := t.TempDir()
	shut := filepath.Join(home, "Downloads")
	if err := os.Mkdir(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(shut, 0)
	defer os.Chmod(shut, 0o700)
	_, err := ListDirsSoon(home, "Downloads")
	var he *httpError
	if !errors.As(err, &he) || he.code != http.StatusForbidden || !strings.Contains(err.Error(), "has not allowed Paddock") {
		t.Fatalf("got %v", err)
	}
	if l, err := ListDirsSoon(home, ""); err != nil || len(l.Dirs) != 1 {
		t.Fatalf("home: %+v %v", l, err)
	}
}
