package agentd

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// DirList is a folder of this machine and the folders in it, by name: what
// a device's folder picker shows to choose a project's path. Files are not
// listed.
type DirList struct {
	Path string   `json:"path"` // absolute
	Home string   `json:"home"` // the user's home: the picker's top
	Dirs []string `json:"dirs"` // sorted; hidden ones left out
}

// maxDirs caps one listing (a folder of a million entries stays usable).
const maxDirs = 2000

// ListDirs lists the folders in path (absolute, or relative to home; ""
// and "~" are home). Only home and the folders under it are listed, after
// links are followed: a path that leads out of it is refused.
func ListDirs(home, path string) (DirList, error) {
	if home == "" {
		return DirList{}, errors.New("no home folder")
	}
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		return DirList{}, err
	}
	p := strings.TrimSpace(path)
	switch {
	case p == "" || p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case !filepath.IsAbs(p):
		p = filepath.Join(home, p)
	}
	p = filepath.Clean(p)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return DirList{}, notFound(errors.New("no folder " + p))
	}
	if !underHome(root, real) {
		return DirList{}, &httpError{http.StatusForbidden, errors.New("only folders under the home folder can be listed")}
	}
	ents, err := os.ReadDir(real)
	if errors.Is(err, fs.ErrPermission) {
		return DirList{}, errDirHeld(p)
	}
	if err != nil {
		return DirList{}, badRequest(err)
	}
	out := DirList{Path: p, Home: home, Dirs: []string{}}
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			// A link to a folder under home is a folder; one out of it is
			// left out (listing it would be refused).
			t, err := filepath.EvalSymlinks(filepath.Join(real, name))
			if err != nil || !underHome(root, t) {
				continue
			}
			fi, err := os.Stat(t)
			isDir = err == nil && fi.IsDir()
		}
		if isDir {
			out.Dirs = append(out.Dirs, name)
		}
		if len(out.Dirs) >= maxDirs {
			break
		}
	}
	sort.Slice(out.Dirs, func(i, j int) bool { return strings.ToLower(out.Dirs[i]) < strings.ToLower(out.Dirs[j]) })
	return out, nil
}

// dirWait is how long a listing may take before the caller is told the
// machine has not allowed the folder. macOS holds the read of a protected
// folder (Downloads, Desktop, Documents, a removable disk) while it asks
// the person at that machine; from another device nobody sees the
// question, and the picker turned until its request timed out.
var dirWait = 3 * time.Second

var (
	dirMu      sync.Mutex
	dirPending = map[string]bool{} // listings still held by the system
)

// errDirHeld is the answer for a folder the system has not let be read.
func errDirHeld(path string) error {
	return &httpError{http.StatusForbidden, errors.New("this machine has not allowed Paddock to read " + path + ": answer the question on its screen, or allow it in System Settings › Privacy & Security › Files and Folders")}
}

// ListDirsSoon is ListDirs that answers within dirWait: a listing the
// system holds (or has refused) says so instead of leaving the caller
// waiting. The held read goes on by itself; while it does, asking for
// the same folder again answers at once.
func ListDirsSoon(home, path string) (DirList, error) {
	key := home + "\x00" + path
	dirMu.Lock()
	if dirPending[key] {
		dirMu.Unlock()
		return DirList{}, errDirHeld(path)
	}
	dirPending[key] = true
	dirMu.Unlock()
	type res struct {
		l   DirList
		err error
	}
	ch := make(chan res, 1)
	go func() {
		l, err := ListDirs(home, path)
		dirMu.Lock()
		delete(dirPending, key)
		dirMu.Unlock()
		ch <- res{l, err}
	}()
	t := time.NewTimer(dirWait)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.l, r.err
	case <-t.C:
		return DirList{}, errDirHeld(path)
	}
}

// underHome reports whether p is root or under it (both cleaned, links
// followed).
func underHome(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// dirRoutes: GET /v1/dirs?path= lists the folders in a folder under the
// user's home (ListDirs). Devices need full permission (remote.AgentdPolicy).
func (m *Manager) dirRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/dirs", func(w http.ResponseWriter, r *http.Request) {
		home, err := os.UserHomeDir()
		if err != nil {
			reply(w, nil, err)
			return
		}
		l, err := ListDirsSoon(home, r.URL.Query().Get("path"))
		reply(w, l, err)
	})
}
