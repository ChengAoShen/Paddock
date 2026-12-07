package acp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MaxReadBytes caps fs/read_text_file: larger files must be read by line
// range.
const MaxReadBytes = 16 << 20

// Confine resolves path inside root, following symlinks, and refuses paths
// that leave it. ACP paths are absolute; relative ones are taken from root.
func Confine(root, path string) (string, error) {
	if root == "" {
		return "", errors.New("session has no working directory")
	}
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	r, _ = filepath.Abs(r)
	p := path
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	p = filepath.Clean(p)
	// Resolve the longest existing prefix so a symlink cannot point out,
	// then re-attach the part that does not exist yet.
	rest := ""
	cur := p
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			p = filepath.Join(real, rest)
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
	rel, err := filepath.Rel(r, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("path %s is outside the session directory %s", path, root)}
	}
	return p, nil
}

// readText reads path, optionally from 1-based line for limit lines.
func readText(root string, req ReadTextFileRequest) (string, error) {
	p, err := Confine(root, req.Path)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", &RPCError{Code: CodeNotFound, Message: "file not found: " + req.Path}
		}
		return "", err
	}
	if fi.IsDir() {
		return "", &RPCError{Code: CodeInvalidParams, Message: req.Path + " is a directory"}
	}
	if fi.Size() > MaxReadBytes && req.Line == nil && req.Limit == nil {
		return "", &RPCError{Code: CodeInvalidParams, Message: fmt.Sprintf("%s is %d bytes; read it by line range", req.Path, fi.Size())}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	s := string(b)
	if req.Line == nil && req.Limit == nil {
		return s, nil
	}
	lines := strings.SplitAfter(s, "\n")
	start := 0
	if req.Line != nil && *req.Line > 1 {
		start = min(*req.Line-1, len(lines))
	}
	end := len(lines)
	if req.Limit != nil && *req.Limit >= 0 {
		end = min(start+*req.Limit, end)
	}
	out := strings.Join(lines[start:end], "")
	if len(out) > MaxReadBytes {
		out = out[:MaxReadBytes]
	}
	return out, nil
}

// writeText writes content to path, creating parent directories and
// keeping an existing file's mode.
func writeText(root string, req WriteTextFileRequest) error {
	p, err := Confine(root, req.Path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		if fi.IsDir() {
			return &RPCError{Code: CodeInvalidParams, Message: req.Path + " is a directory"}
		}
		mode = fi.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(req.Content), mode)
}
