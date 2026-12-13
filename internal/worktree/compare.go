package worktree

import (
	"strconv"
	"strings"
)

// Comparing a version's branch with the branch it would be merged into
// (internal/team versions.go): the files it changes and how much.

// FileChange is one file a branch changes, as git diff --numstat says.
type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary,omitempty"`
}

// Compare lists what branch changes since it left base (base...branch),
// and how many commits it has that base has not.
func Compare(repo, base, branch string) (files []FileChange, ahead int, err error) {
	if ahead, err = Ahead(repo, base, branch); err != nil {
		return nil, 0, err
	}
	out, err := git(repo, nil, "diff", "--numstat", "--no-renames", "refs/heads/"+base+"...refs/heads/"+branch)
	if err != nil {
		return nil, ahead, err
	}
	for _, l := range strings.Split(out, "\n") {
		parts := strings.SplitN(l, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		f := FileChange{Path: parts[2]}
		if parts[0] == "-" {
			f.Binary = true
		} else {
			f.Added, _ = strconv.Atoi(parts[0])
			f.Deleted, _ = strconv.Atoi(parts[1])
		}
		files = append(files, f)
	}
	return files, ahead, nil
}

// CommitAll commits every change in the work tree at dir (untracked files
// too, what git ignores left out) with msg; it does nothing when there is
// nothing to commit. Paddock is the author when git knows no one.
func CommitAll(dir, msg string) (committed bool, err error) {
	n, err := Changes(dir)
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := git(dir, nil, "add", "-A", "--", "."); err != nil {
		return false, err
	}
	var env []string
	if e, _ := git(dir, nil, "config", "user.email"); strings.TrimSpace(e) == "" {
		env = []string{"GIT_AUTHOR_NAME=Paddock", "GIT_AUTHOR_EMAIL=paddock@localhost",
			"GIT_COMMITTER_NAME=Paddock", "GIT_COMMITTER_EMAIL=paddock@localhost"}
	}
	if _, err := git(dir, env, "commit", "-q", "--no-verify", "-m", msg); err != nil {
		return false, err
	}
	return true, nil
}

// AheadBehind counts the commits branch has that base has not (ahead) and
// those base has that branch has not (behind); ok is false when git
// cannot tell (a branch is gone).
func AheadBehind(repo, base, branch string) (ahead, behind int, ok bool) {
	if base == "" || branch == "" || strings.HasPrefix(base, "-") || strings.HasPrefix(branch, "-") {
		return 0, 0, false
	}
	out, err := git(repo, nil, "rev-list", "--left-right", "--count", "refs/heads/"+base+"...refs/heads/"+branch)
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	behind, _ = strconv.Atoi(f[0])
	ahead, _ = strconv.Atoi(f[1])
	return ahead, behind, true
}
