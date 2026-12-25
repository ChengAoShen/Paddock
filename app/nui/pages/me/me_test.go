package me_test

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/me"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }

// from is the sample as a paired Hub's workspace.
type from struct{ *sample.Mock }

func (f from) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := f.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Link, cp.Hub.Perm, cp.Hub.Encrypted, cp.Hub.Online = "hub", "relay", "approve", true, true
	return &cp, err
}

func me(t *testing.T, src client.Source, lang string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, lang, "/me", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	return a, nuitest.Window(t, a.PhoneView("/me"), 402, 1100)
}

// The pages the tabs do not show, each a way to it; the devices' row says
// whether the Hub this phone follows answers.
func TestMe(t *testing.T) {
	a, tt := me(t, from{sample.New(false)}, "en")
	nuitest.Want(t, tt, "Studio Mac connected", "Plan", "Deliverables", "Quotas", "Devices", "Settings")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	nuitest.Click(t, tt, "Quotas")
	nuitest.Gone(t, tt, "Studio Mac connected") // its page is over this one
}

// In the sample the phone can leave it.
func TestMeSample(t *testing.T) {
	_, tt := me(t, sample.New(false), "zh")
	nuitest.Want(t, tt, nui.T("Leave the sample workspace"), nui.T("Sample workspace"))
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "me")
}

// A Hub that does not answer is said on its row; with none, the card that
// says how to pair comes first and the row says nothing.
func TestMeOffline(t *testing.T) {
	_, tt := me(t, away{from{sample.New(false)}}, "en")
	nuitest.Want(t, tt, "Studio Mac not connected")
	nuitest.Gone(t, tt, "Studio Mac connected")
}

type away struct{ from }

func (f away) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := f.from.Workspace(ctx)
	if w != nil {
		w.Hub.Online = false
	}
	return w, err
}

// Every row is at least a finger high and inside the page's sides, on the
// narrowest phone too.
func TestMeRows(t *testing.T) {
	a, _ := nuitest.App(t, from{sample.New(false)}, "zh", "/me", nui.Platform{OS: "ios", Phone: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/me"), 360, 874)
	for _, n := range tt.AccessAll() {
		if n.Role != ui.RoleButton {
			continue
		}
		if b := n.Bounds; b.H < nui.PhoneTap || b.X < 0 || b.X+b.W > 360-16+.5 {
			t.Errorf("%q is %v", n.Name, b)
		}
	}
}
