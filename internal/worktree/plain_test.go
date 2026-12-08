package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFilesOfAPlainFolder(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a.txt", "src/b.go", ".hidden", "node_modules/x/y.js", ".git2/z"} {
		p := filepath.Join(dir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	got, err := Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"a.txt", "src/b.go"}) {
		t.Fatalf("files %v", got)
	}
}
