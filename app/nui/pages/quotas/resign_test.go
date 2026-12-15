package quotas

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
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
	a, tt := joinedApp(t, expiredClaude{sample.New(false)}, "/quotas")
	if tt.HasText("Sign in again") {
		t.Fatal("Sign in again on the card: it is in the account's details")
	}
	openDetail(a, tt, "claude/max")
	if !tt.HasText("Sign in again") {
		t.Fatalf("no button: %q", tt.Texts())
	}
	if tt.HasText("Run claude") || tt.HasText("Claude Code renews it") {
		t.Fatalf("the card tells to run a command: %q", tt.Texts())
	}
	if err := tt.Click("Sign in again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") {
		t.Fatalf("no sign-in sheet: %q", tt.Texts())
	}
	if pageStateOf(a).addForm.vendor != "claude" || pageStateOf(a).addForm.way != "signin" {
		t.Fatalf("sheet at %q/%q", pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way)
	}
}

// No button on a healthy sample.
func TestNoSignInAgainWhenFine(t *testing.T) {
	_, tt := joinedApp(t, sample.New(false), "/quotas")
	if tt.HasText("Sign in again") {
		t.Fatal("a card without a problem offers Sign in again")
	}
}

// TestSignInAgainShots renders an expired Claude account's details to
// PNGs, in both languages: SUBS_SHOTS=<dir>.
func TestSignInAgainShots(t *testing.T) {
	dir := os.Getenv("SUBS_SHOTS")
	if dir == "" {
		t.Skip("SUBS_SHOTS not set")
	}
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			client.SetLanguage(lang, false)
			t.Cleanup(func() { client.SetLanguage("en", false) })
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			b := nui.NewSourceBackend(expiredClaude{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = lang })
			tt := ui.NewTester(a.View, 1100, 1000)
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			openDetail(a, tt, "claude/max")
			nuitest.SavePNG(t, filepath.Join(dir, "expired-"+lang+".png"), tt.Image())
		})
	}
}
