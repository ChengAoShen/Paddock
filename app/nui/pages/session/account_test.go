package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A session Claude Code refused for the sign-in shows why and the ways
// on; the message stays queued; Retry lets it go; a copy is a new session.
func TestSignInHold(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	if err := m.HoldSignIn("a-lead", client.SignInHold{Refused: true, StartedAs: "alice@example.com", Now: "bob@example.com", Held: true, Prompt: "q-held"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"This conversation began on another Claude account", "Continue in a copy", "Retry",
		"Or sign in to alice@example.com again (run claude, then /login), and press Retry."} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Resume queue") {
		t.Error("the plain paused-queue row shows too")
	}
	if d := detail(t, m, "a-lead"); len(d.Queue) == 0 || d.Queue[0].ID != "q-held" {
		t.Fatalf("the message is not kept: %+v", d.Queue)
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if d := detail(t, m, "a-lead"); d.SignIn != nil {
		t.Fatalf("still held after Retry: %+v", d.SignIn)
	}
	if tt.HasText("This conversation began on another Claude account") {
		t.Error("the card stays after Retry")
	}

	// Continue in a copy: a new session.
	a, m = newApp(t, "/session/a-lead", false)
	if err := m.HoldSignIn("a-lead", client.SignInHold{StartedAs: "alice@example.com", Now: "bob@example.com", Held: true}); err != nil {
		t.Fatal(err)
	}
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Continue in a copy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") || p == "/session/a-lead" {
		t.Fatalf("path %q after Continue in a copy", p)
	}
}

// The header's tooltip names who the session began as, and who is
// signed in now.
func TestSignInTip(t *testing.T) {
	tip := signInTip("Quota pool", client.Agent{StartedAs: "alice@example.com", SignedInAs: "bob@example.com"})
	if !strings.Contains(tip, "Started as alice@example.com") || !strings.Contains(tip, "Now signed in as bob@example.com") {
		t.Fatalf("tip %q", tip)
	}
}
