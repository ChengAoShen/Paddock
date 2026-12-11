package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewRestore(t *testing.T) {
	dir := newRepo(t)
	write(t, filepath.Join(dir, "removed.txt"), "restore me\n")
	target, _, err := Snapshot(dir, "preview", "before edits")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "a.txt"), strings.Repeat("change\n", 30000))
	run(t, dir, "add", "a.txt")
	write(t, filepath.Join(dir, "new\tname.txt"), "delete me\n")
	write(t, filepath.Join(dir, "binary"), "\x00\xff")
	if err := os.Remove(filepath.Join(dir, "removed.txt")); err != nil {
		t.Fatal(err)
	}
	paths := []string{"a.txt", "new\tname.txt", "binary", "removed.txt", ".git/index", ".git/HEAD"}
	before := make(map[string]string)
	for _, path := range paths {
		before[path] = read(t, filepath.Join(dir, path))
	}
	out, err := PreviewRestore(dir, "preview", target.N)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]RewindFile{
		"a.txt":         {Path: "a.txt", Status: "modified", Added: 1, Deleted: 30000},
		"removed.txt":   {Path: "removed.txt", Status: "added", Added: 1},
		"new\tname.txt": {Path: "new\tname.txt", Status: "deleted", Deleted: 1},
		"binary":        {Path: "binary", Status: "deleted", Binary: true},
	}
	if out.Checkpoint != target.N || out.Summary != target.Message || len(out.Files) != len(want) || out.TotalAdded != 2 || out.TotalDeleted != 30001 || !out.Truncated || len(out.Patch) != previewPatchLimit || !strings.Contains(out.Patch, "-change\n") {
		t.Fatalf("unexpected preview: %+v, patch size %d", out.Files, len(out.Patch))
	}
	for _, file := range out.Files {
		if file != want[file.Path] {
			t.Errorf("unexpected file %+v", file)
		}
	}
	if _, err := PreviewRestore(dir, "preview", 999); !errors.Is(err, ErrCheckpointNotFound) {
		t.Fatalf("missing checkpoint: %v", err)
	}
	for _, path := range paths {
		if got := read(t, filepath.Join(dir, path)); got != before[path] {
			t.Errorf("preview changed %q", path)
		}
	}
}
