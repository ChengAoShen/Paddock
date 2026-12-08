package acp

import (
	"errors"
	"fmt"
	"testing"
)

func TestAccountRefusal(t *testing.T) {
	for _, s := range []string{
		"This session belongs to another account, so nothing was sent. Send a message to choose which account to use.",
		"Nothing was sent: this session can't continue on your current sign-in. To continue it here, sign in again with the account or API key it began with.",
		"Nothing was sent: this session's sign-in was replaced by one for a different or unknown organization. To continue, exit, then sign in again.",
	} {
		if !AccountRefusal(s) {
			t.Errorf("not a refusal: %q", s)
		}
		// an adapter wraps it in an error of its own words
		if k := ErrorKind(fmt.Errorf("acp error -32603: Internal error (%s)", s)); k != ErrorKindAccount {
			t.Errorf("wrapped %q: kind %q", s, k)
		}
	}
	for _, s := range []string{"rate limit reached", "Nothing was sent: the agent that spawned you is no longer running."} {
		if AccountRefusal(s) {
			t.Errorf("a refusal: %q", s)
		}
	}
	if k := ErrorKind(AccountError("refused")); k != ErrorKindAccount {
		t.Fatalf("kind %q", k)
	}
	if k := ErrorKind(errors.New("boom")); k != "" {
		t.Fatalf("kind %q", k)
	}
}
