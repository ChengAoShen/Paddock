package worktree

import (
	"context"
	"path/filepath"
	"testing"
)

func TestNormalizeRemote(t *testing.T) {
	same := []string{
		"https://github.com/Acme/Repo.git",
		"https://user:tok@GitHub.com/Acme/Repo",
		"ssh://git@github.com:22/Acme/Repo.git",
		"git@github.com:Acme/Repo.git",
		"github.com:Acme/Repo/",
	}
	for _, u := range same {
		if got := NormalizeRemote(u); got != "github.com/Acme/Repo" {
			t.Errorf("%s -> %s", u, got)
		}
	}
	if got := NormalizeRemote("/srv/git/x.git"); got != "/srv/git/x" {
		t.Errorf("local path -> %s", got)
	}
	if got := NormalizeRemote("file:///srv/git/x.git"); got != "/srv/git/x" {
		t.Errorf("file URL -> %s", got)
	}
	if NormalizeRemote("") != "" {
		t.Error("empty")
	}
}

func TestMainRootRemoteClone(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(repo)
	if got, err := MainRoot(w.Path); err != nil || got != real {
		t.Fatalf("main root of the worktree: %q %v, want %q", got, err, real)
	}
	if RemoteURL(repo) != "" {
		t.Fatal("remote of a repository with none")
	}
	dest := filepath.Join(t.TempDir(), "clone")
	if err := Clone(context.Background(), repo, dest); err != nil {
		t.Fatal(err)
	}
	if RemoteURL(dest) != repo || !IsRepo(dest) {
		t.Fatalf("clone remote %q", RemoteURL(dest))
	}
	if err := Clone(context.Background(), filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("cloned nothing")
	}
}
