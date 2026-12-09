package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The move of 0.0.8: ~/.config/paddock becomes ~/.paddock, once, at the
// first start of any Paddock program (the app, the CLI's services, a
// joined machine's node), safe against an interruption at any step:
//
//  1. A folder another Paddock process still uses (its Hub's hub.lock,
//     a service's record in run/, an open database, its browser) is not
//     moved: this run uses it where it is; the next clean start moves it.
//  2. moved.json is written into the old folder (it moves with it).
//  3. The folder is renamed (one filesystem: atomic). Across filesystems
//     it is copied to ~/.paddock.migrating, synced, checked (the same
//     files and sizes, each database's integrity) and renamed into place;
//     the old folder is then renamed aside and removed. A .migrating
//     left by a crash is thrown away and the copy starts again from the
//     intact old folder.
//  4. ~/.config/paddock becomes a link to ~/.paddock, so an older
//     Paddock, a script or a stored path that names the old folder still
//     finds the data (when no link can be made, a MOVED.txt there says
//     where it went).
//
// A later start finishes what an interrupted one began (moved.json tells
// its folders apart). When both folders exist for another reason, nothing
// is merged or deleted: the one with the database is used.

// mover settles the home of one user.
type mover struct {
	user, xdg, goos string
	copy            bool                   // tests: copy, as across filesystems
	stop            func(step string) bool // tests: end at step, as if killed there
	note            string                 // what it did, in one line
}

const (
	migrating = ".migrating"  // the copy being made, beside the new folder
	movedAway = ".moved-away" // the old folder once copied, before it goes
)

var symlink = os.Symlink // tests: a filesystem without links

func (m *mover) stopAt(step string) bool { return m.stop != nil && m.stop(step) }

func (m *mover) settle() string {
	switch m.goos {
	case "windows", "ios", "android":
		if m.xdg != "" {
			return filepath.Join(m.xdg, "paddock")
		}
		return LegacyHome(m.user)
	}
	to := filepath.Join(m.user, ".paddock")
	if m.xdg != "" {
		// XDG_CONFIG_HOME set and Paddock's data kept there: it stays.
		if x := filepath.Join(m.xdg, "paddock"); !lexists(to) && hasEntries(x) {
			return x
		}
	}
	return m.move(LegacyHome(m.user), to)
}

func (m *mover) move(from, to string) string {
	fi, ferr := os.Lstat(from)
	_, terr := os.Lstat(to)
	oldDir := ferr == nil && isDir(from)
	switch {
	case terr == nil && ferr != nil:
		m.relink(from, to)
		return to
	case terr == nil && fi.Mode()&os.ModeSymlink != 0:
		m.tidy(from, to)
		return to
	case terr == nil && oldDir:
		return m.both(from, to)
	case terr == nil:
		return to
	case !oldDir: // a first start
		_ = os.RemoveAll(to + migrating)
		_ = os.MkdirAll(to, 0o700)
		return to
	}
	return m.migrate(from, to)
}

// both: the two folders exist as folders.
func (m *mover) both(from, to string) string {
	if mt := readMoved(to); mt.ID != "" && mt.ID == readMoved(from).ID {
		m.retire(from, to) // a copy that was interrupted before the old folder went
		return to
	}
	switch {
	case hasDB(to):
		m.note = fmt.Sprintf("Paddock: both %s and %s exist; using %s (it holds the database); nothing was merged or deleted", from, to, to)
		return to
	case hasDB(from):
		m.note = fmt.Sprintf("Paddock: both %s and %s exist; using %s (it holds the database, %s has none); nothing was merged or deleted", from, to, from, to)
		return from
	}
	m.note = fmt.Sprintf("Paddock: both %s and %s exist, neither with a database; using %s; nothing was merged or deleted", from, to, to)
	return to
}

// relink: to exists and from does not; when to was moved from there, the
// link goes back (a start that ended between the move and the link).
func (m *mover) relink(from, to string) {
	if readMoved(to).From == from {
		m.link(from, to)
	}
	m.tidy(from, to)
}

// tidy removes the old folder a copy left aside.
func (m *mover) tidy(from, to string) {
	away := from + movedAway
	if id := readMoved(to).ID; id != "" && isDir(away) && readMoved(away).ID == id {
		_ = os.RemoveAll(away)
	}
}

func (m *mover) migrate(from, to string) string {
	unlock := lockDir(from) // another Paddock starting at the same moment waits here
	defer unlock()
	if lexists(to) { // it moved the folder meanwhile
		return m.move(from, to)
	}
	if why := liveUse(from); why != "" {
		m.note = fmt.Sprintf("Paddock: the data stays in %s for this run (%s); it moves to %s at the next start", from, why, to)
		return from
	}
	_ = os.RemoveAll(to + migrating)
	rec := moved{From: from, To: to, ID: newID(), At: time.Now().UTC().Format(time.RFC3339), Accounts: accountDirs(from)}
	if err := writeMoved(from, rec); err != nil {
		m.note = fmt.Sprintf("Paddock: the data stays in %s (%v)", from, err)
		return from
	}
	if !m.copy {
		err := os.Rename(from, to)
		if err == nil {
			syncDir(filepath.Dir(to))
			syncDir(filepath.Dir(from))
			if m.stopAt("renamed") {
				return to
			}
			m.link(from, to)
			m.note = fmt.Sprintf("Paddock: moved the data from %s to %s", from, to)
			return to
		}
		if !errors.Is(err, syscall.EXDEV) {
			m.note = fmt.Sprintf("Paddock: the data stays in %s (moving it: %v)", from, err)
			return from
		}
	}
	return m.copyOver(from, to)
}

// copyOver moves from to to on another filesystem.
func (m *mover) copyOver(from, to string) string {
	tmp := to + migrating
	err := copyTree(from, tmp)
	if err == nil {
		err = sameTree(from, tmp)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		m.note = fmt.Sprintf("Paddock: the data stays in %s (copying it to %s: %v)", from, to, err)
		return from
	}
	if m.stopAt("copied") {
		return from
	}
	if err := os.Rename(tmp, to); err != nil {
		_ = os.RemoveAll(tmp)
		m.note = fmt.Sprintf("Paddock: the data stays in %s (%v)", from, err)
		return from
	}
	syncDir(filepath.Dir(to))
	if m.stopAt("renamed") {
		return to
	}
	m.retire(from, to)
	m.note = fmt.Sprintf("Paddock: copied the data from %s to %s (another filesystem)", from, to)
	return to
}

// retire puts the copied old folder aside, links its path to the new
// one and removes it.
func (m *mover) retire(from, to string) {
	away := from + movedAway
	_ = os.RemoveAll(away)
	if err := os.Rename(from, away); err != nil {
		return // both stay; the next start tries again
	}
	syncDir(filepath.Dir(from))
	if m.stopAt("away") {
		return
	}
	m.link(from, to)
	if m.stopAt("linked") {
		return
	}
	_ = os.RemoveAll(away)
}

// link makes from a link to to, else a folder whose MOVED.txt says where
// the data went.
func (m *mover) link(from, to string) {
	_ = os.MkdirAll(filepath.Dir(from), 0o755)
	if err := symlink(to, from); err != nil {
		if os.MkdirAll(from, 0o700) == nil {
			_ = os.WriteFile(filepath.Join(from, "MOVED.txt"), []byte("Paddock's data moved to "+to+" (Paddock 0.0.8). Nothing here is used.\n"), 0o644)
		}
		return
	}
	syncDir(filepath.Dir(from))
	claudeLinks(m.user, from, to)
}

// claudeLinks keeps the Claude Code conversations of a folder inside the
// home (the secretary's) found under the new path: Claude Code files them
// by the real path of the folder it runs in, which the move changed. Each
// Claude Code home gets a link from the new name to the old one.
func claudeLinks(user, from, to string) {
	homes := []string{filepath.Join(user, ".claude")}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		homes = []string{d}
	}
	if es, err := os.ReadDir(filepath.Join(to, "accounts", "claude")); err == nil {
		for _, e := range es {
			homes = append(homes, filepath.Join(to, "accounts", "claude", e.Name()))
		}
	}
	names := []string{""}
	if es, err := os.ReadDir(to); err == nil {
		for _, e := range es {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	for _, h := range homes {
		projects := filepath.Join(h, "projects")
		for _, n := range names {
			oldKey, newKey := claudeKey(filepath.Join(from, n)), claudeKey(filepath.Join(to, n))
			if isDir(filepath.Join(projects, oldKey)) && !lexists(filepath.Join(projects, newKey)) {
				_ = os.Symlink(oldKey, filepath.Join(projects, newKey))
			}
		}
	}
}

// claudeKey is Claude Code's name for a folder's conversations
// (convimport.ClaudeProjectDir).
func claudeKey(dir string) string {
	var b strings.Builder
	for _, r := range dir {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func writeMoved(dir string, rec moved) error {
	b, _ := json.MarshalIndent(rec, "", "  ")
	p := filepath.Join(dir, movedFile)
	if err := os.WriteFile(p+".tmp", append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// accountDirs are the sign-in folders under dir/accounts, "<kind>/<name>".
func accountDirs(dir string) []string {
	var out []string
	kinds, _ := os.ReadDir(filepath.Join(dir, "accounts"))
	for _, k := range kinds {
		if !k.IsDir() {
			continue
		}
		es, _ := os.ReadDir(filepath.Join(dir, "accounts", k.Name()))
		for _, e := range es {
			if e.IsDir() {
				out = append(out, k.Name()+"/"+e.Name())
			}
		}
	}
	return out
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func lexists(p string) bool { _, err := os.Lstat(p); return err == nil }

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

func hasDB(dir string) bool { return lexists(filepath.Join(dir, "paddock.db")) }

// hasEntries: dir is a folder with something in it.
func hasEntries(dir string) bool {
	es, err := os.ReadDir(dir)
	return err == nil && len(es) > 0
}

func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		f.Close()
	}
}

// copyTree copies the folder from to to: folders, files (synced, with
// their modes and times) and links; sockets and pipes are left out.
func copyTree(from, to string) error {
	var dirs []string
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case fi.IsDir():
			if err := os.Mkdir(dst, 0o700); err != nil {
				return err
			}
			dirs = append(dirs, rel)
		case fi.Mode()&os.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(t, dst)
		case fi.Mode().IsRegular():
			return copyFile(p, dst, fi)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- { // modes last: a read-only folder is filled first
		fi, err := os.Stat(filepath.Join(from, dirs[i]))
		if err != nil {
			return err
		}
		d := filepath.Join(to, dirs[i])
		if err := os.Chmod(d, fi.Mode().Perm()); err != nil {
			return err
		}
		_ = os.Chtimes(d, fi.ModTime(), fi.ModTime())
		syncDir(d)
	}
	return nil
}

func copyFile(src, dst string, fi fs.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Chmod(dst, fi.Mode().Perm()) // as it was, whatever the umask
	return os.Chtimes(dst, fi.ModTime(), fi.ModTime())
}

// sameTree checks a copy: the same folders, files and sizes, links, and
// each of Paddock's databases whole (its WAL came along).
func sameTree(from, to string) error {
	a, err := listTree(from)
	if err != nil {
		return err
	}
	b, err := listTree(to)
	if err != nil {
		return err
	}
	if len(a) != len(b) {
		return fmt.Errorf("the copy has %d entries, the folder %d", len(b), len(a))
	}
	for k, v := range a {
		if b[k] != v {
			return fmt.Errorf("the copy of %s differs (%s, %s)", k, b[k], v)
		}
	}
	for k := range a {
		if strings.HasSuffix(k, ".db") && !strings.HasPrefix(k, "browser"+string(filepath.Separator)) {
			if err := integrity(filepath.Join(to, k)); err != nil {
				return fmt.Errorf("the copy of %s: %w", k, err)
			}
		}
	}
	return nil
}

func listTree(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case fi.IsDir():
			out[rel] = "folder"
		case fi.Mode()&os.ModeSymlink != 0:
			t, _ := os.Readlink(p)
			out[rel] = "link to " + t
		case fi.Mode().IsRegular():
			out[rel] = fmt.Sprintf("%d bytes", fi.Size())
		}
		return nil
	})
	return out, err
}

// Integrity checks a copied database; the package that opens Paddock's
// databases sets it (internal/store). This package stays free of the
// database driver: the app's browser build imports it and cannot build
// the driver. Unset (a build with no databases) nothing is checked.
var Integrity func(path string) error

func integrity(path string) error {
	if Integrity == nil {
		return nil
	}
	return Integrity(path)
}
