//go:build unix

package config

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Every test here works in a user home of its own (t.TempDir): none
// touches the real one.

const holdDBEnv = "PADDOCK_TEST_HOLD_DB"

func TestMain(m *testing.M) {
	if p := os.Getenv(holdDBEnv); p != "" {
		holdDB(p) // a child: another Paddock process with the database open
		return
	}
	os.Exit(m.Run())
}

// holdDB opens the database at p as Paddock does (WAL) and keeps it open
// until stdin closes.
func holdDB(p string) {
	db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)")
	if err != nil {
		panic(err)
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil {
		panic(err)
	}
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	db.Close()
}

type user struct {
	t        *testing.T
	dir      string
	old, new string
}

// newUser is a user home with a Paddock folder of before 0.0.8 in it:
// settings, a database in WAL mode, a conversation, two sign-ins, a link,
// the secretary's folder, and modes to keep.
func newUser(t *testing.T) *user {
	t.Helper()
	u := &user{t: t, dir: t.TempDir()}
	u.old = filepath.Join(u.dir, ".config", "paddock")
	u.new = filepath.Join(u.dir, ".paddock")
	u.write("gateway.json", `{"listen":"127.0.0.1:3535"}`, 0o600)
	u.write("sessions/s1/meta.json", `{"id":"s1","dir":"`+filepath.Join(u.old, "secretary")+`"}`, 0o644)
	u.write("sessions/s1/events.jsonl", "{}\n", 0o600)
	u.write("accounts/claude/20261209-160338/.claude.json", "{}", 0o600)
	u.write("accounts/codex/20261209-160430/auth.json", "{}", 0o600)
	u.write("secretary/NOTES.md", "# Notes\n", 0o644)
	u.write("attachments/abc.png", "png", 0o600)
	if err := os.Chmod(u.old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("profile-target", filepath.Join(u.old, "attachments", "link")); err != nil {
		t.Fatal(err)
	}
	db := u.openDB(filepath.Join(u.old, "paddock.db"))
	if _, err := db.Exec("CREATE TABLE t (v TEXT)"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if _, err := db.Exec("INSERT INTO t VALUES (?)", strings.Repeat("x", 200)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return u
}

func (u *user) write(rel, s string, mode os.FileMode) {
	u.t.Helper()
	p := filepath.Join(u.old, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		u.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		u.t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		u.t.Fatal(err)
	}
}

func (u *user) openDB(p string) *sql.DB {
	u.t.Helper()
	db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)")
	if err != nil {
		u.t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	return db
}

func (u *user) mover() *mover { return &mover{user: u.dir, goos: "darwin"} }

func (u *user) rows(dir string) int {
	u.t.Helper()
	db := u.openDB(filepath.Join(dir, "paddock.db"))
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil {
		u.t.Fatal(err)
	}
	return n
}

// moved checks the state after a finished move: the data in ~/.paddock,
// the old path a link to it, nothing left beside them.
func (u *user) moved() {
	u.t.Helper()
	fi, err := os.Lstat(u.old)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		u.t.Fatalf("the old path is not a link: %v %v", fi, err)
	}
	if t, _ := os.Readlink(u.old); t != u.new {
		u.t.Fatalf("the link leads to %q", t)
	}
	if fi, err := os.Lstat(u.new); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		u.t.Fatalf("the new folder: %v %v", fi, err)
	}
	for _, p := range []string{u.new + migrating, u.old + movedAway} {
		if lexists(p) {
			u.t.Fatalf("left behind: %s", p)
		}
	}
	for rel, mode := range map[string]os.FileMode{"gateway.json": 0o600, "sessions/s1/meta.json": 0o644, "secretary/NOTES.md": 0o644} {
		fi, err := os.Stat(filepath.Join(u.new, rel))
		if err != nil || fi.Mode().Perm() != mode {
			u.t.Fatalf("%s: %v %v", rel, fi, err)
		}
	}
	if t, err := os.Readlink(filepath.Join(u.new, "attachments", "link")); err != nil || t != "profile-target" {
		u.t.Fatalf("a link inside: %q %v", t, err)
	}
	if n := u.rows(u.new); n != 50 {
		u.t.Fatalf("rows: %d", n)
	}
	// an older Paddock, or a stored path, names the old folder: it is there
	if b, err := os.ReadFile(filepath.Join(u.old, "gateway.json")); err != nil || !strings.Contains(string(b), "3535") {
		u.t.Fatalf("through the old path: %q %v", b, err)
	}
	if n := u.rows(LegacyHome(u.dir)); n != 50 {
		u.t.Fatalf("rows through the old path: %d", n)
	}
}

func TestFirstStartUsesDotPaddock(t *testing.T) {
	dir := t.TempDir()
	m := &mover{user: dir, goos: "linux"}
	if got := m.settle(); got != filepath.Join(dir, ".paddock") {
		t.Fatal(got)
	}
	if fi, err := os.Stat(filepath.Join(dir, ".paddock")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", fi, err)
	}
	if lexists(filepath.Join(dir, ".config")) {
		t.Fatal("made ~/.config")
	}
}

func TestMoveByRename(t *testing.T) {
	u := newUser(t)
	m := u.mover()
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	if !strings.Contains(m.note, "moved the data from") {
		t.Fatal(m.note)
	}
	u.moved()
	rec := readMoved(u.new)
	if rec.From != u.old || len(rec.Accounts) != 2 {
		t.Fatalf("%+v", rec)
	}
	// the second start does nothing
	m = u.mover()
	if got := m.settle(); got != u.new || m.note != "" {
		t.Fatalf("second start: %s %q", got, m.note)
	}
	u.moved()
	// what is written through the old path is in the new folder
	if err := os.WriteFile(filepath.Join(u.old, "x.json"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !lexists(filepath.Join(u.new, "x.json")) {
		t.Fatal("written through the link, not found")
	}
}

// Across filesystems: copied, checked, the old folder retired; the
// database's WAL comes along (its rows are only there while it is open).
func TestMoveByCopy(t *testing.T) {
	u := newUser(t)
	db := u.openDB(filepath.Join(u.old, "paddock.db"))
	if _, err := db.Exec("PRAGMA wal_autocheckpoint=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO t VALUES ('only in the WAL')"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(u.old, "paddock.db-wal")); err != nil || fi.Size() == 0 {
		t.Fatalf("no WAL: %v %v", fi, err)
	}
	m := u.mover()
	m.copy = true
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	db.Close()
	if !strings.Contains(m.note, "copied") {
		t.Fatal(m.note)
	}
	if n := u.rows(u.new); n != 51 {
		t.Fatalf("rows: %d (the WAL was not carried)", n)
	}
	// the rest as after a rename (rows: 51 now)
	db = u.openDB(filepath.Join(u.new, "paddock.db"))
	if _, err := db.Exec("DELETE FROM t WHERE v = 'only in the WAL'"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	u.moved()
}

// A crash at each step of a move; the next start finishes it.
func TestInterruptedMoves(t *testing.T) {
	for _, c := range []struct {
		copy bool
		step string
	}{{false, "renamed"}, {true, "copied"}, {true, "renamed"}, {true, "away"}, {true, "linked"}} {
		t.Run(fmt.Sprintf("copy=%v/%s", c.copy, c.step), func(t *testing.T) {
			u := newUser(t)
			m := u.mover()
			m.copy = c.copy
			m.stop = func(s string) bool { return s == c.step }
			m.settle()
			switch c.step {
			case "copied":
				if !lexists(u.new+migrating) || lexists(u.new) || !isDir(u.old) {
					t.Fatal("not the state after the copy")
				}
			case "renamed":
				if !isDir(u.new) {
					t.Fatal("not renamed")
				}
			}
			m = u.mover()
			if got := m.settle(); got != u.new {
				t.Fatalf("next start: %s (%s)", got, m.note)
			}
			u.moved()
		})
	}
}

// A .migrating left by a crash, whatever is in it, is thrown away and the
// copy made again from the old folder.
func TestLeftoverMigratingDiscarded(t *testing.T) {
	u := newUser(t)
	if err := os.MkdirAll(filepath.Join(u.new+migrating, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(u.new+migrating, "paddock.db"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := u.mover()
	m.copy = true
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	u.moved()
}

// The Hub of another Paddock holds the old folder: this run keeps it, the
// next start after it stopped moves it.
func TestLiveHubKeepsOldFolder(t *testing.T) {
	u := newUser(t)
	f, err := os.OpenFile(filepath.Join(u.old, "hub.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	m := u.mover()
	if got := m.settle(); got != u.old || !strings.Contains(m.note, "hub.lock") {
		t.Fatalf("%s (%s)", got, m.note)
	}
	if !isDir(u.old) || lexists(u.new) {
		t.Fatal("moved under a live Hub")
	}
	f.Close() // the Hub stops
	m = u.mover()
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	u.moved()
}

// Another process has the database open (SQLite's locks): not moved.
func TestOpenDatabaseKeepsOldFolder(t *testing.T) {
	u := newUser(t)
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), holdDBEnv+"="+filepath.Join(u.old, "paddock.db"))
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if line, _ := bufio.NewReader(out).ReadString('\n'); line != "ready\n" {
		t.Fatalf("child: %q", line)
	}
	m := u.mover()
	m.copy = true // the dangerous case: a copy of a database in use
	if got := m.settle(); got != u.old || !strings.Contains(m.note, "is open") {
		t.Fatalf("%s (%s)", got, m.note)
	}
	in.Close()
	_ = cmd.Wait()
	m = u.mover()
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	u.moved()
}

// A service record whose process lives but is not Paddock (the number was
// taken again) does not hold the folder.
func TestStaleServiceRecordIgnored(t *testing.T) {
	u := newUser(t)
	u.write("run/gateway.json", `{"name":"gateway","pid":1}`, 0o600)
	if got := u.mover().settle(); got != u.new {
		t.Fatal(got)
	}
}

func TestBothFoldersExist(t *testing.T) {
	// ~/.paddock made by hand, no database: the old folder is used, neither touched
	u := newUser(t)
	if err := os.MkdirAll(filepath.Join(u.new, "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := u.mover()
	if got := m.settle(); got != u.old || !strings.Contains(m.note, "nothing was merged") {
		t.Fatalf("%s (%s)", got, m.note)
	}
	if !isDir(filepath.Join(u.new, "worktrees")) || !isDir(filepath.Join(u.old, "sessions")) {
		t.Fatal("touched")
	}
	// ~/.paddock with a database: it is used
	if err := os.WriteFile(filepath.Join(u.new, "paddock.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = u.mover()
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	if !isDir(filepath.Join(u.old, "sessions")) {
		t.Fatal("the old folder was touched")
	}
}

// XDG_CONFIG_HOME set and Paddock's data there: it stays there.
func TestXDGFolderStays(t *testing.T) {
	dir := t.TempDir()
	xdg := filepath.Join(dir, "xdg")
	if err := os.MkdirAll(filepath.Join(xdg, "paddock"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "paddock", "paddock.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m := &mover{user: dir, xdg: xdg, goos: "linux"}
	if got := m.settle(); got != filepath.Join(xdg, "paddock") || lexists(filepath.Join(dir, ".paddock")) {
		t.Fatal(got)
	}
	// set, but nothing of Paddock's there: ~/.paddock, the old folder moved
	u := newUser(t)
	m = &mover{user: u.dir, xdg: filepath.Join(u.dir, "empty-xdg"), goos: "linux"}
	if got := m.settle(); got != u.new {
		t.Fatal(got)
	}
	u.moved()
}

// Where no link can be made, MOVED.txt says where the data went, and the
// next start uses the new folder.
func TestNoLinkLeavesNote(t *testing.T) {
	old := symlink
	symlink = func(string, string) error { return errors.New("no links here") }
	defer func() { symlink = old }()
	u := newUser(t)
	if got := u.mover().settle(); got != u.new {
		t.Fatal(got)
	}
	b, err := os.ReadFile(filepath.Join(u.old, "MOVED.txt"))
	if err != nil || !strings.Contains(string(b), u.new) {
		t.Fatalf("%q %v", b, err)
	}
	if got := u.mover().settle(); got != u.new {
		t.Fatal(got)
	}
	if from, _ := MovedFrom(u.new); from != "" {
		t.Fatal("the old path does not lead to the new folder")
	}
}

// Sign-ins made before the move keep their path (the macOS keychain files
// a Claude Code sign-in under it); later ones are under the new folder.
func TestMovedAccounts(t *testing.T) {
	u := newUser(t)
	u.mover().settle()
	if got := MovedAccount(u.new, "claude", "20261209-160338"); got != filepath.Join(u.old, "accounts", "claude", "20261209-160338") {
		t.Fatal(got)
	}
	if got := MovedAccount(u.new, "claude", "20270101-000000"); got != filepath.Join(u.new, "accounts", "claude", "20270101-000000") {
		t.Fatal(got)
	}
	if !isDir(MovedAccount(u.new, "codex", "20261209-160430")) {
		t.Fatal("the old path of a sign-in does not lead to it")
	}
}

// Claude Code's conversations of the secretary's folder are found under
// the folder's new path.
func TestClaudeConversationsFollow(t *testing.T) {
	u := newUser(t)
	oldKey := claudeKey(filepath.Join(u.old, "secretary"))
	projects := filepath.Join(u.dir, ".claude", "projects")
	acct := filepath.Join(u.old, "accounts", "claude", "20261209-160338", "projects")
	for _, p := range []string{projects, acct} {
		if err := os.MkdirAll(filepath.Join(p, oldKey), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, oldKey, "c1.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	u.mover().settle()
	newKey := claudeKey(filepath.Join(u.new, "secretary"))
	for _, p := range []string{projects, filepath.Join(u.new, "accounts", "claude", "20261209-160338", "projects")} {
		if _, err := os.Stat(filepath.Join(p, newKey, "c1.jsonl")); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

// A git worktree inside the data folder, of a repository inside it and of
// one outside: git works in it through the new path and the old one.
func TestGitWorktreesAfterMove(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	u := newUser(t)
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
		}
		return string(out)
	}
	inside := filepath.Join(u.old, "repos", "r")
	outside := filepath.Join(u.dir, "code", "p")
	for _, r := range []string{inside, outside} {
		if err := os.MkdirAll(r, 0o755); err != nil {
			t.Fatal(err)
		}
		git(r, "init", "-q")
		if err := os.WriteFile(filepath.Join(r, "a.txt"), []byte("a"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(r, "add", "a.txt")
		git(r, "commit", "-q", "-m", "a")
	}
	git(inside, "worktree", "add", "-q", filepath.Join(u.old, "wt", "in"), "-b", "w1")
	git(outside, "worktree", "add", "-q", filepath.Join(u.old, "wt", "out"), "-b", "w2")

	m := u.mover()
	m.copy = true // the harder case: the old folder's inodes are gone
	if got := m.settle(); got != u.new {
		t.Fatalf("%s (%s)", got, m.note)
	}
	for _, top := range []string{u.new, u.old} {
		for _, w := range []string{"in", "out"} {
			if s := git(filepath.Join(top, "wt", w), "status", "--porcelain"); s != "" {
				t.Fatalf("%s/%s: %q", top, w, s)
			}
		}
		git(filepath.Join(top, "repos", "r"), "status")
	}
	for _, r := range []string{filepath.Join(u.new, "repos", "r"), outside} {
		if l := git(r, "worktree", "list", "--porcelain"); strings.Contains(l, "prunable") {
			t.Fatalf("%s: a worktree looks gone:\n%s", r, l)
		}
	}
}

// No test may settle the real user's home: config refuses it.
func TestRefusesRealHomeInTests(t *testing.T) {
	t.Setenv("PADDOCK_HOME", "")
	t.Setenv("HOME", "/nonexistent-user-home-for-a-test")
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "PADDOCK_HOME") {
			t.Fatalf("not refused: %v", r)
		}
	}()
	DefaultHome()
}

// DefaultHome settles once per process and says so in one line.
func TestDefaultHomeOnce(t *testing.T) {
	u := newUser(t)
	t.Setenv("PADDOCK_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", u.dir)
	if got := Home(); got != u.new {
		t.Fatal(got)
	}
	if !strings.Contains(HomeNote(), "moved the data") {
		t.Fatal(HomeNote())
	}
	if got := DefaultHome(); got != u.new {
		t.Fatal(got)
	}
	u.moved()
	if !IsDefaultHome(u.old) || !IsDefaultHome(u.new) || IsDefaultHome(t.TempDir()) {
		t.Fatal("IsDefaultHome")
	}
}

// PeekHome names the home as it is and moves nothing: the old folder
// while the move is not done, ~/.paddock (not created) on a first start.
func TestPeekHomeMovesNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no move on Windows")
	}
	u := newUser(t)
	t.Setenv("PADDOCK_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", u.dir)
	if got := PeekHome(); got != u.old {
		t.Fatalf("before the move: %s, want %s", got, u.old)
	}
	if lexists(u.new) || !isDir(u.old) {
		t.Fatal("PeekHome moved the folder")
	}
	empty := t.TempDir()
	t.Setenv("HOME", empty)
	if got := PeekHome(); got != filepath.Join(empty, ".paddock") || lexists(got) {
		t.Fatalf("first start: %s (exists %v)", got, lexists(got))
	}
	t.Setenv("PADDOCK_HOME", "/somewhere")
	if PeekHome() != "/somewhere" {
		t.Fatal("PADDOCK_HOME")
	}
}
