package providers

import (
	"os"
	"path/filepath"
	"testing"
)

// After Paddock's home moved (0.0.8), a sign-in made before keeps its old
// path (the macOS keychain files a Claude Code sign-in under it) and is
// still Paddock's to remove; one made after is under the new home.
func TestManagedHomesAfterMove(t *testing.T) {
	user := t.TempDir()
	old, home := filepath.Join(user, ".config", "paddock"), filepath.Join(user, ".paddock")
	before := filepath.Join(home, "accounts", "claude", "1")
	after := filepath.Join(home, "accounts", "claude", "2")
	for _, d := range []string{before, after} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	rec := `{"from":"` + old + `","to":"` + home + `","id":"x","accounts":["claude/1"]}`
	if err := os.WriteFile(filepath.Join(home, "moved.json"), []byte(rec), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, old); err != nil {
		t.Fatal(err)
	}
	got := ManagedHomes(home, "claude")
	want := []string{filepath.Join(old, "accounts", "claude", "1"), after}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("managed %v, want %v", got, want)
	}
	for _, h := range want {
		if !IsManagedHome(home, h) {
			t.Fatalf("%s is not Paddock's", h)
		}
	}
	if IsManagedHome(home, filepath.Join(user, ".claude")) {
		t.Fatal("the user's own home is Paddock's")
	}
}
