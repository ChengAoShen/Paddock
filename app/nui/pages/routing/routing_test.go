package routing

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// joined is the sample as another machine's Hub, seen with perm; it
// takes the failover setting. old: a Hub from before the routing routes.
type joined struct {
	*client.Mock
	perm string
	old  bool
	set  []string
}

func (h *joined) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Name, cp.Hub.Perm, cp.Hub.OldRouting = "hub", "Mini", h.perm, h.old
		w = &cp
	}
	return w, err
}

func (h *joined) SetFailover(ctx context.Context, mode string) error {
	h.set = append(h.set, mode)
	return nil
}

func routingApp(t *testing.T, src client.Source) *ui.Tester {
	t.Helper()
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 4000)
	tt.Frame()
	tt.Frame()
	return tt
}

// hidden are what changes routing: absent without full permission.
var hidden = []string{"New group", "Edit", "Delete", "Customise", "Customise a copy"}

func absent(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if tt.HasText(s) {
			t.Errorf("%q shown without permission", s)
		}
	}
}

// A full device switches the Hub's failover from a joined machine, and
// has every button.
func TestJoinedFailoverFull(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "full"}
	tt := routingApp(t, src)
	if tt.HasText("Changing routing needs full permission on Mini") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range hidden {
		if !tt.HasText(s) {
			t.Errorf("%q missing with full permission", s)
		}
	}
	if err := tt.Click("Only when out of quota"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10 && len(src.set) == 0; i++ {
		tt.Frame()
	}
	if len(src.set) != 1 || src.set[0] != "quota" {
		t.Fatalf("set %v", src.set)
	}
}

// This machine as the Hub: everything.
func TestHubHasAll(t *testing.T) {
	tt := routingApp(t, client.NewMock(false))
	if tt.HasText("Changing routing needs full permission on") {
		t.Fatal("the Hub itself told it lacks permission")
	}
	for _, s := range append(hidden, "Only when out of quota", "Try it") {
		if !tt.HasText(s) {
			t.Errorf("%q missing on the Hub", s)
		}
	}
}

// Less than full: the flow, the groups, Try it and the log work; what
// changes anything is hidden, the failover is text; one line says why.
func TestJoinedApprove(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "approve"}
	tt := routingApp(t, src)
	if !tt.HasText("Changing routing needs full permission on Mini") {
		t.Fatalf("%q", tt.Texts())
	}
	for _, s := range []string{"Where requests go", "group/auto", "group/coding", "Try it", "Recent requests"} {
		if !tt.HasText(s) {
			t.Errorf("%q missing: it stays visible", s)
		}
	}
	absent(t, tt, append(hidden, "Only when out of quota", "Import routing…", "Export routing…", "Undo import")...)
	if !tt.HasText("On") {
		t.Error("the failover setting is not shown")
	}
	_ = tt.Click("Off")
	tt.Frame()
	if len(src.set) != 0 {
		t.Fatalf("set %v without full permission", src.set)
	}
}

// A Hub from before the routing routes: one line says to update it.
func TestJoinedOldRouting(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "full", old: true}
	tt := routingApp(t, src)
	if !tt.HasText("Update Paddock on Mini to manage routing from here") {
		t.Fatalf("%q", tt.Texts())
	}
	absent(t, tt, append(hidden, "Only when out of quota")...)
}
