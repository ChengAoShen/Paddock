package agentd

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"paddock/internal/worktree"
)

// nodeAPI is the agentd API of the node that runs session id, and the
// session's id there.
func (m *Manager) nodeAPI(id string) (*Remote, string, error) {
	r := m.remote(id)
	if r == nil {
		return nil, "", fmt.Errorf("no session %s", id)
	}
	meta, err := r.Session(id)
	if err != nil {
		return nil, "", err
	}
	api, err := r.API(meta.Node)
	if err != nil {
		return nil, "", err
	}
	return api, strings.TrimPrefix(id, meta.Node+"_"), nil
}

// NodeAPI is a client of a node's agentd API, while it is connected.
func (m *Manager) NodeAPI(node string) (*Remote, error) {
	r := m.router()
	if r == nil {
		return nil, errNoNodes
	}
	return r.API(node)
}

// GitInfo describes the git repository of a session's directory.
type GitInfo struct {
	Repo bool `json:"repo"` // the directory is in a git work tree
	// Root is the work tree's top directory (the session's worktree when
	// it has one); Main the repository's main checkout.
	Root   string `json:"root,omitempty"`
	Main   string `json:"main,omitempty"`
	Remote string `json:"remote,omitempty"` // origin's URL
}

func gitInfo(dir string) GitInfo {
	if !worktree.IsRepo(dir) {
		return GitInfo{}
	}
	g := GitInfo{Repo: true}
	g.Root, _ = worktree.Root(dir)
	g.Main, _ = worktree.MainRoot(dir)
	g.Remote = worktree.RemoteURL(dir)
	return g
}

// Git describes the repository of a session's directory, on whichever
// machine runs the session.
func (m *Manager) Git(ctx context.Context, id string) (GitInfo, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return GitInfo{}, err
		}
		var g GitInfo
		return g, api.Do(ctx, "GET", "/v1/sessions/"+local+"/git", nil, &g)
	}
	meta, err := m.Session(id)
	if err != nil {
		return GitInfo{}, err
	}
	return gitInfo(meta.Dir), nil
}

type InspectWorktreeRequest struct {
	Bases       []string `json:"bases"`
	Checkpoints []string `json:"checkpoints"`
}

// InspectWorktree counts changes and unmerged commits on the member's machine.
func (m *Manager) InspectWorktree(ctx context.Context, id string, req InspectWorktreeRequest) (worktree.Inspection, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return worktree.Inspection{}, err
		}
		var out worktree.Inspection
		err = api.Do(ctx, "POST", "/v1/sessions/"+local+"/worktree/inspect", req, &out)
		return out, err
	}
	meta, err := m.Session(id)
	if err != nil {
		return worktree.Inspection{}, err
	}
	if _, err := worktree.Owned(meta.Repo, meta.Worktree, m.WorktreeDir()); err != nil {
		return worktree.Inspection{}, err
	}
	return worktree.Inspect(meta.Worktree, req.Bases, req.Checkpoints)
}

// maxFiles caps what Files returns.
const maxFiles = 50

// Files lists the files of a session's work tree that match q (a path
// prefix, a part of a path or its letters in order), best first, git's
// ignored files left out; on whichever machine runs the session.
func (m *Manager) Files(ctx context.Context, id, q string) ([]string, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return nil, err
		}
		var out []string
		return out, api.Do(ctx, "GET", "/v1/sessions/"+local+"/files?q="+url.QueryEscape(q), nil, &out)
	}
	// A folder that is no git repository has files to mention too.
	meta, err := m.Session(id)
	if err != nil {
		return nil, err
	}
	dir := meta.Dir
	all, err := worktree.Files(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range matchFiles(all, q) {
		if _, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			if out = append(out, f); len(out) == maxFiles {
				break
			}
		}
	}
	return out, nil
}

// matchFiles are the paths matching q, best first: a path that starts
// with it, one whose name does, one that contains it, one that has its
// letters in order.
func matchFiles(all []string, q string) []string {
	q = strings.ToLower(q)
	if q == "" {
		return all
	}
	var ranks [4][]string
	for _, f := range all {
		l := strings.ToLower(f)
		switch {
		case strings.HasPrefix(l, q):
			ranks[0] = append(ranks[0], f)
		case strings.HasPrefix(path.Base(l), q):
			ranks[1] = append(ranks[1], f)
		case strings.Contains(l, q):
			ranks[2] = append(ranks[2], f)
		case inOrder(l, q):
			ranks[3] = append(ranks[3], f)
		}
	}
	return append(append(append(ranks[0], ranks[1]...), ranks[2]...), ranks[3]...)
}

// inOrder reports whether s has q's letters in order.
func inOrder(s, q string) bool {
	qs := []rune(q)
	for _, r := range s {
		if len(qs) > 0 && qs[0] == r {
			qs = qs[1:]
		}
	}
	return len(qs) == 0
}

// SnapshotResult is a checkpoint taken on request.
type SnapshotResult struct {
	Checkpoint worktree.Checkpoint `json:"checkpoint"`
	Created    bool                `json:"created"` // false: the tree matched the last checkpoint
}

// Snapshot checkpoints a session's working tree now, on whichever machine
// runs the session; a new checkpoint is announced in the session's events
// when it is running.
func (m *Manager) Snapshot(ctx context.Context, id, message string) (SnapshotResult, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return SnapshotResult{}, err
		}
		var out SnapshotResult
		return out, api.Do(ctx, "POST", "/v1/sessions/"+local+"/checkpoints", map[string]string{"message": message}, &out)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return SnapshotResult{}, err
	}
	cp, created, err := worktree.Snapshot(dir, id, message)
	if err != nil {
		return SnapshotResult{}, err
	}
	if created {
		if s := m.get(id); s != nil {
			s.publish(EventCheckpoint, cp)
		}
	}
	return SnapshotResult{Checkpoint: cp, Created: created}, nil
}

// CloneRequest asks a machine for a checkout of a repository.
type CloneRequest struct {
	URL string `json:"url"`
	// Dir is where to clone; default <CheckoutDir>/<repository name>. An
	// existing checkout of the same repository there is reused.
	Dir string `json:"dir,omitempty"`
}

// CloneResult is the checkout.
type CloneResult struct {
	Path    string `json:"path"`
	Remote  string `json:"remote"`
	Existed bool   `json:"existed,omitempty"`
}

var repoName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Clone makes a checkout of a repository on a machine: node is a node's
// name, or empty for this one.
func (m *Manager) Clone(ctx context.Context, node string, req CloneRequest) (CloneResult, error) {
	if !IsLocalNode(node) {
		api, err := m.NodeAPI(node)
		if err != nil {
			return CloneResult{}, err
		}
		var out CloneResult
		return out, api.Do(ctx, "POST", "/v1/checkouts", req, &out)
	}
	if strings.TrimSpace(req.URL) == "" {
		return CloneResult{}, badRequest(errors.New("give the repository URL"))
	}
	if strings.HasPrefix(req.URL, "-") {
		return CloneResult{}, badRequest(errors.New("bad repository URL"))
	}
	want := worktree.NormalizeRemote(req.URL)
	dest := req.Dir
	if dest == "" {
		base := m.opts.CheckoutDir
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return CloneResult{}, err
			}
			base = filepath.Join(home, "paddock")
		}
		name := strings.TrimSuffix(filepath.Base(strings.TrimRight(strings.ReplaceAll(want, "\\", "/"), "/")), ".git")
		name = strings.Trim(repoName.ReplaceAllString(name, "-"), "-.")
		if name == "" {
			name = "repo"
		}
		dest = filepath.Join(base, name)
		// Another repository of the same name took the place: number it.
		for i := 2; ; i++ {
			if _, err := os.Stat(dest); err != nil || worktree.NormalizeRemote(worktree.RemoteURL(dest)) == want {
				break
			}
			dest = filepath.Join(base, fmt.Sprintf("%s-%d", name, i))
		}
	}
	dest, err := filepath.Abs(dest)
	if err != nil {
		return CloneResult{}, err
	}
	if _, err := os.Stat(dest); err == nil {
		if worktree.IsRepo(dest) && worktree.NormalizeRemote(worktree.RemoteURL(dest)) == want {
			return CloneResult{Path: dest, Remote: req.URL, Existed: true}, nil
		}
		return CloneResult{}, fmt.Errorf("%s exists and is not a checkout of %s", dest, req.URL)
	}
	m.log.Info("cloning", "url", req.URL, "dir", dest)
	if err := worktree.Clone(ctx, req.URL, dest); err != nil {
		return CloneResult{}, err
	}
	return CloneResult{Path: dest, Remote: req.URL}, nil
}

// PickNode resolves a placement as Create does: a node's name, "auto"
// (the least loaded machine with the agent) or empty / "local" for this
// machine, which comes back as "".
func (m *Manager) PickNode(node, agent string) (string, error) {
	if IsLocalNode(node) {
		return "", nil
	}
	r := m.router()
	if r == nil {
		return "", errNoNodes
	}
	return r.Pick(node, agent)
}
