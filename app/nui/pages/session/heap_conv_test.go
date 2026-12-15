package session

import (
	"context"
	"os"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// longAll gives every session the long history.
type longAll struct {
	*sample.Mock
	history []client.Item
}

func (s longAll) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := s.Mock.Session(ctx, id)
	if err != nil {
		return d, err
	}
	d.Items = append(append([]client.Item(nil), s.history...), d.Items...)
	return d, nil
}

func liveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// TestHeapPerConversation opens every sample conversation, each with a
// long history, and says what the live heap holds after each.
// HEAP_TEST=1 runs it; HEAP_PROFILE=<file> writes the in-use profile at the end.
func TestHeapPerConversation(t *testing.T) {
	if os.Getenv("HEAP_TEST") == "" {
		t.Skip("HEAP_TEST not set")
	}
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true

	m := sample.New(false)
	src := longAll{Mock: m, history: longHistory(25)} // ~300 items, as the Hub's window
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close(); nui.SyncReads = false })
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	base := liveHeap()
	t.Logf("before: %.1f MB live", float64(base)/1e6)
	n := 0
	for _, ag := range w.Agents {
		a.Router.Push("/session/" + ag.ID)
		for range 3 {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
		pageStateOf(a).states[ag.ID].list.ScrollTo(0, ui.Start) // read it all, top to bottom
		for range 8 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
		pageStateOf(a).states[ag.ID].list.ScrollToEnd()
		tt.Advance(time.Second)
		tt.Frame()
		n++
		if n%5 == 0 {
			h := liveHeap()
			t.Logf("%2d conversations: %.1f MB live (+%.2f MB each)", n, float64(h)/1e6, float64(h-base)/1e6/float64(n))
		}
	}
	h := liveHeap()
	t.Logf("%d conversations: %.1f MB live (+%.2f MB each)", n, float64(h)/1e6, float64(h-base)/1e6/float64(n))
	if f := os.Getenv("HEAP_PROFILE"); f != "" {
		out, _ := os.Create(f)
		pprof.Lookup("heap").WriteTo(out, 0)
		out.Close()
	}
}
