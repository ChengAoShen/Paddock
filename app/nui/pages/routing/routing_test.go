package routing

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// joined is the sample as another machine's Hub, seen with perm; it
// takes the failover setting.
type joined struct {
	*client.Mock
	perm string
	set  []string
}

func (h *joined) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Hub.Name, cp.Hub.Perm = "hub", "Mini", h.perm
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
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()
	tt.Frame()
	return tt
}

// A full device switches the Hub's failover from a joined machine.
func TestJoinedFailoverFull(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "full"}
	tt := routingApp(t, src)
	if tt.HasText("Changing routing needs full permission on Mini") || !tt.HasText("Difficulty group") {
		t.Fatalf("%q", tt.Texts())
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

// Less than full: the setting shows, unchangeable, with why.
func TestJoinedFailoverApprove(t *testing.T) {
	src := &joined{Mock: client.NewMock(false), perm: "approve"}
	tt := routingApp(t, src)
	if !tt.HasText("Changing routing needs full permission on Mini") || tt.HasText("Difficulty group") {
		t.Fatalf("%q", tt.Texts())
	}
	_ = tt.Click("Off")
	tt.Frame()
	if len(src.set) != 0 {
		t.Fatalf("set %v without full permission", src.set)
	}
}
