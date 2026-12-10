package agentd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A new project's folder goes under home (or a disk) only, where nothing
// is yet, git initialized when asked; a clone takes repository URLs only.
func TestMakeFolderIn(t *testing.T) {
	home := t.TempDir()
	r := Roots{Home: home}
	ctx := t.Context()
	p, err := MakeFolderIn(ctx, r, MakeFolderRequest{Path: "~/Projects/new-app"})
	if err != nil || p != filepath.Join(home, "Projects", "new-app") {
		t.Fatalf("made %q, %v", p, err)
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		t.Fatalf("no folder: %v", err)
	}
	if _, err := exec.LookPath("git"); err == nil {
		g, err := MakeFolderIn(ctx, r, MakeFolderRequest{Path: "with-git", Git: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(g, ".git")); err != nil {
			t.Fatalf("not a repository: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(p, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, req := range map[string]MakeFolderRequest{
		"not empty":   {Path: p},
		"outside":     {Path: filepath.Join(t.TempDir(), "elsewhere")},
		"protected":   {Path: "~/.ssh/new"},
		"no name":     {Path: "  "},
		"local clone": {Path: "c1", Clone: "/etc"},
		"ext clone":   {Path: "c2", Clone: "ext::sh -c touch% /tmp/pwned"},
		"option":      {Path: "c3", Clone: "--upload-pack=touch /tmp/x"},
	} {
		if _, err := MakeFolderIn(ctx, r, req); err == nil {
			t.Errorf("%s: made", name)
		}
	}
}
