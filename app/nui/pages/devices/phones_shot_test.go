package devices

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// repeatPhones is the sample with the owner's list: one iPhone paired
// three times and one of them revoked, as an older Hub sends it; with
// folded set, as the Hub sends it now (revoked left out, repeats folded).
type repeatPhones struct {
	*sample.Mock
	folded bool
}

func (r repeatPhones) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := r.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	now := time.Now()
	cp.Devices = nil
	for _, d := range w.Devices {
		if d.Kind != "phone" {
			cp.Devices = append(cp.Devices, d)
		}
	}
	if !r.folded {
		cp.Devices = append(cp.Devices,
			client.Device{ID: "dev:old1", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", Revoked: true, LastSeen: now.Add(-24 * time.Hour)},
			client.Device{ID: "dev:old2", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", LastSeen: now.Add(-20 * time.Hour)})
	}
	cp.Devices = append(cp.Devices,
		client.Device{ID: "dev:new", Name: "iPhone", Kind: "phone", OS: "ios", Perm: "approve", Online: true, LastSeen: now, Route: "relay"})
	return &cp, err
}

// Pictures for the devices fixes: DEVICES_SHOTS=dir DEVICES_PREFIX=5-x
// go test ./nui/pages/devices -run TestPhonesShots.
func TestPhonesShots(t *testing.T) {
	dir := os.Getenv("DEVICES_SHOTS")
	if dir == "" {
		t.Skip("DEVICES_SHOTS not set")
	}
	pre := os.Getenv("DEVICES_PREFIX")
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	defer func() { nui.SyncReads = false }()
	shot := func(name string, src client.Source, hide bool) {
		b := &pairBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}
		defer b.Close()
		a := nui.New(b, nui.Options{Start: "/devices?area=phones", Sync: true})
		defer a.Close()
		tt := ui.NewTester(a.View, 1440, 900)
		for range 4 {
			tt.Frame()
		}
		if hide {
			if err := tt.Click("Hide the phone button in the top bar"); err != nil {
				t.Fatal(err)
			}
			for range 4 {
				time.Sleep(5 * time.Millisecond)
				tt.Frame()
			}
		}
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, pre+"-"+name+".png"), tt.Image())
	}
	folded := os.Getenv("DEVICES_FOLDED") != ""
	shot("list", repeatPhones{Mock: sample.New(false), folded: folded}, false)
	shot("hidden", joinedSample{hubSample{Mock: sample.New(false)}}, true)
	shot("shown", joinedSample{hubSample{Mock: sample.New(false)}}, false)
}
