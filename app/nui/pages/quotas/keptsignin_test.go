package quotas

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

func waitingSignIn(t *testing.T) *ui.Tester {
	t.Helper()
	tt := accountApp(t, "/quotas?add=1")
	addForm.vendor, addForm.way = "claude", "signin"
	addForm.sign = &client.SignIn{ID: "s1", Kind: "claude", State: "waiting", URL: "https://example.com/login"}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("no sign-in waiting: %q", tt.Texts())
	}
	return tt
}

// A click outside the dialog does not drop a sign-in being waited for.
func TestAddOutsideClickKeepsWaitingSignIn(t *testing.T) {
	tt := waitingSignIn(t)
	tt.ClickAt(5, 300)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Waiting for the sign-in…") || addForm.sign == nil {
		t.Fatalf("the dialog closed on a click outside: %q", tt.Texts())
	}
}

// Escape asks first; Keep waiting leaves the dialog, Stop the sign-in ends it.
func TestAddEscapeAsksWhileWaiting(t *testing.T) {
	tt := waitingSignIn(t)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Stop the sign-in?") {
		t.Fatalf("Escape did not ask: %q", tt.Texts())
	}
	if err := tt.Click("Keep waiting"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Waiting for the sign-in…") || addForm.sign == nil {
		t.Fatalf("Keep waiting dropped it: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Stop the sign-in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("Waiting for the sign-in…") || addForm.sign != nil {
		t.Fatalf("Stop did not end it: %q", tt.Texts())
	}
}

// Closed by its Close button, the sign-in is kept and the page offers the
// way back to it.
func TestAddClosedKeepsSignIn(t *testing.T) {
	tt := waitingSignIn(t)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if addForm.sign == nil || addForm.sign.State != "waiting" {
		t.Fatal("the waiting sign-in was dropped")
	}
	if !tt.HasText("A sign-in is still waiting") {
		t.Fatalf("no way back offered: %q", tt.Texts())
	}
	if err := tt.Click("Go back to it"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("the dialog did not come back to the sign-in: %q", tt.Texts())
	}
}
