package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// Files are here on the desktop app of the machine they are on: the Hub's
// own when this is the Hub; a joined computer's agents' own, not the
// Hub's; never on a phone.
func TestFilesHere(t *testing.T) {
	app := func(pl nui.Platform) *nui.App {
		b := nui.NewSourceBackend(sample.New(false), pl)
		t.Cleanup(func() { b.Close() })
		a := nui.New(b, nui.Options{Sync: true})
		t.Cleanup(a.Close)
		return a
	}
	desk, phone := app(nui.Platform{}), app(nui.Platform{Phone: true})
	hub := &client.Workspace{Source: "live", Here: "Studio", Hub: client.HubInfo{Name: "Studio", Link: "local"}}
	joined := &client.Workspace{Source: "hub", Here: "Laptop", Hub: client.HubInfo{Name: "Studio", Link: "lan"}}
	for _, c := range []struct {
		name   string
		a      *nui.App
		w      *client.Workspace
		device string
		want   bool
	}{
		{"the Hub, its own files", desk, hub, "", true},
		{"the Hub, a node's files", desk, hub, "Laptop", false},
		{"joined, the Hub's files", desk, joined, "", false},
		{"joined, its own agents' files", desk, joined, "Laptop.local", true},
		{"a phone", phone, joined, "", false},
	} {
		if got := nui.FilesHere(c.a, c.w, c.device); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// the Hub's home as it reports it (the sample's), else as its path shows
	home := func(perm string) string {
		w := *joined
		w.Hub.Perm = perm
		h := ""
		tt := ui.NewTester(func() { ui.Text(nui.MachineHome(appAt{desk, &w}, "", "/Users/hubby/src")).Label("home") }, 200, 50)
		defer tt.Close()
		tt.Frame()
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "/") {
				h = s
			}
		}
		return h
	}
	if h := home(""); h != "/Users/demo" {
		t.Errorf("the Hub's home it reports: %q", h)
	}
	if h := home("view"); h != "/Users/hubby" {
		t.Errorf("the Hub's home from its path: %q", h)
	}
}

// appAt is an App whose workspace is w.
type appAt struct {
	*nui.App
	w *client.Workspace
}

func (a appAt) Workspace() *client.Workspace { return a.w }
