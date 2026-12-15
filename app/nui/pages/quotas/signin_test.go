package quotas

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// signSample is the sample whose sign-ins are watched: what was
// canceled, and, once a code is pasted, the account it signed in to in
// the pool; fail makes the paste fail the sign-in instead.
type signSample struct {
	hold chan struct{} // AddProvider waits for it (nil: a short sleep)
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
	// It answers when the test lets it (a sleep was over before a slow
	// frame looked: "not checking" under load).
	if hold := s.hold; hold != nil {
		select {
		case <-hold:
		case <-time.After(10 * time.Second):
		}
	} else {
		time.Sleep(50 * time.Millisecond)
	}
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

// startClaude opens Add on src, picks Claude and signs in, until it
// waits.
func startClaude(t *testing.T, src *signSample, poll ...time.Duration) (*nui.App, *ui.Tester) {
	t.Helper()
	a, tt := joinedApp(t, src, "/quotas?add=1")
	if len(poll) != 0 {
		pageStateOf(a).signInPoll = poll[0]
	}
	pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "claude", "signin"
	tt.Frame()
	if !shows(tt, "Sign in") || !shows(tt, "Cancel") || shows(tt, "Done") {
		t.Fatalf("before the sign-in the foot is Sign in and Cancel: %q", tt.Texts())
	}
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frameUntil(t, tt, func() bool { return signWaiting(a) })
	tt.Frame()
	if !signWaiting(a) || !tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("not waiting: %q", tt.Texts())
	}
	return a, tt
}

// shows: the last frame shows exactly s (HasText finds s inside others).
func shows(tt *ui.Tester, s string) bool {
	for _, x := range tt.Texts() {
		if x == s {
			return true
		}
	}
	return false
}

// presetsLoaded waits for the key presets, read in the background.
func presetsLoaded(a *nui.App, t *testing.T, tt *ui.Tester) {
	t.Helper()
	frameUntil(t, tt, func() bool { return len(pageStateOf(a).addForm.presets) > 0 })
	frames(tt, 2)
}

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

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
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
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
	tt.ClickAt(5, 300)
	frames(tt, 2)
	if !signWaiting(a) || a.Router.Location() != "/quotas?add=1" {
		t.Fatalf("a click outside closed it: %q", tt.Texts())
	}
	// the waiting button is no button
	if err := tt.Click("Waiting for the sign-in…"); err == nil {
		frames(tt, 2)
	}
	if !signWaiting(a) {
		t.Fatal("the waiting button did something")
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)
	if !tt.HasText("Stop the sign-in?") {
		t.Fatalf("Escape did not ask: %q", tt.Texts())
	}
	if err := tt.Click("Keep waiting"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !signWaiting(a) || a.Router.Location() != "/quotas?add=1" {
		t.Fatalf("Keep waiting dropped it: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)
	if err := tt.Click("Stop the sign-in"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if signWaiting(a) || !shows(tt, "Sign in") || a.Router.Location() != "/quotas?add=1" {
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
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if signWaiting(a) || !shows(tt, "Sign in") || !tt.HasText("Add a subscription or API key") {
		t.Fatalf("%q", tt.Texts())
	}
	frameUntil(t, tt, func() bool { return len(src.canceledIDs()) == 1 })
	if got := src.canceledIDs(); len(got) != 1 || !strings.HasPrefix(got[0], "sample-claude-") {
		t.Fatalf("canceled %q", got)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.Router.Location() != "/quotas" || tt.HasText("Add a subscription or API key") {
		t.Fatalf("Cancel did not close: %s %q", a.Router.Location(), tt.Texts())
	}
}

// Done: the sheet closes by itself, the toast says who, and the page
// marks the new account's card.
func TestAddSignInDoneShowsCard(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src)
	if err := tt.Click("Code or address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("abc#xyz")
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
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
	if err := tt.Click("Code or address"); err != nil {
		t.Fatal(err)
	}
	tt.Type("abc#xyz")
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, tt, func() bool { return tt.HasText("Try again") })
	if !tt.HasText("The code was not accepted. Start again.") || !tt.HasText("Try again") || tt.HasText("Waiting for the sign-in…") {
		t.Fatalf("%q", tt.Texts())
	}
	if !shows(tt, "Close") {
		t.Fatalf("no Close button once it failed: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.Router.Location() != "/quotas" {
		t.Fatalf("Cancel left %q", a.Router.Location())
	}
}

// Leaving the sheet by other navigation cancels the sign-in, with one
// toast.
func TestAddLeftCancelsSignIn(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := startClaude(t, src, 20*time.Millisecond)
	a.Router.Push("/board")
	frameUntil(t, tt, func() bool { return len(src.canceledIDs()) == 1 && !signWaiting(a) })
	tt.Frame()
	if got := src.canceledIDs(); len(got) != 1 || signWaiting(a) || !tt.HasText("Sign-in canceled") {
		t.Fatalf("canceled %q waiting %v: %q", got, signWaiting(a), tt.Texts())
	}
}

// A key: Add stays off until there is one, works with a spinner, then
// the sheet closes by itself.
func TestAddKeyFlow(t *testing.T) {
	src := &signSample{Mock: sample.New(false)}
	a, tt := joinedApp(t, src, "/quotas?add=1")
	pageStateOf(a).addForm.vendor = "deepseek"
	presetsLoaded(a, t, tt)
	if !shows(tt, "Add") || !shows(tt, "Cancel") || shows(tt, "Add to the pool") || shows(tt, "Done") {
		t.Fatalf("the key's foot: %q", tt.Texts())
	}
	_ = tt.Click("Add")
	frames(tt, 3)
	if len(src.added) != 0 || pageStateOf(a).addForm.busy {
		t.Fatal("Add worked with no key")
	}
	pageStateOf(a).addForm.key = "sk-test-123"
	tt.Frame()
	hold := make(chan struct{})
	src.hold = hold
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	if !pageStateOf(a).addForm.busy {
		t.Fatal("not checking")
	}
	close(hold)
	frameUntil(t, tt, func() bool { return a.Router.Location() == "/quotas" })
	frames(tt, 2)
	src.mu.Lock()
	got := append([]string(nil), src.added...)
	src.mu.Unlock()
	if len(got) != 1 || got[0] != "deepseek" || pageStateOf(a).addForm.key != "" || tt.HasText("Add a subscription or API key") {
		t.Fatalf("added %v: %q", got, tt.Texts())
	}
	// and Cancel closes a key form
	a.Router.Push("/quotas?add=1")
	tt.Frame()
	pageStateOf(a).addForm.vendor = "deepseek"
	presetsLoaded(a, t, tt)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.Router.Location() != "/quotas" {
		t.Fatalf("Cancel left %q", a.Router.Location())
	}
}
