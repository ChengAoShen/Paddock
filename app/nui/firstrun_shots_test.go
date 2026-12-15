package nui_test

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

// emptySample is the sample with no project and no conversation.
type emptySample struct{ *sample.Mock }

func (b emptySample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
	}
	return w, err
}

// TestFirstRunShots renders the first run (mock data only): the empty
// Overview, the New menu with no project, the onboarding step; at 1440,
// 1000 and a phone: NUI_SHOTS=<dir> go test ./nui -run TestFirstRunShots.
func TestFirstRunShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	frames := func(tt *ui.Tester) {
		for range 6 {
			tt.Frame()
		}
	}
	for _, v := range []struct {
		name string
		w, h int
	}{{"1440", 1440, 900}, {"1000", 1000, 800}} {
		newDesk := func(start string) (*nui.App, *ui.Tester) {
			nui.SetLang("en")
			client.SetLanguage("en", true)
			b := nui.NewSourceBackend(emptySample{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: start, Sync: true})
			t.Cleanup(func() { a.Close(); b.Close() })
			tt := ui.NewTester(a.View, v.w, v.h)
			frames(tt)
			return a, tt
		}
		a, tt := newDesk("/home")
		nuitest.SavePNG(t, filepath.Join(dir, "firstrun-home-"+v.name+".png"), tt.Image())
		a.OpenNew(nui.NewAt{})
		frames(tt)
		nuitest.SavePNG(t, filepath.Join(dir, "firstrun-menu-"+v.name+".png"), tt.Image())
		a, tt = newDesk("/settings")
		a.OpenNew(nui.NewAt{Prompt: "Add a dark theme"})
		frames(tt)
		nuitest.SavePNG(t, filepath.Join(dir, "firstrun-menu-form-"+v.name+".png"), tt.Image())
		a, tt = newDesk("/onboarding")
		if err := tt.Click("Continue"); err != nil {
			t.Fatal(err)
		}
		frames(tt)
		if err := tt.Click("Start"); err != nil {
			t.Fatal(err)
		}
		frames(tt)
		nuitest.SavePNG(t, filepath.Join(dir, "firstrun-onboarding-"+v.name+".png"), tt.Image())
	}
	a, _ := newPhone(t, emptySample{sample.New(false)}, true, "/home")
	pt := phoneTester(a, "/home")
	frames(pt)
	nuitest.SavePNG(t, filepath.Join(dir, "firstrun-home-phone.png"), pt.Image())
	a.OpenNew(nui.NewAt{})
	frames(pt)
	nuitest.SavePNG(t, filepath.Join(dir, "firstrun-menu-phone.png"), pt.Image())
}
