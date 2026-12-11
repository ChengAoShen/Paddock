package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"paddock/internal/proc"
)

const previewPatchLimit = 128 << 10

var ErrCheckpointNotFound = errors.New("checkpoint not found")

type RewindPreview struct {
	Checkpoint   int          `json:"checkpoint"`
	Summary      string       `json:"summary"`
	Files        []RewindFile `json:"files"`
	TotalAdded   int          `json:"total_added"`
	TotalDeleted int          `json:"total_deleted"`
	Patch        string       `json:"patch"`
	Truncated    bool         `json:"truncated"`
}

type RewindFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary"`
}

// PreviewRestore describes the changes from the current working tree to checkpoint n.
func PreviewRestore(dir, session string, n int) (RewindPreview, error) {
	target, err := Get(dir, session, n)
	if err != nil {
		return RewindPreview{}, err
	}
	top, err := Root(dir)
	if err != nil {
		return RewindPreview{}, err
	}
	objects, err := git(top, nil, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return RewindPreview{}, err
	}
	temp, err := os.MkdirTemp("", "paddock-preview-*")
	if err != nil {
		return RewindPreview{}, err
	}
	defer os.RemoveAll(temp)
	if extra := os.Getenv("GIT_ALTERNATE_OBJECT_DIRECTORIES"); extra != "" {
		objects = strconv.Quote(objects) + string(os.PathListSeparator) + extra
	} else {
		objects = strconv.Quote(objects)
	}
	env := []string{"GIT_OBJECT_DIRECTORY=" + filepath.Join(temp, "objects"), "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects}
	if err := os.Mkdir(filepath.Join(temp, "objects"), 0700); err != nil {
		return RewindPreview{}, err
	}
	current, err := writeTree(top, env...)
	if err != nil {
		return RewindPreview{}, err
	}

	base := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames"}
	diff := func(flags ...string) []string {
		args := append([]string(nil), base...)
		args = append(args, flags...)
		return append(args, current, target.Tree, "--")
	}
	names, err := git(top, env, diff("--name-status", "-z")...)
	if err != nil {
		return RewindPreview{}, err
	}
	stats, err := git(top, env, diff("--numstat", "-z")...)
	if err != nil {
		return RewindPreview{}, err
	}
	out := RewindPreview{Checkpoint: n, Summary: target.Message, Files: []RewindFile{}}
	positions := make(map[string]int)
	statuses := map[string]string{"A": "added", "D": "deleted"}
	fields := strings.Split(strings.TrimSuffix(names, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status := statuses[fields[i]]
		if status == "" {
			status = "modified"
		}
		path := fields[i+1]
		positions[path] = len(out.Files)
		out.Files = append(out.Files, RewindFile{Path: path, Status: status})
	}
	for _, stat := range strings.Split(stats, "\x00") {
		fields := strings.SplitN(stat, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		i, ok := positions[fields[2]]
		if !ok {
			continue
		}
		f := &out.Files[i]
		f.Binary = fields[0] == "-"
		f.Added, _ = strconv.Atoi(fields[0])
		f.Deleted, _ = strconv.Atoi(fields[1])
		out.TotalAdded += f.Added
		out.TotalDeleted += f.Deleted
	}
	cmd := proc.Hide(exec.Command("git", append([]string{"-C", top}, diff("--patch")...)...))
	cmd.Env = append(os.Environ(), env...)
	var patch previewPatch
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &patch, &stderr
	if err := cmd.Run(); err != nil {
		return RewindPreview{}, fmt.Errorf("git diff: %w: %s", err, stderr.String())
	}
	out.Patch, out.Truncated = strings.ToValidUTF8(patch.buf.String(), "?"), patch.truncated
	return out, nil
}

type previewPatch struct {
	buf       bytes.Buffer
	truncated bool
}

func (p *previewPatch) Write(b []byte) (int, error) {
	n := min(len(b), previewPatchLimit-p.buf.Len())
	p.buf.Write(b[:n])
	p.truncated = p.truncated || n < len(b)
	return len(b), nil
}
