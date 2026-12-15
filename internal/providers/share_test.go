package providers

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestShareHistoryLinksAndSetsAside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	root := t.TempDir()
	own, home := filepath.Join(root, "own"), filepath.Join(root, "acct")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(own, "projects", "p"), 0o700))
	must(os.WriteFile(filepath.Join(own, "projects", "p", "a.jsonl"), []byte("x"), 0o600))
	must(os.MkdirAll(filepath.Join(own, "skills"), 0o700))
	must(os.WriteFile(filepath.Join(own, "settings.json"), []byte(`{"model":"opus"}`), 0o600))
	must(os.WriteFile(filepath.Join(own, "CLAUDE.md"), []byte("mine"), 0o600))
	// what the account home held: the gateway's own runs, a sign-in's theme
	must(os.MkdirAll(filepath.Join(home, "projects", "tmp"), 0o700))
	must(os.WriteFile(filepath.Join(home, "projects", "tmp", "b.jsonl"), []byte("y"), 0o600))
	must(os.MkdirAll(filepath.Join(home, "todos"), 0o700))
	must(os.WriteFile(filepath.Join(home, "history.jsonl"), []byte("old\n"), 0o600))
	must(os.WriteFile(filepath.Join(home, "settings.json"), []byte("{\n  \"theme\": \"auto\"\n}\n"), 0o600))

	must(ShareHistory("claude", home, own))
	if !HistoryShared("claude", home, own) {
		t.Fatal("not shared")
	}
	if b, err := os.ReadFile(filepath.Join(home, "projects", "p", "a.jsonl")); err != nil || string(b) != "x" {
		t.Fatalf("the own transcript is not reached through the account: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(own, "projects", "tmp", "b.jsonl")); err != nil || string(b) != "y" {
		t.Fatalf("the account's own runs were not merged into the own home: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, "projects"+asideSuffix)); err == nil {
		t.Fatal("nothing differed, yet a folder was set aside")
	}
	if !linksTo(filepath.Join(home, "skills"), filepath.Join(own, "skills")) {
		t.Fatal("skills not linked")
	}
	if b, _ := os.ReadFile(filepath.Join(home, "settings.json")); string(b) != `{"model":"opus"}` {
		t.Fatalf("settings: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "CLAUDE.md")); string(b) != "@"+filepath.ToSlash(filepath.Join(own, "CLAUDE.md"))+"\n" {
		t.Fatalf("CLAUDE.md: %q", b)
	}
	// Claude Code's prompt history stays the home's own file
	if st, err := os.Lstat(filepath.Join(home, "history.jsonl")); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("history should stay a file of the home's: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "history.jsonl")); string(b) != "old\n" {
		t.Fatalf("history: %q", b)
	}
	// a new transcript written through the account shows in the own home
	must(os.WriteFile(filepath.Join(home, "projects", "p", "c.jsonl"), []byte("z"), 0o600))
	if _, err := os.Stat(filepath.Join(own, "projects", "p", "c.jsonl")); err != nil {
		t.Fatal(err)
	}
	// again: nothing changes
	must(ShareHistory("claude", home, own))
	if _, err := os.Stat(filepath.Join(home, "projects"+asideSuffix+"-x")); err == nil {
		t.Fatal("unexpected")
	}
}

func TestShareHistoryCodexCopiesConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	root := t.TempDir()
	own, home := filepath.Join(root, "own"), filepath.Join(root, "acct")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "config.toml"), []byte("model = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ShareHistory("codex", home, own); err != nil {
		t.Fatal(err)
	}
	if !HistoryShared("codex", home, own) {
		t.Fatal("not shared")
	}
	st, err := os.Lstat(filepath.Join(home, "config.toml"))
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("config.toml should be a copy: %v", err)
	}
	if ShareHistory("other", home, own) != nil || ShareHistory("claude", own, own) != nil {
		t.Fatal("no-ops failed")
	}
}
