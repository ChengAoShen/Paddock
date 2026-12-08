package providers

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/config"
)

// signIn writes the identity Claude Code keeps in home's state file (no
// token: none is needed to read who a home is).
func signIn(t *testing.T, home, account, email string) {
	t.Helper()
	b := `{"oauthAccount":{"accountUuid":"` + account + `","emailAddress":"` + email + `","organizationUuid":"org","organizationType":"claude_max"}}`
	if account == "" {
		b = `{}`
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

func labels(p *ClaudeProvider) []string {
	var out []string
	for _, a := range p.Accounts() {
		out = append(out, a.Label)
	}
	return out
}

// A /login in a home is followed: the account becomes the new one; a home
// signed in to an account an earlier home has is set aside, and comes back
// once it is an account of its own again.
func TestClaudeReread(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	signIn(t, a, "acct-1", "one@example.com")
	signIn(t, b, "acct-2", "two@example.com")
	self, _ := os.Executable()
	p, err := NewClaudeProvider(config.Provider{ID: "claude", Kind: "claude", Binary: self, Homes: []string{a, b}})
	if err != nil {
		t.Fatal(err)
	}
	if got := labels(p); len(got) != 2 || got[0] != "one@example.com" || got[1] != "two@example.com" {
		t.Fatalf("labels %v", got)
	}
	if p.Reread() {
		t.Fatal("nothing changed, yet Reread says so")
	}
	first := p.Accounts()[0]

	signIn(t, a, "acct-3", "three@example.com")
	if !p.Reread() {
		t.Fatal("a /login went unnoticed")
	}
	if got := labels(p); len(got) != 2 || got[0] != "three@example.com" {
		t.Fatalf("after /login: %v", got)
	}
	if p.Accounts()[0] == first {
		t.Fatal("another account kept the old one's state")
	}

	signIn(t, b, "acct-3", "three@example.com")
	p.Reread()
	if got := labels(p); len(got) != 1 || got[0] != "three@example.com" {
		t.Fatalf("duplicate kept: %v", got)
	}
	signIn(t, b, "acct-4", "four@example.com")
	p.Reread()
	if got := labels(p); len(got) != 2 || got[1] != "four@example.com" {
		t.Fatalf("set-aside home not back: %v", got)
	}

	signIn(t, b, "", "")
	p.Reread()
	if got := labels(p); len(got) != 1 {
		t.Fatalf("signed-out home kept: %v", got)
	}
	// An unreadable state file (being rewritten) leaves the account be.
	if err := os.WriteFile(filepath.Join(a, ".claude.json"), []byte(`{"oauthAc`), 0o600); err != nil {
		t.Fatal(err)
	}
	if p.Reread() || len(p.Accounts()) != 1 {
		t.Fatalf("a half-written state file changed the pool: %v", labels(p))
	}
	if p.OwnLogin(p.Accounts()[0].ID) {
		t.Fatal("a home of its own is not the default sign-in")
	}
}
