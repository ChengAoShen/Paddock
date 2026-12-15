package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// The app's memory budget (docs/CODE.md, "Memory"): the desktop app on
// the sample workspace, with a long conversation (about the Hub's window
// of items: replies with lists, links and code, steps of work) open and
// read from top to bottom, keeps a small live Go heap. The rest of its
// footprint is the window (MyGo, AppKit, Metal: about 28 MB for an empty
// window) and the Hub it hosts (internal/localhost TestLoadedHubMemoryBudget).
//
// The budgets are over what the test process held before the app was
// made (other tests of the package leave theirs).
const (
	budgetAppOneConv = 16 << 20 // the app with one long conversation open
	budgetAppAll     = 32 << 20 // after every sample conversation opened, long
)

func TestAppHeapBudget(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	base := liveHeap()

	m := sample.New(false)
	src := longAll{Mock: m, history: longHistory(25)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close(); nui.SyncReads = false })
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read := func(id string) {
		a.Router.Push("/session/" + id)
		for range 3 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
		pageStateOf(a).states[id].list.ScrollTo(0, ui.Start)
		for range 8 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		pageStateOf(a).states[id].list.ScrollToEnd()
		tt.Advance(time.Second)
		tt.Frame()
	}
	read(w.Agents[0].ID)
	h := int64(liveHeap()) - int64(base)
	t.Logf("one long conversation: %.1f MB live over the base", float64(h)/(1<<20))
	if h > budgetAppOneConv {
		t.Errorf("one long conversation open: live heap %d MB, budget %d MB", h>>20, budgetAppOneConv>>20)
	}
	for _, ag := range w.Agents[1:] {
		read(ag.ID)
	}
	h = int64(liveHeap()) - int64(base)
	t.Logf("%d long conversations read: %.1f MB live over the base", len(w.Agents), float64(h)/(1<<20))
	if h > budgetAppAll {
		t.Errorf("%d long conversations read: live heap %d MB, budget %d MB", len(w.Agents), h>>20, budgetAppAll>>20)
	}
}
