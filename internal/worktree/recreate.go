package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Recreate puts back a session's worktree at path, which was removed (by
// housekeeping, or by hand), on branch: the branch itself when it still
// exists; otherwise the branch made again from the session's latest
// checkpoint (RefPrefix<session>/<n>), or else from base (the branch the
// project was on). from says which it used. As a new worktree does, it
// gets the files .worktreeinclude names (CopyIncluded).
func Recreate(repo, path, branch, session, base string) (from string, err error) {
	if repo == "" || path == "" || branch == "" {
		return "", errors.New("not enough is known about it to make it again")
	}
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s exists", path)
	}
	top, err := Root(repo)
	if err != nil {
		return "", err
	}
	_, _ = git(top, nil, "worktree", "prune") // forget the removed folder
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if _, err := git(top, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		if _, err := git(top, nil, "worktree", "add", path, branch); err != nil {
			return "", err
		}
		_, _ = CopyIncluded(top, path)
		return branch, nil
	}
	start := ""
	if session != "" {
		if list, err := Checkpoints(top, session); err == nil && len(list) > 0 {
			start, from = list[len(list)-1].Commit, fmt.Sprintf("%s%s/%d", RefPrefix, session, list[len(list)-1].N)
		}
	}
	if start == "" && base != "" {
		if _, err := git(top, nil, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err == nil {
			start, from = base, base
		}
	}
	if start == "" {
		return "", fmt.Errorf("its branch %s is gone and nothing is left to make it from", branch)
	}
	if _, err := git(top, nil, "worktree", "add", "-b", branch, path, start); err != nil {
		return "", err
	}
	_, _ = CopyIncluded(top, path)
	return from, nil
}
