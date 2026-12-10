package agentd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"paddock/internal/proc"
	"paddock/internal/worktree"
)

// A new project's folder, made from a device's Graph ("＋ New › New
// project"): an empty folder (git initialized when asked) or a clone of a
// repository. Only under home or a mounted disk, never in a protected
// folder (Roots), and only where nothing is yet (or an empty folder).

// MakeFolderRequest is POST /v1/dirs.
type MakeFolderRequest struct {
	Path  string `json:"path"`            // absolute, ~/…, or relative to home
	Git   bool   `json:"git,omitempty"`   // git init it
	Clone string `json:"clone,omitempty"` // a repository to clone into it
}

// cloneURL is a repository URL git may clone from here: https, http, ssh
// or git, or scp-like user@host:path. Never a local path, an ext:: or
// file:// transport, nor anything that reads as an option.
var cloneURL = regexp.MustCompile(`^(?:(?:https?|ssh|git)://[^\s]+|[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[^\s]+)$`)

// MakeFolderIn makes the folder and returns its absolute path.
func MakeFolderIn(ctx context.Context, r Roots, req MakeFolderRequest) (string, error) {
	home := r.Home
	if home == "" {
		return "", errors.New("no home folder")
	}
	p := strings.TrimSpace(req.Path)
	switch {
	case p == "" || p == "~":
		return "", badRequest(errors.New("name the folder"))
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case !filepath.IsAbs(p):
		p = filepath.Join(home, p)
	}
	p = filepath.Clean(p)
	url := strings.TrimSpace(req.Clone)
	if url != "" && (strings.HasPrefix(url, "-") || !cloneURL.MatchString(url)) {
		return "", badRequest(fmt.Errorf("%q is not a repository URL (https://…, ssh://… or user@host:path)", url))
	}
	// The nearest folder that is there decides where it may go.
	up := p
	for {
		if _, err := os.Lstat(up); err == nil {
			break
		}
		next := filepath.Dir(up)
		if next == up {
			return "", badRequest(errors.New("no folder above " + p))
		}
		up = next
	}
	real, err := filepath.EvalSymlinks(up)
	if err != nil {
		return "", badRequest(err)
	}
	if rest, err := filepath.Rel(up, p); err == nil && rest != "." {
		real = filepath.Join(real, rest) // the folder to be, links above it followed
	}
	roots := []string{}
	for _, d := range append([]string{home}, r.Volumes...) {
		if rd, err := filepath.EvalSymlinks(d); err == nil {
			roots = append(roots, rd)
		}
	}
	if !(Roots{Home: home}).allowed(roots, real) {
		return "", &httpError{http.StatusForbidden, errors.New(p + " is not under your home or a mounted disk")}
	}
	if fi, err := os.Stat(p); err == nil {
		if !fi.IsDir() {
			return "", badRequest(errors.New(p + " is a file"))
		}
		ents, err := os.ReadDir(p)
		if err != nil {
			return "", badRequest(err)
		}
		if len(ents) > 0 {
			return "", badRequest(errors.New(p + " already has files in it"))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", badRequest(err)
	}
	if url != "" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", badRequest(err)
		}
		if err := worktree.Clone(ctx, url, p); err != nil {
			return "", badRequest(err)
		}
		return p, nil
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", badRequest(err)
	}
	if req.Git {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		cmd := proc.Hide(exec.CommandContext(ctx, "git", "init", "--quiet"))
		cmd.Dir = p
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git init: %s", strings.TrimSpace(string(out)))
		}
	}
	return p, nil
}

// MakeFolder is MakeFolderIn on this machine's roots.
func (m *Manager) MakeFolder(ctx context.Context, req MakeFolderRequest) (string, error) {
	r, err := m.Roots()
	if err != nil {
		return "", err
	}
	return MakeFolderIn(ctx, r, req)
}
