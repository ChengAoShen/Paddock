package boardtest

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// The sample as it runs (statuses change every moment): the graph keeps
// every card built at fit.
func TestGraphLiveSample(t *testing.T) {
	if testing.Short() {
		t.Skip("runs for seconds")
	}
	client.Language, client.EnglishRoles = "en", true
	nui.SetLang("en")
	b := nui.NewSourceBackend(client.NewMock(true), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	defer a.Close()
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{Dark: true})
	missing := 0
	for i := 0; i < 160; i++ {
		time.Sleep(50 * time.Millisecond)
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if i < 30 {
			continue
		}
		d := graph.Debug()
		for _, n := range d.Nodes {
			if !d.Built[n.ID] {
				missing++
				if missing < 10 {
					t.Errorf("frame %d: %s (%s) not built", i, n.ID, n.Kind)
				}
			}
		}
		if dir := os.Getenv("NUI_SHOTS"); dir != "" && i%40 == 0 {
			f, _ := os.Create(filepath.Join(dir, "live-"+string(rune('a'+i/40))+".png"))
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
}

// Every tree opened (as a person may have): every card still shows after
// "Fit" (the page's own fit stops at a floor, and may leave some a pan away).
func TestGraphOpenTreesAtFit(t *testing.T) {
	graph.QuickFold("open")
	defer graph.QuickFold("auto")
	fit := func(tt *ui.Tester) {
		if err := tt.Click("Fit"); err != nil {
			t.Fatal(err)
		}
		for range 12 {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
	}
	for _, sz := range [][2]int{{1440, 900}, {1180, 800}} {
		_, d := run(t, sz[0], sz[1], "en", true, false, fit)
		for _, n := range d.Nodes {
			if !d.Built[n.ID] {
				t.Errorf("%v: %s (%s) not built at fit", sz, n.ID, n.Kind)
			}
		}
	}
}
