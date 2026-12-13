// Package worktree gives each agent task its own git worktree and branch,
// and keeps checkpoints of a working tree: snapshots stored as commits
// under refs/paddock/checkpoints/<session>/<n>, made through a temporary
// index so the user's index, HEAD and branch are never touched.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"path/filepath"
	"regexp"
	"strings"
)

// DirName is the directory inside a repository where Paddock keeps its
// worktrees and attachments; it is added to .git/info/exclude.
const DirName = ".paddock"

// git runs git in dir and returns trimmed stdout.
func git(dir string, env []string, args ...string) (string, error) {
	cmd := proc.Hide(exec.Command("git", append([]string{"-C", dir}, args...)...))
	cmd.Env = append(os.Environ(), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// Files are the files of dir's work tree that git does not ignore,
// tracked or not, as paths relative to dir.
func Files(dir string) ([]string, error) {
	out, err := git(dir, nil, "ls-files", "-co", "--exclude-standard")
	if err != nil {
		// Not a git work tree (a plain folder a single agent talks in):
		// the folder's own files.
		return plainFiles(dir)
	}
	var list []string
	seen := map[string]bool{}
	for _, f := range strings.Split(out, "\n") {
		if f != "" && !seen[f] {
			seen[f] = true
			list = append(list, f)
		}
	}
	return list, nil
}

// Root is the top directory of the work tree containing dir.
func Root(dir string) (string, error) {
	return git(dir, nil, "rev-parse", "--show-toplevel")
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
	s, err := git(dir, nil, "rev-parse", "--is-inside-work-tree")
	return err == nil && s == "true"
}

// Worktree is one entry of `git worktree list`.
type Worktree struct {
	Path     string `json:"path"`
	Branch   string `json:"branch,omitempty"` // short name, e.g. paddock/abc123
	Head     string `json:"head,omitempty"`
	Detached bool   `json:"detached,omitempty"`
	// Paddock marks worktrees Paddock created (on a paddock/ branch).
	Paddock bool `json:"paddock,omitempty"`
	// Locked is set when git holds a lock on it (`git worktree lock`),
	// with LockReason when one was given.
	Locked     bool   `json:"locked,omitempty"`
	LockReason string `json:"lock_reason,omitempty"`
	// Copied counts the files a new worktree got from .worktreeinclude
	// (CopyIncluded).
	Copied int `json:"copied,omitempty"`
}

// CreateOptions describe a new worktree.
type CreateOptions struct {
	// Repo is any directory inside the repository.
	Repo string
	// Name names the task; it picks the directory and default branch.
	Name string
	// Dir is the parent directory for worktrees; default <repo>/.paddock/worktrees.
	Dir string
	// Branch is the new branch; default paddock/<name>, or with Hint
	// set, a name from the task (BranchFor).
	Branch string
	// Hint is the task or name the branch is named after (Hint set, even
	// to "", names the branch BranchFor(Hint, Name)).
	Hint    string
	UseHint bool
	// Base is the commit to branch from; default HEAD.
	Base string
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Create adds a worktree on a new branch.
func Create(o CreateOptions) (Worktree, error) {
	if !safeName.MatchString(o.Name) {
		return Worktree{}, fmt.Errorf("worktree name %q: use letters, digits, '.', '_' and '-'", o.Name)
	}
	top, err := Root(o.Repo)
	if err != nil {
		return Worktree{}, err
	}
	if o.Dir == "" {
		o.Dir = filepath.Join(top, DirName, "worktrees")
		if err := exclude(top); err != nil {
			return Worktree{}, err
		}
	}
	if o.Branch == "" && o.UseHint {
		o.Branch = freeBranch(top, o.Hint, o.Name)
	}
	if o.Branch == "" {
		o.Branch = "paddock/" + o.Name
	}
	if o.Base == "" {
		o.Base = "HEAD"
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return Worktree{}, err
	}
	path := filepath.Join(o.Dir, o.Name)
	if _, err := git(top, nil, "worktree", "add", "-b", o.Branch, path, o.Base); err != nil {
		return Worktree{}, err
	}
	head, _ := git(path, nil, "rev-parse", "HEAD")
	copied, _ := CopyIncluded(top, path) // best effort: the worktree is there either way
	return Worktree{Path: path, Branch: o.Branch, Head: head, Paddock: strings.HasPrefix(o.Branch, "paddock/"), Copied: copied}, nil
}

// List lists the repository's worktrees, the main one first.
func List(repo string) ([]Worktree, error) {
	out, err := git(repo, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var list []Worktree
	var cur *Worktree
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(line, " ")
		switch k {
		case "worktree":
			list = append(list, Worktree{Path: v})
			cur = &list[len(list)-1]
		case "HEAD":
			if cur != nil {
				cur.Head = v
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(v, "refs/heads/")
				cur.Paddock = strings.HasPrefix(cur.Branch, "paddock/")
			}
		case "detached":
			if cur != nil {
				cur.Detached = true
			}
		case "locked":
			if cur != nil {
				cur.Locked, cur.LockReason = true, v
			}
		}
	}
	return list, nil
}

// Remove deletes a worktree (even with uncommitted changes) and, if asked,
// its branch.
func Remove(repo, path string, deleteBranch bool) error {
	var branch string
	if deleteBranch {
		list, err := List(repo)
		if err != nil {
			return err
		}
		want, _ := filepath.EvalSymlinks(path)
		for _, w := range list {
			if got, _ := filepath.EvalSymlinks(w.Path); got == want && want != "" {
				branch = w.Branch
			}
		}
	}
	if _, err := git(repo, nil, "worktree", "remove", "--force", path); err != nil {
		return err
	}
	if branch != "" {
		if _, err := git(repo, nil, "branch", "-D", branch); err != nil {
			return err
		}
	}
	return nil
}

// exclude adds .paddock/ to the repository's info/exclude so Paddock's own
// files never show up as changes or end up in snapshots.
func exclude(top string) error {
	common, err := git(top, nil, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(top, common)
	}
	path := filepath.Join(common, "info", "exclude")
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	line := "/" + DirName + "/"
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == line {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		line = "\n" + line
	}
	_, err = f.WriteString(line + "\n")
	return err
}

// CurrentBranch is the branch checked out in dir ("" when detached or
// not a repository).
func CurrentBranch(dir string) string {
	b, err := git(dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(b)
}

// maxPlainFiles and maxPlainDepth bound the walk of a folder that is not
// a git work tree.
const (
	maxPlainFiles = 20000
	maxPlainDepth = 8
)

// plainFiles lists the files under dir, as slash paths from it: hidden
// entries and the folders of dependencies and builds are left out, and
// the walk stops at maxPlainFiles.
func plainFiles(dir string) ([]string, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", dir)
	}
	skip := map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true, "__pycache__": true}
	var list []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		name := d.Name()
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || skip[name] || strings.Count(rel, string(filepath.Separator)) >= maxPlainDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || !d.Type().IsRegular() {
			return nil
		}
		list = append(list, filepath.ToSlash(rel))
		if len(list) >= maxPlainFiles {
			return filepath.SkipAll
		}
		return nil
	})
	return list, nil
}
