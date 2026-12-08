package agentd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
		l, err := ListDirs(home, r.URL.Query().Get("path"))
		reply(w, l, err)
	})
}
