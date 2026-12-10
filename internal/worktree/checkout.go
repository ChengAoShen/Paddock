package worktree

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"paddock/internal/netproxy"
	"paddock/internal/proc"
)

// MainRoot is the top directory of the repository's main work tree, also
// when dir is inside one of its linked worktrees (such as a session's).
func MainRoot(dir string) (string, error) {
	common, err := git(dir, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), nil
	}
	return Root(dir) // a bare or unusual layout: the work tree we are in
}

// RemoteURL is the fetch URL of the repository's "origin" remote (else
// its first remote), or "" when it has none.
func RemoteURL(dir string) string {
	if u, err := git(dir, nil, "remote", "get-url", "origin"); err == nil && u != "" {
		return u
	}
	out, err := git(dir, nil, "remote")
	if err != nil || out == "" {
		return ""
	}
	first, _, _ := strings.Cut(out, "\n")
	u, _ := git(dir, nil, "remote", "get-url", first)
	return u
}

// NormalizeRemote turns the spellings of one repository's URL into one
// key, host/path: scheme, user, port, a trailing ".git" and the host's
// case dropped; scp-like "git@host:path" read as host/path. Local paths
// stay as they are.
func NormalizeRemote(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	var host, path string
	if i := strings.Index(u, "://"); i >= 0 {
		host, path, _ = strings.Cut(u[i+3:], "/")
		if strings.HasPrefix(u, "file://") {
			return strings.TrimSuffix(filepath.Clean("/"+path), ".git")
		}
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h
		}
	} else if c := strings.Index(u, ":"); c > 0 && !strings.Contains(u[:c], "/") && !(c == 1 && len(u) > 2 && (u[2] == '\\' || u[2] == '/')) {
		host, path = u[:c], u[c+1:]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
	} else {
		return strings.TrimSuffix(filepath.Clean(u), ".git")
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return strings.ToLower(host) + "/" + path
}

// Clone clones url into dest (which must not exist yet).
func Clone(ctx context.Context, url, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	cmd := proc.Hide(exec.CommandContext(ctx, "git", "clone", "--quiet", "--", url, dest))
	// Never wait for a password prompt: there is nobody at this terminal.
	cmd.Env = append(netproxy.Apply(os.Environ()), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND="+sshBatch())
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git clone %s: %s", url, strings.TrimSpace(string(out)))
	}
	return nil
}

func sshBatch() string {
	if c := os.Getenv("GIT_SSH_COMMAND"); c != "" {
		return c
	}
	return "ssh -o BatchMode=yes"
}
