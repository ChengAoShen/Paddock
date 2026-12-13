package worktree

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/internal/proc"
)

// What a worktree's life needs from git beyond making and removing it
// (docs/WORKTREES.md): the files a new worktree gets copied from the main
// checkout (.worktreeinclude), the git-ignored files removing one would
// lose, its locks, the processes working in it, and Claude Code's own
// worktrees (<repo>/.claude/worktrees/*, branches worktree-*).

// IncludeFile names the files a new worktree gets copied from the main
// checkout: gitignore syntax, and only files git ignores are copied (a
// tracked file comes with the branch anyway).
const IncludeFile = ".worktreeinclude"

// ClaudeDir is where Claude Code keeps the worktrees it makes for its own
// sub-agents, inside the main checkout; ClaudeBranch prefixes their branches.
const (
	ClaudeDir    = ".claude/worktrees"
	ClaudeBranch = "worktree-"
)

// lsFiles runs `git ls-files -z` in dir with args and returns the paths.
func lsFiles(dir string, args ...string) ([]string, error) {
	out, err := git(dir, nil, append([]string{"ls-files", "-z"}, args...)...)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, f := range strings.Split(out, "\x00") {
		if f = strings.TrimRight(f, "\n"); f != "" {
			list = append(list, f)
		}
	}
	return list, nil
}

// includeFile is the .worktreeinclude that applies to dir: its own, else
// the main checkout's ("" when neither exists).
func includeFile(dir string) string {
	for _, d := range []string{dir, mainOf(dir)} {
		if d == "" {
			continue
		}
		p := filepath.Join(d, IncludeFile)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func mainOf(dir string) string {
	m, err := MainRoot(dir)
	if err != nil {
		return ""
	}
	return m
}

// Included lists the files of the work tree at top that .worktreeinclude
// names and git ignores, as slash paths from top.
func Included(top string) ([]string, error) {
	inc := includeFile(top)
	if inc == "" {
		return nil, nil
	}
	named, err := lsFiles(top, "--others", "--ignored", "--exclude-from="+inc)
	if err != nil {
		return nil, err
	}
	ignored, err := lsFiles(top, "--others", "--ignored", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	in := map[string]bool{}
	for _, f := range ignored {
		in[f] = true
	}
	var out []string
	for _, f := range named {
		if in[f] && !strings.HasPrefix(f, DirName+"/") && !strings.HasPrefix(f, ClaudeDir+"/") {
			out = append(out, f)
		}
	}
	return out, nil
}

// CopyIncluded copies into a new worktree at dst the files of the
// repository's main checkout (from any directory of it, repo) that
// .worktreeinclude names and git ignores, such as .env. A file dst already
// has stays. It returns how many it copied.
func CopyIncluded(repo, dst string) (int, error) {
	src := mainOf(repo)
	if src == "" || realPath(src) == realPath(dst) {
		return 0, nil
	}
	files, err := Included(src)
	if err != nil || len(files) == 0 {
		return 0, err
	}
	n := 0
	var errs []error
	for _, f := range files {
		from, to := filepath.Join(src, filepath.FromSlash(f)), filepath.Join(dst, filepath.FromSlash(f))
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if err := copyFile(from, to); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

func copyFile(from, to string) error {
	fi, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		l, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(l, to)
	}
	if !fi.Mode().IsRegular() {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// regenerable are folders and files a build or an install makes again:
// git ignores them, but removing a worktree with them loses nothing.
var (
	regenerableDirs = []string{"node_modules", ".venv", "venv", "__pycache__", "dist", "build", "out", "target", "bin", "obj",
		".next", ".nuxt", ".turbo", ".cache", ".parcel-cache", "coverage", ".gradle", ".pytest_cache", ".mypy_cache",
		".ruff_cache", ".tox", "DerivedData", ".build", ".dart_tool", ".svelte-kit", ".angular", ".expo"}
	regenerableFiles = []string{".DS_Store", "Thumbs.db"}
	regenerableExts  = []string{".pyc", ".pyo", ".o", ".class", ".log"}
)

func regenerable(entry string) bool {
	entry = strings.TrimSuffix(entry, "/")
	parts := strings.Split(entry, "/")
	for _, p := range parts[:len(parts)-1] {
		if slices.Contains(regenerableDirs, p) {
			return true
		}
	}
	last := parts[len(parts)-1]
	return slices.Contains(regenerableDirs, last) || slices.Contains(regenerableFiles, last) || slices.Contains(regenerableExts, filepath.Ext(last))
}

// LostIgnored lists what git ignores in the worktree at path that removing
// it would lose: a folder git ignores as a whole is one entry ending in
// "/". Paddock's own folder, Claude Code's worktrees, what a build makes
// again (node_modules, dist, …) and the copies .worktreeinclude made are
// left out.
func LostIgnored(path string) ([]string, error) {
	all, err := lsFiles(path, "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	copies := map[string]bool{}
	if inc := includeFile(path); inc != "" {
		named, err := lsFiles(path, "--others", "--ignored", "--directory", "--exclude-from="+inc)
		if err != nil {
			return nil, err
		}
		for _, f := range named {
			copies[f] = true
		}
	}
	var out []string
	for _, f := range all {
		switch {
		case f == DirName+"/" || strings.HasPrefix(f, DirName+"/"),
			f == ".claude/" || strings.HasPrefix(f, ClaudeDir+"/") || f == ClaudeDir+"/",
			copies[f], regenerable(f):
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

// HeadTime is when the commit checked out in dir was made (zero when it
// cannot be read).
func HeadTime(dir string) time.Time {
	s, err := git(dir, nil, "log", "-1", "--format=%ct", "HEAD")
	if err != nil {
		return time.Time{}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// BranchUnmerged counts the commits of branch on none of bases (those
// that do not exist are skipped) and under none of the checkpoints of the
// sessions in checkpointsOf (as Inspect); ok is false when there is no
// such branch or nothing to compare it with.
func BranchUnmerged(repo, branch string, bases, checkpointsOf []string) (n int, ok bool) {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return 0, false
	}
	if _, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}"); err != nil {
		return 0, false
	}
	not := []string{}
	for _, b := range bases {
		if b == "" || b == branch || strings.HasPrefix(b, "-") {
			continue
		}
		if _, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+b+"^{commit}"); err == nil {
			not = append(not, "refs/heads/"+b)
		}
	}
	if len(not) == 0 {
		return 0, false
	}
	for _, s := range checkpointsOf {
		if checkSession(s) == nil {
			not = append(not, "--glob="+RefPrefix+s+"/*")
		}
	}
	out, err := git(repo, nil, append([]string{"rev-list", "--count", "refs/heads/" + branch, "--not"}, not...)...)
	if err != nil {
		return 0, false
	}
	n, err = strconv.Atoi(strings.TrimSpace(out))
	return n, err == nil
}

// BranchExists says whether repo has the local branch.
func BranchExists(repo, branch string) bool {
	if branch == "" || strings.HasPrefix(branch, "-") {
		return false
	}
	_, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// ClaudeWorktrees lists Claude Code's own worktrees of the repository:
// registered, under <main checkout>/.claude/worktrees and on a worktree-*
// branch.
func ClaudeWorktrees(repo string) ([]Worktree, error) {
	list, err := List(repo)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	root := realPath(filepath.Join(list[0].Path, filepath.FromSlash(ClaudeDir)))
	var out []Worktree
	for _, w := range list[1:] {
		if strings.HasPrefix(w.Branch, ClaudeBranch) && filepath.Dir(realPath(w.Path)) == root {
			out = append(out, w)
		}
	}
	return out, nil
}

// ClaudeOwned checks that path is one of Claude Code's own worktrees of
// repo (ClaudeWorktrees), the only ones besides Paddock's that Paddock may
// remove, and returns it.
func ClaudeOwned(repo, path string) (Worktree, error) {
	list, err := ClaudeWorktrees(repo)
	if err != nil {
		return Worktree{}, err
	}
	for _, w := range list {
		if realPath(w.Path) == realPath(path) {
			return w, nil
		}
	}
	return Worktree{}, fmt.Errorf("%s is not one of Claude Code's worktrees", path)
}

// ErrNoProcessCheck is ProcessesIn's error where it cannot look.
var ErrNoProcessCheck = errors.New("cannot tell which processes work in it")

// processCwds is how the processes' working folders are read (tests
// replace it).
var processCwds = func() (map[int]string, error) {
	if runtime.GOOS == "windows" {
		return nil, ErrNoProcessCheck
	}
	cmd := proc.Hide(exec.Command("lsof", "-n", "-P", "-w", "-d", "cwd", "-F", "pn"))
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return nil, fmt.Errorf("%w: %v", ErrNoProcessCheck, err)
	}
	cwds := map[int]string{}
	pid := 0
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if l == "" {
			continue
		}
		switch l[0] {
		case 'p':
			pid, _ = strconv.Atoi(l[1:])
		case 'n':
			if pid > 0 {
				cwds[pid] = l[1:]
			}
		}
	}
	return cwds, nil
}

// ProcessesIn lists the processes (other than this one) whose working
// folder is path or inside it.
func ProcessesIn(path string) ([]int, error) {
	cwds, err := processCwds()
	if err != nil {
		return nil, err
	}
	roots := []string{realPath(path), filepath.Clean(path)}
	within := func(d string) bool {
		for _, r := range roots {
			if d == r || strings.HasPrefix(d, r+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	var out []int
	for pid, dir := range cwds {
		if pid == os.Getpid() {
			continue
		}
		if within(realPath(dir)) || within(filepath.Clean(dir)) {
			out = append(out, pid)
		}
	}
	slices.Sort(out)
	return out, nil
}
