package agentd

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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
	Home string   `json:"home"` // the user's home
	Dirs []string `json:"dirs"` // sorted; hidden ones left out
	// Up is the folder above Path when it can be listed too; "" at the
	// top of a place (home, a disk, a project outside both).
	Up string `json:"up,omitempty"`
	// Places are where the picker can start: home, the mounted disks and
	// the recent projects' folders.
	Places []Place `json:"places,omitempty"`
}

// Place is one of a picker's starting folders.
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"` // "home", "volume" or "recent"
}

// Roots are the folders a listing may be in (and below): the user's home,
// the mounted disks and the recent projects' folders. Nothing else is
// listed (the system's folders, other users' homes); a typed path is
// still taken as a project's folder.
type Roots struct {
	Home    string
	Volumes []string
	Recent  []string
}

// maxDirs caps one listing (a folder of a million entries stays usable).
const maxDirs = 2000

// maxRecent is how many recent projects a picker offers.
const maxRecent = 6

// ListDirsIn lists the folders in path (absolute, or relative to home; ""
// and "~" are home). Only the roots and the folders under them are
// listed, after links are followed, and never a protected folder (the
// keys and sign-ins under home): a path that leads elsewhere is refused.
func ListDirsIn(r Roots, path string) (DirList, error) {
	home := r.Home
	if home == "" {
		return DirList{}, errors.New("no home folder")
	}
	roots := r.real()
	if len(roots) == 0 {
		return DirList{}, errors.New("no home folder")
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
	if !r.allowed(roots, real) {
		return DirList{}, &httpError{http.StatusForbidden, errors.New(p + " is not offered: the picker shows your home, mounted disks and recent projects (type a path to use another folder)")}
	}
	ents, err := os.ReadDir(real)
	if errors.Is(err, fs.ErrPermission) {
		return DirList{}, errDirHeld(p)
	}
	if err != nil {
		return DirList{}, badRequest(err)
	}
	out := DirList{Path: p, Home: home, Dirs: []string{}, Places: r.places()}
	if !isRoot(roots, real) {
		if up := filepath.Dir(p); up != p {
			if ru, err := filepath.EvalSymlinks(up); err == nil && r.allowed(roots, ru) {
				out.Up = up
			}
		}
	}
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			// A link to a folder that can be listed is a folder; one
			// elsewhere is left out (listing it would be refused).
			t, err := filepath.EvalSymlinks(filepath.Join(real, name))
			if err != nil || !r.allowed(roots, t) {
				continue
			}
			fi, err := os.Stat(t)
			isDir = err == nil && fi.IsDir()
		} else if isDir && r.protected(filepath.Join(real, name)) {
			continue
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

// real is the roots with links followed (ones that are gone left out).
func (r Roots) real() []string {
	var out []string
	for _, d := range append(append([]string{r.Home}, r.Volumes...), r.Recent...) {
		if d == "" {
			continue
		}
		if rd, err := filepath.EvalSymlinks(d); err == nil {
			out = append(out, rd)
		}
	}
	return out
}

// allowed reports whether a folder (links followed) is a root or under one,
// and not protected.
func (r Roots) allowed(roots []string, real string) bool {
	if r.protected(real) {
		return false
	}
	for _, root := range roots {
		if inside(root, real) {
			return true
		}
	}
	return false
}

func isRoot(roots []string, real string) bool {
	for _, root := range roots {
		if root == real {
			return true
		}
	}
	return false
}

// protected reports whether a folder (links followed) is one the picker
// never shows: Paddock's own data and the sign-ins and keys under home.
func (r Roots) protected(real string) bool {
	home, err := filepath.EvalSymlinks(r.Home)
	if err != nil {
		home = r.Home
	}
	for _, d := range protectedDirs {
		if inside(filepath.Join(home, d), real) {
			return true
		}
	}
	return false
}

// protectedDirs are home's folders the picker never lists or enters.
var protectedDirs = []string{
	".config/paddock", ".paddock", ".codex", ".claude", ".ssh", ".gnupg", ".aws", ".kube", ".docker",
	"Library", // macOS: the keychains, other apps' data
}

// places are the picker's starting folders.
func (r Roots) places() []Place {
	out := []Place{{Name: "Home", Path: r.Home, Kind: "home"}}
	for _, v := range r.Volumes {
		out = append(out, Place{Name: filepath.Base(v), Path: v, Kind: "volume"})
	}
	for _, d := range r.Recent {
		out = append(out, Place{Name: filepath.Base(d), Path: d, Kind: "recent"})
	}
	return out
}

// systemVolumes are macOS's own volumes it may mount under /Volumes.
var systemVolumes = map[string]bool{"Recovery": true, "Preboot": true, "VM": true, "Update": true, "xarts": true, "iSCPreboot": true, "Hardware": true}

// volumeDirs lists the mounted disks (a test replaces it).
var volumeDirs = mountedVolumes

// mountedVolumes are the disks mounted besides the system's: /Volumes on
// macOS (the start-up disk's link to / left out), /media/<user>,
// /run/media/<user> and /mnt on Linux.
func mountedVolumes() []string {
	var parents []string
	switch runtime.GOOS {
	case "darwin":
		parents = []string{"/Volumes"}
	case "linux":
		u := os.Getenv("USER")
		if u != "" {
			parents = append(parents, "/media/"+u, "/run/media/"+u)
		}
		parents = append(parents, "/mnt")
	default:
		return nil
	}
	var out []string
	for _, parent := range parents {
		ents, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range ents {
			name := e.Name()
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "com.apple.") || systemVolumes[name] {
				continue
			}
			p := filepath.Join(parent, name)
			rp, err := filepath.EvalSymlinks(p)
			if err != nil || rp == "/" {
				continue // the start-up disk, already shown as home
			}
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				out = append(out, p)
			}
		}
	}
	return out
}

// dirWait is how long a listing may take before the caller is told the
// machine has not allowed the folder. macOS holds the read of a protected
// folder (Downloads, Desktop, Documents, a removable disk) while it asks
// the person at that machine; from another device nobody sees the
// question, and the picker turned until its request timed out.
var dirWait = 3 * time.Second

var (
	dirMu      sync.Mutex
	dirPending = map[string]bool{} // reads still held by the system
)

// errDirHeld is the answer for a folder the system has not let be read.
func errDirHeld(path string) error {
	return &httpError{http.StatusForbidden, errors.New("this machine has not allowed Paddock to read " + path + ": answer the question on its screen, or allow it in System Settings › Privacy & Security › Files and Folders")}
}

// soon runs read and answers within dirWait: a read the system holds
// (or has refused) says so instead of leaving the caller waiting. The
// held read goes on by itself; while it does, asking for the same key
// again answers at once.
func soon[T any](key, path string, read func() (T, error)) (T, error) {
	var zero T
	dirMu.Lock()
	if dirPending[key] {
		dirMu.Unlock()
		return zero, errDirHeld(path)
	}
	dirPending[key] = true
	dirMu.Unlock()
	type res struct {
		v   T
		err error
	}
	ch := make(chan res, 1)
	go func() {
		v, err := read()
		dirMu.Lock()
		delete(dirPending, key)
		dirMu.Unlock()
		ch <- res{v, err}
	}()
	t := time.NewTimer(dirWait)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-t.C:
		return zero, errDirHeld(path)
	}
}

// ListDirsInSoon is ListDirsIn that answers within dirWait (soon).
func ListDirsInSoon(r Roots, path string) (DirList, error) {
	return soon("list\x00"+r.Home+"\x00"+path, path, func() (DirList, error) { return ListDirsIn(r, path) })
}

// CheckDirSoon makes sure dir is a folder this machine lets Paddock read,
// within dirWait: the first thing done with a project's folder, so a
// folder macOS holds (Downloads, Desktop, Documents, a removable disk:
// it asks at that machine) or a disk that does not answer fails at once
// with why, instead of the git and file calls after it waiting for ever.
func CheckDirSoon(dir string) error {
	_, err := soon("check\x00"+dir, dir, func() (struct{}, error) {
		fi, err := os.Stat(dir)
		if errors.Is(err, fs.ErrPermission) {
			return struct{}{}, errDirHeld(dir)
		}
		if err != nil || !fi.IsDir() {
			return struct{}{}, badRequest(errors.New(dir + " is not a folder"))
		}
		f, err := os.Open(dir)
		if err == nil {
			_, err = f.Readdirnames(1)
			f.Close()
			if errors.Is(err, io.EOF) {
				err = nil
			}
		}
		if errors.Is(err, fs.ErrPermission) {
			return struct{}{}, errDirHeld(dir)
		}
		if err != nil {
			return struct{}{}, badRequest(err)
		}
		return struct{}{}, nil
	})
	return err
}

// inside reports whether p is root or under it (both cleaned, links
// followed).
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// Roots are this machine's picker roots: home, the mounted disks and the
// folders of the projects its sessions worked in most recently.
func (m *Manager) Roots() (Roots, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Roots{}, err
	}
	r := Roots{Home: home, Volumes: volumeDirs()}
	all, _ := m.store.Index()
	sort.SliceStable(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
	seen := map[string]bool{}
	hidden := map[string]bool{}
	if f := m.hidden.Load(); f != nil {
		hidden = (*f)()
	}
	for _, meta := range all {
		if meta.Node != "" && !IsLocalNode(meta.Node) || hidden[meta.ID] {
			continue // archived and deleted conversations bring no project back
		}
		d := firstOf(meta.Checkout, meta.Repo, meta.Dir)
		if d == "" || !filepath.IsAbs(d) || seen[d] || strings.Contains(d, string(filepath.Separator)+".paddock"+string(filepath.Separator)) {
			continue
		}
		seen[d] = true
		if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
			continue // deleted from the disk
		}
		r.Recent = append(r.Recent, d)
		if len(r.Recent) >= maxRecent {
			break
		}
	}
	return r, nil
}

// SetHidden gives the sessions that are off the lists (archived or
// deleted conversations, which the Hub's records know): the picker's
// recent projects leave them out.
func (m *Manager) SetHidden(f func() map[string]bool) { m.hidden.Store(&f) }

// markGone sets DirGone on this machine's sessions whose project folder
// is no longer there, looking at each folder once.
func markGone(list []Meta) {
	gone := map[string]bool{}
	for i, x := range list {
		if x.Node != "" && !IsLocalNode(x.Node) {
			continue
		}
		d := firstOf(x.Repo, x.Dir)
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		g, ok := gone[d]
		if !ok {
			_, err := os.Stat(d)
			g = errors.Is(err, fs.ErrNotExist)
			gone[d] = g
		}
		list[i].DirGone = g
	}
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// ListFolders is the picker's listing of this machine (ListDirsInSoon on
// Roots).
func (m *Manager) ListFolders(path string) (DirList, error) {
	r, err := m.Roots()
	if err != nil {
		return DirList{}, err
	}
	return ListDirsInSoon(r, path)
}

// dirRoutes: GET /v1/dirs?path= lists the folders in a folder of this
// machine's picker roots (ListFolders). Devices need full permission
// (remote.AgentdPolicy).
func (m *Manager) dirRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/dirs", func(w http.ResponseWriter, r *http.Request) {
		l, err := m.ListFolders(r.URL.Query().Get("path"))
		reply(w, l, err)
	})
}
