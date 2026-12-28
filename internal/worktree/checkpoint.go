package worktree

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RefPrefix is where checkpoints live: RefPrefix<session>/<n>.
const RefPrefix = "refs/paddock/checkpoints/"

// Checkpoint is one snapshot of a working tree.
type Checkpoint struct {
	Session string    `json:"session"`
	N       int       `json:"n"`
	Commit  string    `json:"commit"`
	Tree    string    `json:"tree"`
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
}

// Checkpoint commits are signed by Paddock so they work without a
// configured git identity.
var identity = []string{
	"GIT_AUTHOR_NAME=Paddock", "GIT_AUTHOR_EMAIL=paddock@localhost",
	"GIT_COMMITTER_NAME=Paddock", "GIT_COMMITTER_EMAIL=paddock@localhost",
}

func checkSession(session string) error {
	if !safeName.MatchString(session) {
		return fmt.Errorf("checkpoint session %q: use letters, digits, '.', '_' and '-'", session)
	}
	return nil
}

// writeTree records the whole working tree (tracked and untracked files,
// ignoring what .gitignore ignores) as a tree object, using a copy of the
// user's index so theirs is left as it was.
func writeTree(top string, env ...string) (string, error) {
	idx, err := git(top, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(idx) {
		idx = filepath.Join(top, idx)
	}
	tmp, err := os.CreateTemp("", "paddock-index-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	// Starting from the real index keeps git's stat cache, so unchanged
	// files are not re-hashed.
	var srcInfo os.FileInfo
	if src, err := os.Open(idx); err == nil {
		srcInfo, _ = src.Stat()
		_, err = io.Copy(tmp, src)
		src.Close()
		if err != nil {
			tmp.Close()
			return "", err
		}
	}
	tmp.Close()
	// Git trusts a cached stat only for files older than the index file
	// itself ("racy git"); the copy must keep the real index's mtime, or a
	// same-size edit made in the same second as the index would be missed.
	if srcInfo != nil {
		_ = os.Chtimes(tmpPath, srcInfo.ModTime(), srcInfo.ModTime())
	}
	if fi, _ := os.Stat(tmpPath); fi != nil && fi.Size() == 0 {
		os.Remove(tmpPath) // git wants no file rather than an empty one
	}
	env = append(env, "GIT_INDEX_FILE="+tmpPath)
	if _, err := git(top, env, "add", "-A", "."); err != nil {
		return "", err
	}
	return git(top, env, "write-tree")
}

// Checkpoints lists a session's checkpoints in order.
func Checkpoints(dir, session string) ([]Checkpoint, error) {
	if err := checkSession(session); err != nil {
		return nil, err
	}
	out, err := git(dir, nil, "for-each-ref", "--format=%(refname)%09%(objectname)%09%(tree)%09%(committerdate:unix)%09%(subject)", RefPrefix+session+"/")
	if err != nil {
		return nil, err
	}
	var list []Checkpoint
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 5)
		if len(f) < 5 {
			continue
		}
		n, err := strconv.Atoi(f[0][strings.LastIndex(f[0], "/")+1:])
		if err != nil {
			continue
		}
		sec, _ := strconv.ParseInt(f[3], 10, 64)
		list = append(list, Checkpoint{Session: session, N: n, Commit: f[1], Tree: f[2], Time: time.Unix(sec, 0), Message: f[4]})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].N < list[j].N })
	return list, nil
}

// Get finds checkpoint n of a session.
func Get(dir, session string, n int) (Checkpoint, error) {
	list, err := Checkpoints(dir, session)
	if err != nil {
		return Checkpoint{}, err
	}
	for _, c := range list {
		if c.N == n {
			return c, nil
		}
	}
	return Checkpoint{}, fmt.Errorf("%w: no checkpoint %d for session %s", ErrCheckpointNotFound, n, session)
}

// Snapshot records the working tree containing dir as the session's next
// checkpoint. If nothing changed since the last checkpoint it returns that
// one and created is false. The commit's parent is HEAD (none in a repo
// without commits), so `git log` on it reads naturally.
func Snapshot(dir, session, message string) (c Checkpoint, created bool, err error) {
	if err := checkSession(session); err != nil {
		return c, false, err
	}
	top, err := Root(dir)
	if err != nil {
		return c, false, err
	}
	_ = exclude(top)
	tree, err := writeTree(top)
	if err != nil {
		return c, false, err
	}
	list, err := Checkpoints(top, session)
	if err != nil {
		return c, false, err
	}
	n := 1
	if len(list) > 0 {
		last := list[len(list)-1]
		if last.Tree == tree {
			return last, false, nil
		}
		n = last.N + 1
	}
	if message == "" {
		message = fmt.Sprintf("paddock checkpoint %s/%d", session, n)
	}
	args := []string{"commit-tree", tree, "-m", message}
	if head, err := git(top, nil, "rev-parse", "--verify", "-q", "HEAD"); err == nil && head != "" {
		args = append(args, "-p", head)
	}
	commit, err := git(top, identity, args...)
	if err != nil {
		return c, false, err
	}
	ref := fmt.Sprintf("%s%s/%d", RefPrefix, session, n)
	if _, err := git(top, nil, "update-ref", ref, commit, ""); err != nil {
		return c, false, err
	}
	return Checkpoint{Session: session, N: n, Commit: commit, Tree: tree, Time: time.Now(), Message: message}, true, nil
}

// Diff is the patch from checkpoint n to the working tree as it is now.
func Diff(dir, session string, n int) (string, error) {
	c, err := Get(dir, session, n)
	if err != nil {
		return "", err
	}
	top, err := Root(dir)
	if err != nil {
		return "", err
	}
	cur, err := writeTree(top)
	if err != nil {
		return "", err
	}
	return git(top, nil, "diff", "--no-color", "--no-ext-diff", c.Tree, cur)
}

// Restore makes the working tree match checkpoint n: files are rewritten,
// and files created since are deleted (ignored files are left alone).
// HEAD, the branch and the user's index are not changed. The tree as it
// was is saved first as a new checkpoint, returned as backup, so a restore
// can itself be undone.
func Restore(dir, session string, n int) (backup Checkpoint, err error) {
	target, err := Get(dir, session, n)
	if err != nil {
		return backup, err
	}
	top, err := Root(dir)
	if err != nil {
		return backup, err
	}
	backup, _, err = Snapshot(top, session, fmt.Sprintf("before restoring checkpoint %d", n))
	if err != nil {
		return backup, err
	}
	// Only what differs is written: files left alone keep their times, and
	// nothing is built again for them.
	changed, err := git(top, nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--diff-filter=d", backup.Tree, target.Tree)
	if err != nil {
		return backup, err
	}
	gone, err := git(top, nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--diff-filter=D", backup.Tree, target.Tree)
	if err != nil {
		return backup, err
	}
	tmp, err := os.CreateTemp("", "paddock-index-*")
	if err != nil {
		return backup, err
	}
	tmp.Close()
	os.Remove(tmp.Name())
	defer os.Remove(tmp.Name())
	env := []string{"GIT_INDEX_FILE=" + tmp.Name()}
	if _, err := git(top, env, "read-tree", target.Tree); err != nil {
		return backup, err
	}
	paths := strings.FieldsFunc(changed, func(r rune) bool { return r == 0 })
	for part := range slices.Chunk(paths, 200) { // a command line takes only so many
		if _, err := git(top, env, append([]string{"checkout-index", "-f", "--"}, part...)...); err != nil {
			return backup, err
		}
	}
	for _, rel := range strings.Split(gone, "\x00") {
		if rel == "" {
			continue
		}
		p := filepath.Join(top, filepath.FromSlash(rel))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return backup, err
		}
		// Drop directories left empty, up to the top.
		for d := filepath.Dir(p); d != top && strings.HasPrefix(d, top); d = filepath.Dir(d) {
			if os.Remove(d) != nil {
				break
			}
		}
	}
	return backup, nil
}
