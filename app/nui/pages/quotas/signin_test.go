package quotas

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// signSample is the sample whose sign-ins are watched: what was
// canceled, and, once a code is pasted, the account it signed in to in
// the pool; fail makes the paste fail the sign-in instead.
type signSample struct {
	*sample.Mock
	mu       sync.Mutex
	canceled []string
	done     bool
	fail     bool
	added    []string
}

func (s *signSample) CancelSignIn(ctx context.Context, id string) error {
	s.mu.Lock()
	s.canceled = append(s.canceled, id)
	s.mu.Unlock()
	return s.Mock.CancelSignIn(ctx, id)
}

func (s *signSample) PasteSignIn(ctx context.Context, id, text string) (*client.SignIn, error) {
	out, err := s.Mock.PasteSignIn(ctx, id, text)
	if err != nil {
		return out, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		out.State, out.User, out.Message = "failed", "", "The code was not accepted. Start again."
		return out, nil
	}
	s.done = true
	return out, nil
}

func (s *signSample) AddProvider(ctx context.Context, preset, plan, key string) (string, error) {
	s.mu.Lock()
	s.added = append(s.added, preset)
	s.mu.Unlock()
	return preset, nil
}

func (s *signSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if w == nil || !done {
		return w, err
	}
	cp := *w
	cp.Accounts = append(append([]client.Account(nil), w.Accounts...),
		client.Account{ID: "claude/you", Provider: "claude", Kind: "claude", Label: "you@example.com", Icon: "claude", Category: "subscription"})
	return &cp, err
}

func (s *signSample) canceledIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.canceled...)
}

// startClaude opens Add on src at Claude and signs in, until it waits.
func startClaude(t *testing.T, src *signSample) (*nui.App, *ui.Tester) {
	t.Helper()
	a, tt := joinedApp(t, src, "/quotas?add=claude")
	if !shows(tt, "Sign in") || !shows(tt, "Cancel") || shows(tt, "Done") {
		t.Fatalf("before the sign-in the foot is Sign in and Cancel: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Sign in")
	if !waits(tt) {
		t.Fatalf("not waiting: %q", tt.Texts())
	}
	return a, tt
}

// waits: the sheet waits for a sign-in.
func waits(tt *ui.Tester) bool { return shows(tt, "Waiting for the sign-in…") }

// shows: the last frame shows exactly s (HasText finds s inside others).
func shows(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

// Nothing chosen yet: the foot is Cancel alone.
func TestAddPickerOnlyCancel(t *testing.T) {
	a, tt := joinedApp(t, &signSample{Mock: sample.New(false)}, "/quotas?add=1")
	if !tt.HasText("Add a subscription or API key") || !tt.HasText("Cancel") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range []string{"Done", "Choose a provider", "Sign in", "Add"} {
		if shows(tt, s) {
			t.Errorf("%q in the picker", s)
		}
	}
	nuitest.Click(t, tt, "Cancel")
	nuitest.Settle(tt)
	if a.Router.Location() != "/quotas" {
		t.Fatalf("Cancel left %q", a.Router.Location())
	}
}

// While the browser has not come back the sheet stays: no Close button,
// a click outside does nothing, Escape asks first; Stop the sign-in goes
// back to before Sign in.
func TestAddWaitingCannotBeDismissed(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src)
	if shows(tt, "Close") || tt.Click("Close") == nil {
		t.Fatal("a Close button while waiting")
	}
	tt.ClickAt(ui.Point{X: 5, Y: 300})
	nuitest.Settle(tt)
	if !waits(tt) || a.Router.Location() != "/quotas?add=1" {
		t.Fatalf("a click outside closed it: %q", tt.Texts())
	}
	// the waiting button is no button
	if err := tt.Click("Waiting for the sign-in…"); err == nil {
		nuitest.Settle(tt)
	}
	if !waits(tt) {
		t.Fatal("the waiting button did something")
	}
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	if !tt.HasText("Stop the sign-in?") {
		t.Fatalf("Escape did not ask: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Keep waiting")
	nuitest.Settle(tt)
	if !waits(tt) || a.Router.Location() != "/quotas?add=1" {
		t.Fatalf("Keep waiting dropped it: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Stop the sign-in")
	nuitest.Settle(tt)
	if waits(tt) || !shows(tt, "Sign in") || a.Router.Location() != "/quotas?add=1" {
		t.Fatalf("Stop did not go back to before the sign-in: %q", tt.Texts())
	}
	frameUntil(t, tt, func() bool { return len(src.canceledIDs()) == 1 })
	if got := src.canceledIDs(); len(got) != 1 {
		t.Fatalf("canceled %q", got)
	}
}

// Cancel stops the sign-in and the sheet is back before it; Cancel again
// closes it.
func TestAddCancelStopsSignIn(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src)
	nuitest.Click(t, tt, "Cancel")
	nuitest.Settle(tt)
	if waits(tt) || !shows(tt, "Sign in") || !tt.HasText("Add a subscription or API key") {
		t.Fatalf("%q", tt.Texts())
	}
	frameUntil(t, tt, func() bool { return len(src.canceledIDs()) == 1 })
	if got := src.canceledIDs(); len(got) != 1 || !strings.HasPrefix(got[0], "sample-claude-") {
		t.Fatalf("canceled %q", got)
	}
	nuitest.Click(t, tt, "Cancel")
	nuitest.Settle(tt)
	if a.Router.Location() != "/quotas" || tt.HasText("Add a subscription or API key") {
		t.Fatalf("Cancel did not close: %s %q", a.Router.Location(), tt.Texts())
	}
}

// Done: the sheet closes by itself, the toast says who, and the page
// marks the new account's card.
func TestAddSignInDoneShowsCard(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src)
	nuitest.Click(t, tt, "Code or address")
	tt.Type("abc#xyz")
	nuitest.Click(t, tt, "Continue")
	frameUntil(t, tt, func() bool { return a.Router.Location() == "/quotas?account=claude/you" })
	if a.Router.Location() != "/quotas?account=claude/you" {
		t.Fatalf("the card is not shown: %s %q", a.Router.Location(), tt.Texts())
	}
	if tt.HasText("Add a subscription or API key") || !tt.HasText("Signed in: you@example.com") {
		t.Fatalf("%q", tt.Texts())
	}
}

// Failed: the reason in the sheet, Try again, and Cancel closes.
func TestAddSignInFailedRetry(t *testing.T) {
	src := &signSample{Mock: sample.New(false), fail: true}
	a, tt := startClaude(t, src)
	nuitest.Click(t, tt, "Code or address")
	tt.Type("abc#xyz")
	nuitest.Click(t, tt, "Continue")
	frameUntil(t, tt, func() bool { return tt.HasText("Try again") })
	if !tt.HasText("The code was not accepted. Start again.") || !tt.HasText("Try again") || tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("%q", tt.Texts())
	}
	if !shows(tt, "Close") {
		t.Fatalf("no Close button once it failed: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Cancel")
	nuitest.Settle(tt)
	if a.Router.Location() != "/quotas" {
		t.Fatalf("Cancel left %q", a.Router.Location())
	}
}

// Leaving the sheet by other navigation cancels the sign-in, with one
// toast.
func TestAddLeftCancelsSignIn(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src)
	a.Router.Push("/settings")
	frameUntil(t, tt, func() bool { return len(src.canceledIDs()) == 1 && !waits(tt) })
	nuitest.Settle(tt)
	if got := src.canceledIDs(); len(got) != 1 || waits(tt) || !tt.HasText("Sign-in canceled") {
		t.Fatalf("canceled %q waiting %v: %q", got, waits(tt), tt.Texts())
	}
}

// A key: Add stays off until there is one, works with a spinner, then
// the sheet closes by itself.
func TestAddKeyFlow(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := joinedApp(t, src, "/quotas?add=1")
	nuitest.Click(t, tt, "Choose a vendor", "DeepSeek")
	if !shows(tt, "Add") || !shows(tt, "Cancel") || shows(tt, "Add to the pool") || shows(tt, "Done") {
		t.Fatalf("the key's foot: %q", tt.Texts())
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "Add"); !ok || !b.Disabled {
		t.Fatal("Add can be pressed with no key")
	}
	nuitest.Click(t, tt, "API key")
	tt.Type("sk-test-123")
	nuitest.Settle(tt)
	clickIn(t, tt, "Add")
	frameUntil(t, tt, func() bool { return a.Router.Location() == "/quotas" })
	if !slices.Equal(src.added, []string{"deepseek"}) || tt.HasText("Add a subscription or API key") {
		t.Fatalf("added %v: %q", src.added, tt.Texts())
	}
	// opened again it is empty, and Cancel closes a key form
	a.Router.Push("/quotas?add=1")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Choose a vendor")
	nuitest.Click(t, tt, "Choose a vendor", "DeepSeek", "Cancel")
	if a.Router.Location() != "/quotas" {
		t.Fatalf("Cancel left %q", a.Router.Location())
	}
}
