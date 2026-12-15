package sample

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"paddock/app/client"
)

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
	m.st.ws.Projects = append(m.st.ws.Projects, client.Project{ID: "p-" + filepath.Base(p), Name: filepath.Base(p), Path: p})
	m.notify(client.Change{Kind: "workspace"})
	return p, nil
}
