package agentd

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
		l, err := ListDirsIn(Roots{Home: home}, path)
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
		_, err := ListDirsIn(Roots{Home: home}, path)
		var he *httpError
		if !errors.As(err, &he) || he.code != http.StatusForbidden {
			t.Errorf("ListDirs(%q): %v, want refused", path, err)
		}
	}
	if _, err := ListDirsIn(Roots{Home: home}, "~/nope"); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := ListDirsIn(Roots{Home: home}, "~/Projects/notes.txt"); err == nil {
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
	_, err := ListDirsInSoon(Roots{Home: home}, "Downloads")
	var he *httpError
	if !errors.As(err, &he) || he.code != http.StatusForbidden || !strings.Contains(err.Error(), "has not allowed Paddock") {
		t.Fatalf("got %v", err)
	}
	if l, err := ListDirsInSoon(Roots{Home: home}, ""); err != nil || len(l.Dirs) != 1 {
		t.Fatalf("home: %+v %v", l, err)
	}
}

// The picker's roots: home, the mounted disks and recent projects; the
// sign-ins and keys under home are never listed or entered.
func TestListDirsInRoots(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	disk := filepath.Join(base, "Volumes", "Extend1")
	proj := filepath.Join(base, "opt", "work")
	other := filepath.Join(base, "Users", "someone")
	for _, d := range []string{
		filepath.Join(home, "code"), filepath.Join(home, ".claude", "x"), filepath.Join(home, ".codex"),
		filepath.Join(home, ".config", "paddock"), filepath.Join(home, "Library", "Keychains"), filepath.Join(home, ".ssh"),
		filepath.Join(disk, "Projects", "app"), filepath.Join(proj, "src"), other,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(filepath.Join(home, ".claude"), filepath.Join(home, "code", "claude-link"))
	r := Roots{Home: home, Volumes: []string{disk}, Recent: []string{proj}}

	l, err := ListDirsIn(r, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(l.Dirs, " "); got != "code" {
		t.Errorf("home lists %q, want only code (Library is protected)", got)
	}
	if l.Up != "" {
		t.Errorf("home has up %q", l.Up)
	}
	if len(l.Places) != 3 || l.Places[0].Kind != "home" || l.Places[1].Path != disk || l.Places[2].Kind != "recent" {
		t.Errorf("places %+v", l.Places)
	}
	if l, err := ListDirsIn(r, "~/code"); err != nil || len(l.Dirs) != 0 || l.Up != home {
		t.Errorf("~/code: %+v %v (the link to .claude is left out)", l, err)
	}
	if l, err := ListDirsIn(r, filepath.Join(disk, "Projects")); err != nil || strings.Join(l.Dirs, " ") != "app" || l.Up != disk {
		t.Errorf("disk: %+v %v", l, err)
	}
	if l, err := ListDirsIn(r, disk); err != nil || l.Up != "" {
		t.Errorf("a disk is a top: %+v %v", l, err)
	}
	if l, err := ListDirsIn(r, proj); err != nil || strings.Join(l.Dirs, " ") != "src" || l.Up != "" {
		t.Errorf("recent project: %+v %v", l, err)
	}
	for _, p := range []string{"~/.claude", "~/.claude/x", "~/.codex", "~/.config/paddock", "~/Library/Keychains", "~/.ssh", "~/code/claude-link", other, filepath.Dir(disk), "/"} {
		_, err := ListDirsIn(r, p)
		var he *httpError
		if !errors.As(err, &he) || he.code != http.StatusForbidden {
			t.Errorf("ListDirsIn(%q): %v, want refused", p, err)
		}
	}
}

// A project's folder is checked within dirWait: one the system holds
// answers with why instead of leaving the create (and the device that
// asked) waiting.
func TestCheckDirSoon(t *testing.T) {
	dir := t.TempDir()
	if err := CheckDirSoon(dir); err != nil {
		t.Fatalf("plain folder: %v", err)
	}
	if err := CheckDirSoon(filepath.Join(dir, "nope")); err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Fatalf("missing: %v", err)
	}
	shut := filepath.Join(dir, "Downloads")
	if err := os.Mkdir(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	os.Chmod(shut, 0)
	defer os.Chmod(shut, 0o700)
	if err := CheckDirSoon(shut); err == nil || !strings.Contains(err.Error(), "has not allowed Paddock") {
		t.Fatalf("refused: %v", err)
	}
	// A read that does not come back (the system asking at the machine).
	old := dirWait
	dirWait = 50 * time.Millisecond
	defer func() { dirWait = old }()
	block := make(chan struct{})
	defer close(block)
	start := time.Now()
	_, err := soon("held", "/Users/x/Downloads", func() (struct{}, error) { <-block; return struct{}{}, nil })
	if err == nil || !strings.Contains(err.Error(), "has not allowed Paddock to read /Users/x/Downloads") || time.Since(start) > 2*time.Second {
		t.Fatalf("held: %v after %v", err, time.Since(start))
	}
	if _, err := soon("held", "/Users/x/Downloads", func() (struct{}, error) { return struct{}{}, nil }); err == nil {
		t.Fatalf("asked again while held: answered as if read")
	}
}

// A session whose project folder is gone says so in the session list (and
// stores nothing of it); the picker's recent projects leave out a folder
// that is gone and the sessions the Hub has archived or deleted.
func TestGoneAndHiddenProjects(t *testing.T) {
	m := newManager(t)
	base := t.TempDir()
	keep, gone, archived := filepath.Join(base, "keep"), filepath.Join(base, "gone"), filepath.Join(base, "archived")
	for _, d := range []string{keep, archived} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for i, x := range []Meta{{ID: "aaaa01", Dir: keep}, {ID: "aaaa02", Dir: gone}, {ID: "aaaa03", Dir: archived}} {
		x.Agent, x.Status, x.Updated = "fake", StatusStopped, now.Add(time.Duration(i)*time.Second)
		if err := m.store.Save(x); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	var list []Meta
	json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	for _, x := range list {
		if x.DirGone != (x.ID == "aaaa02") {
			t.Errorf("%s (%s) dir_gone %v", x.ID, x.Dir, x.DirGone)
		}
	}
	if idx, _ := m.store.Index(); slices.ContainsFunc(idx, func(x Meta) bool { return x.DirGone }) {
		t.Error("dir_gone was stored")
	}
	recent := func() []string {
		r, err := m.Roots()
		if err != nil {
			t.Fatal(err)
		}
		return r.Recent
	}
	if got := recent(); !slices.Equal(got, []string{archived, keep}) {
		t.Errorf("recent %v (the gone folder is left out)", got)
	}
	m.SetHidden(func() map[string]bool { return map[string]bool{"aaaa03": true} })
	if got := recent(); !slices.Equal(got, []string{keep}) {
		t.Errorf("recent %v (the archived one is left out)", got)
	}
}
