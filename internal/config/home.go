package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Paddock's home holds its databases, conversations, sign-ins, browser
// data and logs. PADDOCK_HOME names it (development, tests, a node's
// folder); else it is ~/.paddock on macOS and Linux, and on Windows, iOS
// and Android what it always was: $XDG_CONFIG_HOME/paddock, else
// ~/.config/paddock. Until 0.0.8 macOS and Linux used that too; the first
// start of 0.0.8 moves the folder (move.go).

// Home is Paddock's home.
func Home() string {
	if h := os.Getenv("PADDOCK_HOME"); h != "" {
		return h
	}
	return DefaultHome()
}

var settled struct {
	sync.Mutex
	dirs map[string]string // user's home + XDG_CONFIG_HOME -> the home settled on
	note string
}

// DefaultHome is the home when PADDOCK_HOME names none. The first call in
// a process settles it, moving the old folder when it has to; the answer
// stays for the process (a folder another Paddock still has open is kept
// until the next start).
func DefaultHome() string {
	user, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	key := user + "\x00" + xdg
	settled.Lock()
	defer settled.Unlock()
	if d, ok := settled.dirs[key]; ok {
		return d
	}
	refuseRealHomeInTests(user)
	m := &mover{user: user, xdg: xdg, goos: runtime.GOOS}
	d := m.settle()
	if settled.dirs == nil {
		settled.dirs = map[string]string{}
	}
	settled.dirs[key] = d
	if m.note != "" {
		settled.note = m.note
	}
	return d
}

// PeekHome is the home as it is now, for a command that only reads: it
// moves, creates and writes nothing. It is the folder Home would use,
// except that a move not done yet leaves the old folder in use (the next
// start of a service or the app moves it).
func PeekHome() string {
	if h := os.Getenv("PADDOCK_HOME"); h != "" {
		return h
	}
	user, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	settled.Lock()
	d, ok := settled.dirs[user+"\x00"+xdg]
	settled.Unlock()
	if ok {
		return d
	}
	switch runtime.GOOS {
	case "windows", "ios", "android":
		return (&mover{user: user, xdg: xdg, goos: runtime.GOOS}).settle() // no move there
	}
	to := filepath.Join(user, ".paddock")
	if xdg != "" {
		if x := filepath.Join(xdg, "paddock"); !lexists(to) && hasEntries(x) {
			return x
		}
	}
	from := LegacyHome(user)
	switch {
	case lexists(to) && isDir(from) && !lexists(filepath.Join(to, "paddock.db")) && hasDB(from):
		return from // both, and only the old one has the database (as both() picks)
	case lexists(to):
		return to
	case isDir(from):
		return from
	}
	return to
}

// HomeNote is what settling the home did, in one line, "" when it did
// nothing worth one: the app and the CLI's services log it once their log
// is open.
func HomeNote() string {
	settled.Lock()
	defer settled.Unlock()
	return settled.note
}

// IsDefaultHome says whether dir is the home this user has when
// PADDOCK_HOME names none, under any of its names (~/.paddock, the old
// folder or its link, $XDG_CONFIG_HOME/paddock). It only looks: it moves
// nothing, so a process with a home of its own may ask.
func IsDefaultHome(dir string) bool {
	user, _ := os.UserHomeDir()
	if user == "" || dir == "" {
		return false
	}
	names := []string{filepath.Join(user, ".paddock"), LegacyHome(user)}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		names = append(names, filepath.Join(x, "paddock"))
	}
	for _, n := range names {
		if filepath.Clean(dir) == n || samePath(dir, n) {
			return true
		}
	}
	return false
}

// LegacyHome is the home of Paddock before 0.0.8 (without
// XDG_CONFIG_HOME) under the user's home user.
func LegacyHome(user string) string { return filepath.Join(user, ".config", "paddock") }

// refuseRealHomeInTests stops a test binary that would settle the real
// user's home: it would use, and move, the folder an installed Paddock
// runs on. Tests set PADDOCK_HOME, or HOME to a temp folder.
func refuseRealHomeInTests(user string) {
	exe := filepath.Base(os.Args[0])
	if !strings.HasSuffix(exe, ".test") && !strings.HasSuffix(exe, ".test.exe") {
		return
	}
	if underTemp(user) {
		return
	}
	panic("config: a test resolved Paddock's home under " + user + ": set PADDOCK_HOME (or HOME) to a temp folder")
}

func underTemp(p string) bool {
	if p == "" {
		return false
	}
	for _, t := range []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"} {
		if within(p, t) {
			return true
		}
		if r, err := filepath.EvalSymlinks(t); err == nil && within(p, r) {
			return true
		}
	}
	return false
}

func within(p, dir string) bool {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// movedFile is the record of a move, kept in the home it moved.
const movedFile = "moved.json"

type moved struct {
	From string `json:"from"`
	To   string `json:"to"`
	ID   string `json:"id"` // tells this move's two folders apart from any other
	At   string `json:"at"`
	// Accounts are the sign-in folders under accounts/ at the move
	// ("claude/<name>"): they keep the path they were signed in under.
	Accounts []string `json:"accounts,omitempty"`
}

func readMoved(dir string) moved {
	var m moved
	if b, err := os.ReadFile(filepath.Join(dir, movedFile)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

var movedFrom sync.Map // home -> moved, as MovedFrom found it

// MovedFrom is the folder home was moved from while that path still
// leads to home (the link the move left), and the account folders it
// held then. Those keep the path they were signed in under: Claude Code
// files a sign-in in the macOS keychain under its folder's path, so the
// same folder under its new path would be signed out.
func MovedFrom(home string) (from string, accounts []string) {
	if v, ok := movedFrom.Load(home); ok {
		m := v.(moved)
		return m.From, m.Accounts
	}
	m := readMoved(home)
	if m.From == "" || !samePath(m.From, home) {
		m = moved{}
	}
	movedFrom.Store(home, m)
	return m.From, m.Accounts
}

// MovedAccount is the path of the sign-in folder accounts/<kind>/<name>
// of home: under the folder home moved from when it was signed in there.
func MovedAccount(home, kind, name string) string {
	if from, accts := MovedFrom(home); from != "" && slices.Contains(accts, kind+"/"+name) {
		return filepath.Join(from, "accounts", kind, name)
	}
	return filepath.Join(home, "accounts", kind, name)
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}
