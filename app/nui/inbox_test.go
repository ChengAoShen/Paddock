package nui_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// finishing is the sample source with one agent's last activity moved: a
// new event of that session.
type finishing struct {
	client.Source
	mu sync.Mutex
	at time.Time
	id string
}

func (f *finishing) set(id string, at time.Time) {
	f.mu.Lock()
	f.id, f.at = id, at
	f.mu.Unlock()
}

func (f *finishing) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := f.Source.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := *w
	c.Agents = slices.Clone(w.Agents)
	for i := range c.Agents {
		if c.Agents[i].ID == f.id && !f.at.IsZero() {
			c.Agents[i].Updated = f.at
			c.Agents[i].History = nil // its last change is the turn's end
		}
	}
	return &c, nil
}

func inboxHas(a *nui.App, id string) bool {
	for _, i := range a.Inbox() {
		if i.SessionID == id {
			return true
		}
	}
	return false
}

func TestInboxMarkAsReadHidesAndNewEventBringsItBack(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := &finishing{Source: sample.New(false)}
	b := &memState{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
	t.Cleanup(a.Close)
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	if !inboxHas(a, "a-flaky") {
		t.Fatalf("the finished lead is not in the inbox: %q", tt.Texts())
	}
	// Opening the session answers a finish.
	before := a.InboxCount()
	// Mark as read: the row goes. The finished item is the only one of its
	// kind, so its row is the one whose reason is gone afterwards.
	var item client.InboxItem
	for _, i := range a.Inbox() {
		if i.SessionID == "a-flaky" {
			item = i
		}
	}
	a.InboxRead(item)
	tt.Frame()
	if inboxHas(a, "a-flaky") || a.InboxCount() != before-1 {
		t.Fatalf("marked as read, still shown: %q", tt.Texts())
	}
	// It stays away for a new App on the same preferences ...
	a2 := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
	t.Cleanup(a2.Close)
	if inboxHas(a2, "a-flaky") {
		t.Fatal("the mark was not kept")
	}
	// ... until the session has a new event.
	src.set("a-flaky", time.Now().Add(time.Minute))
	a.Refresh()
	tt.Frame()
	if !inboxHas(a, "a-flaky") {
		t.Fatalf("a new event did not bring it back: %q", tt.Texts())
	}

	// Snooze works the same way.
	for _, i := range a.Inbox() {
		if i.SessionID == "a-flaky" {
			a.InboxSnooze(i)
		}
	}
	if inboxHas(a, "a-flaky") {
		t.Fatal("snoozed, still shown")
	}
}

// needsYouSessions are the sessions of the items the "needs you" number
// counts, in order: what ⌘J walks.
func needsYouSessions(a *nui.App) []string {
	var ids []string
	for _, it := range client.NeedsYouItems(a.Workspace().Attention) {
		if it.SessionID != "" && !slices.Contains(ids, it.SessionID) {
			ids = append(ids, it.SessionID)
		}
	}
	return ids
}

// The next-session action (the menu's ⌘J, the palette's) goes to the next
// session of an item the "needs you" number counts, and round.
func TestNextAttention(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	items := needsYouSessions(a)
	if len(items) < 2 {
		t.Fatalf("items %v", items)
	}
	a.NextAttention()
	tt.Frame()
	if got, want := a.Router.Path(), "/session/"+items[0]; got != want {
		t.Fatalf("path %q, want %q", got, want)
	}
	a.NextAttention()
	tt.Frame()
	if got := a.Router.Path(); got == "/session/"+items[0] {
		t.Fatalf("it stayed on %q", got)
	}
}

func TestPaletteHasNextAttention(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !tt.HasText("Next conversation needing attention") {
		t.Fatalf("not in the palette: %q", tt.Texts())
	}
	if err := tt.Click("Next conversation needing attention"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/"+needsYouSessions(a)[0] {
		t.Fatalf("path %q", got)
	}
}

// badged is a phone backend that notes the tabs' numbers it is told.
type badged struct {
	*phoneBackend
	n map[string]int
}

func (b *badged) SetTabBadge(id string, n int) { b.n[id] = n }

// A phone tells the shell how many items need the person, the number the
// Board and the Overview show, for the Board tab's badge.
func TestTabBadgeOnThePhone(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	pb := &phoneBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})}
	b := &badged{phoneBackend: pb, n: map[string]int{}}
	t.Cleanup(func() { pb.Close() })
	a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
	t.Cleanup(a.Close)
	n := client.NeedsYouOf(a.Workspace())
	if b.n["board"] != n || n == 0 {
		t.Fatalf("the shell was told %v, %d need the person", b.n, n)
	}
	if err := a.Backend().Source().Answer(t.Context(), "ap-6", "allow_once"); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	if b.n["board"] != n-1 {
		t.Fatalf("told %v after answering one of %d", b.n, n)
	}
}
