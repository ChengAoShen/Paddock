package routing

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// TestRoutingShots renders the page to PNGs: ROUTING_SHOTS=<dir>.
func TestRoutingShots(t *testing.T) {
	dir := os.Getenv("ROUTING_SHOTS")
	if dir == "" {
		t.Skip("ROUTING_SHOTS not set")
	}
	for _, s := range []struct {
		name string
		w, h int
	}{{"1440", 1440, 2400}, {"1000", 1000, 2600}} {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := ui.NewTester(a.View, s.w, s.h)
			tt.SetScale(1)
			for range 4 {
				tt.Frame()
			}
			nuitest.SavePNG(t, filepath.Join(dir, "routing-"+s.name+".png"), tt.Image())
		})
	}
}
