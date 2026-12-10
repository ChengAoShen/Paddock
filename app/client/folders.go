package client

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
)

// ProjectFolders are sources that make a new project's folder on the
// Hub's machine (the Graph's "＋ New › New project"): an empty folder,
// git initialized when asked, or a clone of a repository. Only under home
// or a mounted disk, where nothing is yet (agentd mkdir.go). device ""
// is the Hub. Each returns the folder's absolute path.
type ProjectFolders interface {
	MakeFolder(ctx context.Context, device, path string, git bool) (string, error)
	CloneRepo(ctx context.Context, device, url, path string) (string, error)
}

var (
	_ ProjectFolders = (*Live)(nil)
	_ ProjectFolders = (*Mock)(nil)
)

func (l *Live) MakeFolder(ctx context.Context, device, path string, git bool) (string, error) {
	return l.makeFolder(ctx, device, map[string]any{"path": path, "git": git})
}

func (l *Live) CloneRepo(ctx context.Context, device, url, path string) (string, error) {
	return l.makeFolder(ctx, device, map[string]any{"path": path, "clone": url})
}

func (l *Live) makeFolder(ctx context.Context, device string, body map[string]any) (string, error) {
	if n := l.nodeName(device); n != "" && n != "local" {
		return "", errors.New("a new folder is made on the Hub's machine only")
	}
	var out struct {
		Path string `json:"path"`
	}
	err := l.agentd.doNew(ctx, http.MethodPost, "/v1/dirs", body, &out)
	return out.Path, err
}

// The sample's: the folder becomes a project of the sample (no disk is
// touched).
func (m *Mock) MakeFolder(ctx context.Context, device, path string, git bool) (string, error) {
	return m.mockFolder(path, "")
}

func (m *Mock) CloneRepo(ctx context.Context, device, url, path string) (string, error) {
	if !strings.Contains(url, "://") && !strings.Contains(url, "@") {
		return "", errors.New("not a repository URL")
	}
	return m.mockFolder(path, url)
}

func (m *Mock) mockFolder(path, url string) (string, error) {
	p := strings.TrimSpace(path)
	switch {
	case p == "":
		return "", errors.New("name the folder")
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(mockHome, p[2:])
	case !filepath.IsAbs(p):
		p = filepath.Join(mockHome, p)
	}
	p = filepath.Clean(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.st.ws.Projects {
		if x.Path == p {
			return "", errors.New(p + " already has files in it")
		}
	}
	m.st.ws.Projects = append(m.st.ws.Projects, Project{ID: "p-" + filepath.Base(p), Name: filepath.Base(p), Path: p})
	m.notify(Change{Kind: "workspace"})
	return p, nil
}
