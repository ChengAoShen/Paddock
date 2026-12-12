package worktree

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"paddock/internal/proc"
)

// Merging a finished member's branch into its lead's (internal/team
// automerge.go). Nothing here ever merges into the repository's default
// branch or a branch checked out in its main checkout (the person's own),
// never pushes, and never leaves a worktree mid-merge: a merge with
// conflicts is found before anything is touched, and one that fails all
// the same is aborted on a tree that was clean before it.

// DefaultBranch is the repository's default branch: what origin/HEAD
// points at, else "main" or "master" when one exists ("" when none).
func DefaultBranch(repo string) string {
	if s, err := git(repo, nil, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if _, b, ok := strings.Cut(strings.TrimSpace(s), "/"); ok && b != "" {
			return b
		}
	}
	for _, b := range []string{"main", "master"} {
		if _, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			return b
		}
	}
	return ""
}

// Protected reports whether branch may never be merged into by Paddock:
// the repository's default branch, main or master, or the branch checked
// out in its main checkout. It also says so when it cannot tell.
func Protected(repo, branch string) bool {
	if branch == "" || branch == "main" || branch == "master" || branch == DefaultBranch(repo) {
		return true
	}
	list, err := List(repo)
	if err != nil || len(list) == 0 {
		return true
	}
	return list[0].Branch == branch
}

// Changes counts a work tree's files with uncommitted changes (untracked
// ones too).
func Changes(path string) (int, error) {
	st, err := git(path, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range strings.Split(st, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n, nil
}

// Head is the commit checked out in dir ("" when it cannot be read).
func Head(dir string) string {
	s, _ := git(dir, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(s)
}

// Ahead counts the commits of branch that into does not have.
func Ahead(repo, into, branch string) (int, error) {
	out, err := git(repo, nil, "rev-list", "--count", "refs/heads/"+into+"..refs/heads/"+branch)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// Conflicts lists the files that merging branch into into would leave in
// conflict, without touching any work tree (git merge-tree). ok is false
// when this git cannot tell (older than 2.38).
func Conflicts(repo, into, branch string) (files []string, ok bool) {
	cmd := proc.Hide(exec.Command("git", "-C", repo, "merge-tree", "--write-tree", "--name-only", "--no-messages", "refs/heads/"+into, "refs/heads/"+branch))
	out, err := cmd.Output()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return nil, true
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		for _, l := range lines[1:] { // the first is the tree
			if l = strings.TrimSpace(l); l != "" {
				files = append(files, l)
			}
		}
		return files, true
	}
	return nil, false
}

// ErrNotClean: the work tree to merge in has uncommitted changes.
var ErrNotClean = errors.New("uncommitted changes")

// MergeInto merges branch into the branch checked out in the worktree at
// into, which must be want and clean, with a merge commit of msg. On a
// conflict nothing is left changed and conflicts lists the files.
func MergeInto(into, want, branch, msg string) (conflicts []string, err error) {
	if cur := CurrentBranch(into); cur == "" || cur != want {
		return nil, errors.New("its worktree is not on " + want)
	}
	if n, err := Changes(into); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, ErrNotClean
	}
	if files, ok := Conflicts(into, want, branch); ok && len(files) > 0 {
		return files, nil
	}
	var env []string
	if e, _ := git(into, nil, "config", "user.email"); strings.TrimSpace(e) == "" {
		env = []string{"GIT_AUTHOR_NAME=Paddock", "GIT_AUTHOR_EMAIL=paddock@localhost",
			"GIT_COMMITTER_NAME=Paddock", "GIT_COMMITTER_EMAIL=paddock@localhost"}
	}
	if _, merr := git(into, env, "merge", "--no-ff", "--no-edit", "-m", msg, "refs/heads/"+branch); merr != nil {
		files, _ := git(into, nil, "diff", "--name-only", "--diff-filter=U")
		for _, f := range strings.Split(files, "\n") {
			if f != "" {
				conflicts = append(conflicts, f)
			}
		}
		if _, err := git(into, nil, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
			_, _ = git(into, nil, "merge", "--abort") // the tree was clean: nothing of the person's is lost
		}
		if len(conflicts) > 0 {
			return conflicts, nil
		}
		return nil, merr
	}
	return nil, nil
}

// PushBranch pushes a Paddock feature branch to remote (never force-pushes
// and never pushes default/main/master branches).
func PushBranch(dir, remote, branch string) error {
	if !strings.HasPrefix(branch, "paddock/") || branch == "main" || branch == "master" || branch == DefaultBranch(dir) || strings.ContainsAny(branch, " \t\n:") {
		return fmt.Errorf("refusing to auto-push non-paddock or protected branch %q", branch)
	}
	if remote == "" {
		remote = "origin"
	}
	_, err := git(dir, nil, "push", remote, "refs/heads/"+branch+":refs/heads/"+branch)
	return err
}

// FetchBranch fetches a Paddock feature branch from remote into the local
// refs/heads/<branch> (fast-forward only, never touching protected branches).
func FetchBranch(dir, remote, branch string) error {
	if !strings.HasPrefix(branch, "paddock/") || Protected(dir, branch) || strings.ContainsAny(branch, " \t\n:") {
		return fmt.Errorf("refusing to auto-fetch non-paddock or protected branch %q", branch)
	}
	if remote == "" {
		remote = "origin"
	}
	_, err := git(dir, nil, "fetch", remote, "refs/heads/"+branch+":refs/heads/"+branch)
	return err
}
