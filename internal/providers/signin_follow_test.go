package providers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/pool"
)

// A sign-in to another account is followed by a look at the state file
// alone; nothing written, nothing read.
func TestClaudeFollowSignIn(t *testing.T) {
	a := t.TempDir()
	signIn(t, a, "acct-1", "one@example.com")
	p := claudeProvider(t, a)
	p.FollowSignIn()
	if moved, changed := p.FollowSignIn(); moved || changed {
		t.Fatalf("nothing written: moved %v changed %v", moved, changed)
	}
	signIn(t, a, "acct-22", "two@example.com")
	if moved, changed := p.FollowSignIn(); !moved || !changed {
		t.Fatalf("a sign-in: moved %v changed %v", moved, changed)
	}
	if got := labels(p); len(got) != 1 || got[0] != "two@example.com" {
		t.Fatalf("accounts %v", got)
	}
	// Claude Code writes the file as it runs: the same person, no change.
	now := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(a, ".claude.json"), now, now); err != nil {
		t.Fatal(err)
	}
	if moved, changed := p.FollowSignIn(); !moved || changed {
		t.Fatalf("written, same person: moved %v changed %v", moved, changed)
	}
}

// A refused sign-in is said until it works again: a usage read that finds
// the token only expired does not take the words back.
func TestClaudeSignInRefusedStays(t *testing.T) {
	a := t.TempDir()
	signIn(t, a, "acct-1", "one@example.com")
	expired := `{"claudeAiOauth":{"accessToken":"x","expiresAt":1000}}`
	if err := os.WriteFile(filepath.Join(a, ".credentials.json"), []byte(expired), 0o600); err != nil {
		t.Fatal(err)
	}
	p := claudeProvider(t, a)
	acc := p.Accounts()[0]
	if acc.Auth.Refresh(context.Background()) == nil {
		t.Fatal("refused, yet said to be renewed")
	}
	acc.State.Fail(pool.FailAuth, time.Time{})
	_ = p.PollUsage(context.Background())
	if e := acc.State.Snapshot().QuotaError; !strings.HasPrefix(e, ClaudeSignInRefused) {
		t.Fatalf("said %q", e)
	}
	acc.State.SignInWorks()
	if s := acc.State.Snapshot(); s.RestWhy != "" {
		t.Fatalf("still resting: %+v", s)
	}
}

// Every subscription read from a program's sign-in is followed.
func TestSignInsFollowed(t *testing.T) {
	st := signInStamps{}
	f := filepath.Join(t.TempDir(), "auth.json")
	if !st.moved(f) || st.moved(f) {
		t.Fatal("a file not there: looked at once, then still")
	}
	if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !st.moved(f) || st.moved(f) {
		t.Fatal("written once, told once")
	}
	for _, p := range []any{&CodexProvider{}, &GoogleProvider{}, &GrokProvider{}, &ClaudeProvider{}} {
		if _, ok := p.(interface{ FollowSignIn() (bool, bool) }); !ok {
			t.Errorf("%T does not follow a sign-in", p)
		}
	}
}
