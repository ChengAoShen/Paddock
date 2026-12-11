package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DeleteBranch deletes branch, merged or not; one that does not exist is
// no error. A branch checked out somewhere is refused by git.
func DeleteBranch(repo, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return fmt.Errorf("bad branch %q", branch)
	}
	if _, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return nil
	}
	_, err := git(repo, nil, "branch", "-D", branch)
	return err
}

// Commits counts the commits made on branch since it was created, read
// from its reflog (the first entry is its creation). ok is false when git
// keeps no reflog for it, so nobody can tell.
func Commits(repo, branch string) (n int, ok bool) {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return 0, false
	}
	out, err := git(repo, nil, "reflog", "show", "--format=%H", "refs/heads/"+branch, "--")
	if err != nil {
		return 0, false
	}
	lines := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			lines++
		}
	}
	if lines == 0 {
		return 0, false
	}
	return lines - 1, true
}

// Prune drops git's records of worktrees whose folders are gone.
func Prune(repo string) error {
	_, err := git(repo, nil, "worktree", "prune")
	return err
}

// worktreesDir is Paddock's worktrees folder of repo (dir, by default
// <main checkout>/.paddock/worktrees), with the registered worktrees.
func worktreesDir(repo, dir string) (string, []Worktree, error) {
	list, err := List(repo)
	if err != nil {
		return "", nil, err
	}
	if len(list) == 0 {
		return "", nil, fmt.Errorf("no worktrees in %s", repo)
	}
	if dir == "" {
		dir = filepath.Join(list[0].Path, DirName, "worktrees")
	}
	return dir, list, nil
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Orphan is a folder in Paddock's worktrees folder that git does not know
// as a worktree (left by a crash or a removal outside Paddock).
type Orphan struct {
	Path     string    `json:"path"`
	Modified time.Time `json:"modified"`
}

// Orphans lists the folders directly in Paddock's worktrees folder of
// repo (dir, default <main checkout>/.paddock/worktrees) that are not
// registered worktrees of it. Call Prune first so the record of a
// worktree whose folder went does not linger.
func Orphans(repo, dir string) ([]Orphan, error) {
	dir, list, err := worktreesDir(repo, dir)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, w := range list {
		known[realPath(w.Path)] = true
	}
	ents, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Orphan
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if known[realPath(p)] {
			continue
		}
		var mod time.Time
		if fi, err := os.Stat(p); err == nil {
			mod = fi.ModTime()
		}
		out = append(out, Orphan{Path: p, Modified: mod})
	}
	return out, nil
}

// RemoveOrphan deletes an orphan folder after checking again that it is
// directly in Paddock's worktrees folder of repo and not a worktree.
func RemoveOrphan(repo, dir, path string) error {
	dir, list, err := worktreesDir(repo, dir)
	if err != nil {
		return err
	}
	want := realPath(path)
	if filepath.Dir(want) != realPath(dir) {
		return fmt.Errorf("%s is not in Paddock's worktrees folder %s", path, dir)
	}
	for _, w := range list {
		if realPath(w.Path) == want {
			return fmt.Errorf("%s is a registered worktree", path)
		}
	}
	return os.RemoveAll(want)
}
