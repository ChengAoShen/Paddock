package worktree

import (
	"path/filepath"
	"testing"
)

func TestBranchSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Fix the login bug":         "fix-the-login-bug",
		"Don't break  Café/menus!!": "dont-break-caf-menus",
		"修复登录问题":                    "",
		"修复 login 页面 v2":            "login-v2",
		"":                          "",
		"a very long title that keeps going well past the limit of forty": "a-very-long-title-that-keeps-going-well",
	} {
		if got := BranchSlug(in); got != want {
			t.Errorf("BranchSlug(%q) = %q, want %q", in, got, want)
		}
		if got := BranchSlug(in); len(got) > slugMax {
			t.Errorf("BranchSlug(%q) too long: %q", in, got)
		}
	}
}

func TestBranchFor(t *testing.T) {
	if got := BranchFor("Worker 2: fix tests", "a1b2c3d4e5f6"); got != "paddock/worker-2-fix-tests-a1b2c3" {
		t.Errorf("got %q", got)
	}
	if got := BranchFor("修复测试", "a1b2c3d4e5f6"); got != "paddock/a1b2c3" {
		t.Errorf("Chinese: got %q", got)
	}
}

func TestCreateNamesBranchFromTask(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "a1b2c3d4e5f6", UseHint: true, Hint: "Add dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Branch != "paddock/add-dark-mode-a1b2c3" || filepath.Base(w.Path) != "a1b2c3d4e5f6" || !w.Paddock {
		t.Fatalf("got %+v", w)
	}
	// Another session whose id starts the same gets its whole id.
	w2, err := Create(CreateOptions{Repo: repo, Name: "a1b2c3ffffff", UseHint: true, Hint: "Add dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if w2.Branch != "paddock/add-dark-mode-a1b2c3ffffff" {
		t.Fatalf("collision: got %q", w2.Branch)
	}
	// Without a hint the old name stays.
	w3, err := Create(CreateOptions{Repo: repo, Name: "old1"})
	if err != nil {
		t.Fatal(err)
	}
	if w3.Branch != "paddock/old1" {
		t.Fatalf("no hint: got %q", w3.Branch)
	}
}
