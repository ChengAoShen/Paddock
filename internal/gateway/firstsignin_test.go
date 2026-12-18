package gateway

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/config"
	"paddock/internal/providers"
)

// The first Claude account signed in through Paddock on a new install (no
// provider of Claude ran at start: discovery found no sign-in) joins the
// pool at once; it used to ask for a restart (owner, test build, 12-18).
func TestFirstClaudeSignInNeedsNoRestart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", t.TempDir())
	// A sign-in through Paddock means Claude Code is installed; CI has none.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	oldPoll := pollJoined
	pollJoined = func(*Gateway, []providers.Provider) {} // no usage endpoint here
	t.Cleanup(func() { pollJoined = oldPoll })
	g, _ := newGateway(t, &config.Config{})
	if g.provider("claude") != nil {
		t.Fatal("a Claude provider with no sign-in on the machine")
	}
	dir := filepath.Join(home, "accounts", "claude", "20261218-074103")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	acct := `{"oauthAccount":{"accountUuid":"acct-1","emailAddress":"a@example.com","organizationUuid":"org","organizationType":"claude_team"}}`
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(acct), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"t","expiresAt":4102444800000}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	added, restart := g.addHome("claude", dir)
	if !added || restart {
		t.Fatalf("added %v restart %v", added, restart)
	}
	p := g.provider("claude")
	if p == nil || len(p.Accounts()) != 1 {
		t.Fatalf("pool after the first sign-in: %v", p)
	}
}
