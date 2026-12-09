package worktree

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Inspection is what a worktree holds that removing it could lose.
type Inspection struct {
	Branch string `json:"branch,omitempty"`
	// Changes counts the files with uncommitted changes (untracked ones
	// too; what git ignores and Paddock's own .paddock folder do not count).
	Changes int `json:"changes"`
	// Unmerged counts the commits of its HEAD that none of the bases has.
	Unmerged int `json:"unmerged"`
}

// Safe: nothing uncommitted and every commit merged.
func (i Inspection) Safe() bool { return i.Changes == 0 && i.Unmerged == 0 }

// Owned checks that path is a worktree Paddock made in repo: registered
// in `git worktree list` of the repository (not its main checkout) and
// inside Paddock's worktrees folder, dir (default <main checkout>/.paddock/worktrees).
// Nothing else may be removed by Paddock on its own.
func Owned(repo, path, dir string) (Worktree, error) {
	list, err := List(repo)
	if err != nil {
		return Worktree{}, err
	}
	if len(list) == 0 {
		return Worktree{}, errors.New("no worktrees")
	}
	if dir == "" {
		dir = filepath.Join(list[0].Path, DirName, "worktrees")
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	want, root := real(path), real(dir)
	rel, err := filepath.Rel(root, want)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return Worktree{}, fmt.Errorf("%s is not in Paddock's worktrees folder %s", path, dir)
	}
	for i, w := range list {
		if real(w.Path) == want {
			if i == 0 {
				return Worktree{}, fmt.Errorf("%s is the repository's main checkout", path)
			}
			return w, nil
		}
	}
	return Worktree{}, fmt.Errorf("%s is not a worktree of %s", path, list[0].Path)
}

// Inspect counts a worktree's uncommitted files and the commits of its
// HEAD that are on none of bases (branch names; those that do not exist
// are skipped) and under none of the checkpoints of the sessions in
// checkpointsOf (a worktree branched from such a snapshot). With no base
// to compare with it fails rather than call the commits merged.
func Inspect(path string, bases, checkpointsOf []string) (Inspection, error) {
	var in Inspection
	in.Branch = CurrentBranch(path)
	st, err := git(path, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return in, err
	}
	for _, l := range strings.Split(st, "\n") {
		if strings.TrimSpace(l) != "" {
			in.Changes++
		}
	}
	not := []string{}
	for _, b := range bases {
		if b == "" || strings.HasPrefix(b, "-") {
			continue
		}
		if _, err := git(path, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+b+"^{commit}"); err == nil {
			not = append(not, "refs/heads/"+b)
		}
	}
	if len(not) == 0 {
		return in, errors.New("no branch to compare it with")
	}
	for _, s := range checkpointsOf {
		if checkSession(s) == nil {
			not = append(not, "--glob="+RefPrefix+s+"/*")
		}
	}
	out, err := git(path, nil, append([]string{"rev-list", "--count", "HEAD", "--not"}, not...)...)
	if err != nil {
		return in, err
	}
	in.Unmerged, err = strconv.Atoi(strings.TrimSpace(out))
	return in, err
}
