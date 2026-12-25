package quotas

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// expiredClaude is the sample with the Claude account's sign-in expired
// past renewing.
type expiredClaude struct{ *sample.Mock }

func (s expiredClaude) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Accounts = append([]client.Account(nil), w.Accounts...)
	for i := range cp.Accounts {
		if cp.Accounts[i].ID == "claude/max" {
			cp.Accounts[i].Error = "Claude sign-in expired (Claude Code renews it on its next run)"
		}
	}
	return &cp, err
}

// A Claude card whose sign-in cannot be renewed has Sign in again, which
// opens the Subscriptions sign-in for Claude; the other cards have none.
func TestSignInAgain(t *testing.T) {
	_, tt := joinedApp(t, expiredClaude{sample.New(false)}, "/quotas")
	if tt.HasText("Sign in again") {
		t.Fatal("Sign in again on the card: it is in the account's details")
	}
	openDetail(t, tt, "Claude Max")
	if !tt.HasText("Sign in again") {
		t.Fatalf("no button: %q", tt.Texts())
	}
	if tt.HasText("Run claude") || tt.HasText("Claude Code renews it") {
		t.Fatalf("the card tells to run a command: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Sign in again")
	nuitest.Settle(tt)
	if !tt.HasText("Add a subscription or API key") {
		t.Fatalf("no sign-in sheet: %q", tt.Texts())
	}
	nuitest.Want(t, tt, "Claude / Anthropic", "Sign in with an account")
}

// No button on a healthy sample.
func TestNoSignInAgainWhenFine(t *testing.T) {
	_, tt := joinedApp(t, sample.New(false), "/quotas")
	if tt.HasText("Sign in again") {
		t.Fatal("a card without a problem offers Sign in again")
	}
}
