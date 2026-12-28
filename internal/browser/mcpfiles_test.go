package browser

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMCPFiles(t *testing.T) {
	cwd := t.TempDir()
	dir := filepath.Join(cwd, mcpFilesDir)
	put := func(name string, age time.Duration) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	names := func() (out []string) {
		l, _ := os.ReadDir(dir)
		for _, e := range l {
			out = append(out, e.Name())
		}
		return out
	}

	newMCPFiles(cwd).done() // no call: nothing made
	if names() != nil {
		t.Fatalf("made %q with no call", names())
	}

	f := newMCPFiles(cwd)
	f.use()
	if got := names(); !slices.Equal(got, []string{".gitignore"}) {
		t.Fatalf("after the first call: %q", got)
	}
	put("page-1.yml", 0)
	put("console-1.log", 0)
	f.done()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("left behind: %q", names())
	}

	// What a killed session left goes; a screenshot, and a file that is
	// not Playwright's, stay.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put("page-old.yml", 48*time.Hour)
	put("page-hour.yml", time.Hour)
	put("page-1.png", 48*time.Hour)
	put("notes.yml", 48*time.Hour)
	f = newMCPFiles(cwd)
	f.use()
	f.done()
	if got := names(); !slices.Equal(got, []string{".gitignore", "notes.yml", "page-1.png", "page-hour.yml"}) {
		t.Fatalf("left %q", got)
	}
}
