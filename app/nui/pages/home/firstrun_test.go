package home

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// bare is the sample with no project and no conversation: a first run.
type bare struct{ *sample.Mock }

func (b bare) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
	}
	return w, err
}

func firstRunHome(t *testing.T, empty bool, w, h int) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	var src client.Source = sample.New(false)
	if empty {
		src = bare{sample.New(false)}
	}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, w, h)
	for range 5 {
		tt.Frame()
	}
	return a, tt
}

// The Overview has no start card: the first task is onboarding's step
// (0.0.23). With accounts and no conversation it shows only the widgets.
func TestHomeHasNoStartCard(t *testing.T) {
	_, tt := firstRunHome(t, true, 1440, 1000)
	if tt.HasText("Start your first task") || tt.HasText("Add an account first") {
		t.Errorf("a start card on the empty Overview: %q", tt.Texts())
	}
}

// noPool is bare with no account in the pool either.
type noPool struct{ bare }

func (b noPool) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.bare.Workspace(ctx)
	if w != nil {
		w.Accounts, w.OwnLogins = nil, nil
	}
	return w, err
}

// With no account in the pool the Overview asks for one first, and its
// button opens Quotas' add sheet.
func TestHomeStartCardAsksForAnAccount(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	b := nui.NewSourceBackend(noPool{bare{sample.New(false)}}, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 1000)
	for range 5 {
		tt.Frame()
	}
	if !tt.HasText("Add an account first") || tt.HasText("Start your first task") {
		t.Fatalf("no account card: %q", tt.Texts())
	}
	if err := tt.Click("Add an account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/quotas" || a.Router.Query("add") == "" {
		t.Errorf("Add an account went to %q", got)
	}
}

// The card is drawn from one place: the Overview's view.
func TestStartCardHasOneCallSite(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "_test.go") || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		b, _ := os.ReadFile(e.Name())
		n += strings.Count(string(b), "firstRun(c") - strings.Count(string(b), "func firstRun(c")
	}
	if n != 1 {
		t.Fatalf("firstRun is called from %d places, want 1", n)
	}
}
