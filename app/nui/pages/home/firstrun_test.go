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

// The start card shows while there is no conversation, and not once one
// exists.
func TestHomeStartCardOnlyWithoutConversations(t *testing.T) {
	_, tt := firstRunHome(t, true, 1440, 1000)
	for _, s := range []string{"Start your first task", "Open a project"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the empty Overview: %q", s, tt.Texts())
		}
	}
	_, tt = firstRunHome(t, false, 1440, 1000)
	if tt.HasText("Start your first task") {
		t.Errorf("the start card shows with conversations: %q", tt.Texts())
	}
}

// With no project the card's field offers a folder; picking one in the
// browser and pressing Start makes the first conversation and opens it.
func TestHomeStartCardStartsFirstTask(t *testing.T) {
	a, tt := firstRunHome(t, true, 1440, 1000)
	if err := tt.Click("Choose a project"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Open a folder…") || !tt.HasText("New empty folder…") {
		t.Fatalf("no folder entries: %q", tt.Texts())
	}
	if err := tt.Click("Open a folder…"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("Choose this folder"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Frame()
	}
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") || p == "/session/" {
		t.Fatalf("went to %q, want the new conversation", p)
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
