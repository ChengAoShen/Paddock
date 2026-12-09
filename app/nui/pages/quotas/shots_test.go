package quotas

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// printSample is the sample whose Claude account ran in -p mode.
type printSample struct{ *client.Mock }

func (s printSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Accounts = append([]client.Account(nil), w.Accounts...)
	for i := range cp.Accounts {
		if cp.Accounts[i].ID == "claude/max" {
			cp.Accounts[i].RunMode = "print"
			cp.Accounts[i].RunNote = "Running in -p mode, which uses more of the plan"
		}
	}
	return &cp, err
}

// TestSubsShots renders the page to PNGs: SUBS_SHOTS=<dir>.
func TestSubsShots(t *testing.T) {
	dir := os.Getenv("SUBS_SHOTS")
	if dir == "" {
		t.Skip("SUBS_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
		path  string
	}{
		{"wide", 1440, 1000, false, "/quotas"},
		{"w1000", 1000, 1000, false, "/quotas"},
		{"mid", 1100, 1000, false, "/quotas"},
		{"phone", 393, 2600, true, "/quotas"},
		{"menu", 1100, 1400, false, "/quotas"},
		{"add", 1100, 900, false, "/quotas?add=1"},
		{"add-phone", 393, 852, true, "/quotas?add=1"},
	} {
		t.Run(s.name, func(t *testing.T) {
			client.Language, client.EnglishRoles = "zh", false
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			resetAdd()
			b := nui.NewSourceBackend(printSample{client.NewMock(false)}, nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: s.path, Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView(s.path)
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			if s.name == "menu" {
				tt.Click("更多")
				for range 3 {
					tt.Frame()
				}
			}
			f, err := os.Create(filepath.Join(dir, "subs-"+s.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
