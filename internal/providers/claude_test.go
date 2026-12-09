package providers

import (
	"os"
	"path/filepath"
	"slices"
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

func claudeProvider(t *testing.T, homes ...string) *ClaudeProvider {
	t.Helper()
	self, _ := os.Executable()
	p, err := NewClaudeProvider(config.Provider{ID: "claude", Kind: "claude", Binary: self, Homes: homes})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func byLabel(p *ClaudeProvider, label string) *Account {
	for _, a := range p.Accounts() {
		if a.Label == label {
			return a
		}
	}
	return nil
}

// A /login in a home is followed: the home moves to the new account, and
// the one before leaves the pool with its state, which it has again when
// it comes back. A home signed in as an account another home has adds a
// home to that account.
func TestClaudeReread(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	signIn(t, a, "acct-1", "one@example.com")
	signIn(t, b, "acct-2", "two@example.com")
	p := claudeProvider(t, a, b)
	if got := labels(p); len(got) != 2 || got[0] != "one@example.com" || got[1] != "two@example.com" {
		t.Fatalf("labels %v", got)
	}
	if p.Reread() {
		t.Fatal("nothing changed, yet Reread says so")
	}
	first := p.Accounts()[0]
	first.State.Count(10, 1)

	signIn(t, a, "acct-3", "three@example.com")
	if !p.Reread() {
		t.Fatal("a /login went unnoticed")
	}
	if got := labels(p); len(got) != 2 || got[0] != "two@example.com" || got[1] != "three@example.com" {
		t.Fatalf("after /login: %v", got)
	}
	if three := byLabel(p, "three@example.com"); three.ID == first.ID || three.State.Snapshot().Requests != 0 {
		t.Fatal("another person got the one before's id or state")
	}

	signIn(t, b, "acct-3", "three@example.com")
	p.Reread()
	if got := labels(p); len(got) != 1 || got[0] != "three@example.com" {
		t.Fatalf("one person twice: %v", got)
	}
	if hs := p.AccountHomes(p.Accounts()[0].ID); len(hs) != 2 {
		t.Fatalf("homes %v", hs)
	}
	signIn(t, b, "acct-1", "one@example.com")
	p.Reread()
	back := byLabel(p, "one@example.com")
	if back != first || back.State.Snapshot().Requests != 1 {
		t.Fatal("an account back in the pool lost its state")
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

// R1 of 0.0.7, as found on the owner's Hub: the default home (the user's
// own Claude Code login) and a home Paddock made were both signed in as
// one person. Before, that was two ids, and a /login in the default home
// kept its id for another person. Now: one account with two homes, whose
// requests run in Paddock's home; the default home's /login moves only
// the default home, and says who left.
func TestClaudeOnePersonTwoHomes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(home, ".claude")
	os.MkdirAll(own, 0o700)
	// Claude Code's default home keeps its state file beside the folder.
	ownSignIn := func(account, email string) { signIn(t, home, account, email) }
	ownSignIn("acct-a", "a@example.com")
	made := filepath.Join(home, "paddock", "accounts", "claude", "1")
	other := filepath.Join(home, "paddock", "accounts", "claude", "2")
	os.MkdirAll(made, 0o700)
	os.MkdirAll(other, 0o700)
	signIn(t, made, "acct-b", "b@example.com")
	signIn(t, other, "acct-dev", "dev@example.com")

	p := claudeProvider(t, "", made, other)
	if got := labels(p); len(got) != 3 {
		t.Fatalf("labels %v", got)
	}
	a := byLabel(p, "a@example.com")
	if !p.OwnLogin(a.ID) || p.OwnLogin(byLabel(p, "b@example.com").ID) {
		t.Fatal("the own login is not told apart")
	}
	if o, ok := p.OwnHome(); !ok || o.Account != a.ID || !o.Pooled || o.Was != "" {
		t.Fatalf("own %+v", o)
	}
	a.State.Count(5, 5)

	// The owner signs Claude Code in as b.
	ownSignIn("acct-b", "b@example.com")
	if !p.Reread() {
		t.Fatal("the own login's change went unnoticed")
	}
	if got := labels(p); len(got) != 2 || slices.Contains(got, "a@example.com") {
		t.Fatalf("after the own /login: %v", got)
	}
	b := byLabel(p, "b@example.com")
	if hs := p.AccountHomes(b.ID); len(hs) != 2 || hs[0] != made || hs[1] != "" {
		t.Fatalf("b's homes %q", hs)
	}
	if p.AccountHome(b.ID) != made {
		t.Fatal("requests do not run in Paddock's own home")
	}
	if !p.OwnLogin(b.ID) || b.State.Snapshot().Requests != 0 {
		t.Fatal("b is not the own login now, or got a's state")
	}
	o, _ := p.OwnHome()
	if o.Account != b.ID || o.Label != "b@example.com" || o.Was != "a@example.com" || o.Changed.IsZero() {
		t.Fatalf("own after change %+v", o)
	}
	// Ids are of who, not where: b's is the same from any home.
	if b.ID != AccountID("claude", "acct-b\x00org") {
		t.Fatal("id not made of the identity")
	}
	if l := b.Legacy(); len(l) != 2 || l[0] != claudeLegacyID(made) || l[1] != claudeLegacyID("") {
		t.Fatalf("legacy %v", l)
	}

	// Kept out of the pool: b stays through Paddock's home, not as own.
	p.SetOwnPooled(false)
	if p.OwnLogin(b.ID) || len(p.AccountHomes(b.ID)) != 1 || len(p.Accounts()) != 2 {
		t.Fatalf("own kept out: %v", labels(p))
	}
	if o, _ := p.OwnHome(); o.Pooled {
		t.Fatal("own says pooled")
	}
	// Removing b lets go of Paddock's home; out of the pool, the own one
	// does not keep it.
	if h, ok := p.RemoveAccount(b.ID); !ok || h != made {
		t.Fatalf("remove %q %v", h, ok)
	}
	if got := labels(p); len(got) != 1 || got[0] != "dev@example.com" {
		t.Fatalf("after remove: %v", got)
	}
	p.SetOwnPooled(true)
	if got := labels(p); len(got) != 2 || !p.OwnLogin(byLabel(p, "b@example.com").ID) {
		t.Fatalf("own back in: %v", got)
	}

	// A change while Paddock was not running: the saved own sign-in was a.
	q := claudeProvider(t, "", other)
	q.RestoreOwn(OwnHome{Home: "", Account: a.ID, Label: "a@example.com"})
	if o, _ := q.OwnHome(); o.Was != "a@example.com" || o.Account != b.ID {
		t.Fatalf("restored own %+v", o)
	}
	q2 := claudeProvider(t, "", other)
	q2.RestoreOwn(OwnHome{Home: "", Account: b.ID, Label: "b@example.com"})
	if o, _ := q2.OwnHome(); o.Was != "" {
		t.Fatalf("no change, yet %+v", o)
	}
}

// Codex: one person at two homes is one account; a `codex login` as
// someone else in a home moves the home, and the old account's sign-in
// is not used for the new person (reload refuses).
func TestCodexPersonFollowsHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(root, "own"))
	own := filepath.Join(root, "own")
	made := filepath.Join(root, "accounts", "codex", "1")
	codexHome(t, own, "a@example.com", "acct-a")
	codexHome(t, made, "a@example.com", "acct-a")
	p, err := NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: []string{own, made}})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Accounts()); n != 1 {
		t.Fatalf("%d accounts for one person", n)
	}
	a := p.Accounts()[0]
	if p.AccountHome(a.ID) != made || !p.OwnLogin(a.ID) {
		t.Fatalf("home %q own %v", p.AccountHome(a.ID), p.OwnLogin(a.ID))
	}
	oldAuth := p.auths[own]
	codexHome(t, own, "b@example.com", "acct-b")
	if err := oldAuth.reload(); err != errOtherAccount {
		t.Fatalf("reload of another person's sign-in: %v", err)
	}
	if !p.Reread() || len(p.Accounts()) != 2 {
		t.Fatalf("after codex login: %d accounts", len(p.Accounts()))
	}
	if p.OwnLogin(a.ID) || len(p.AccountHomes(a.ID)) != 1 {
		t.Fatal("a kept the own home")
	}
	if o, _ := p.OwnHome(); o.Label != "b@example.com" || o.Was != "a@example.com" {
		t.Fatalf("own %+v", o)
	}
}
