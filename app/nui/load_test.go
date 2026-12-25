package nui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
)

func loadApp(t *testing.T, sync bool) *App {
	b := NewSourceBackend(sample.New(false), Platform{Sample: true, ShellVersion: "test"})
	a := New(b, Options{Start: "/", Sync: sync})
	t.Cleanup(func() { a.Close(); b.Close() })
	return a
}

// Load's cache has a bound: past loadKeep keys, a new one lets go of the
// values not shown for loadIdle, oldest first; values shown stay whatever
// their number.
func TestLoadCacheBound(t *testing.T) {
	a := loadApp(t, true)
	fetch := func(ctx context.Context, s client.Source) (int, error) { return 1, nil }
	show := func(prefix string, n int) *ui.Tester {
		return ui.NewTester(func() {
			for i := range n {
				Load(a, fmt.Sprintf("%s%d", prefix, i), fetch)
			}
		}, 100, 100)
	}
	show("old", loadKeep).Close()
	past := time.Now().Add(-time.Hour)
	for i := range loadKeep {
		a.cache[fmt.Sprintf("old%d", i)].used = past.Add(time.Duration(i) * time.Second)
	}
	show("new", 10).Close()
	if len(a.cache) > loadKeep {
		t.Fatalf("%d keys kept, bound %d", len(a.cache), loadKeep)
	}
	if a.cache["old0"] != nil || a.cache["new9"] == nil {
		t.Fatal("not the least recently shown let go")
	}
	tt := show("shown", loadKeep+20)
	for _, e := range a.cache {
		e.used = past
	}
	show("more", 10).Close()
	for i := range loadKeep + 20 {
		if a.cache[fmt.Sprintf("shown%d", i)] == nil {
			t.Fatalf("shown%d was let go while it shows", i)
		}
	}
	tt.Close()
}

// After a workspace change what shows is read again at once, what does not
// as it shows next; a keep: key is not.
func TestLoadReadsAgain(t *testing.T) {
	a := loadApp(t, true)
	reads := map[string]int{}
	count := func(key string) Fetch[int] {
		return func(ctx context.Context, s client.Source) (int, error) { reads[key]++; return reads[key], nil }
	}
	page := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		Load(a, KeepPrefix+"img", count("keep"))
		d := Load(a, "plain", count("plain"))
		ui.Text(func() string { return fmt.Sprint("read ", d.Value()) })
		ui.Show(page, func() { Load(a, "page", count("page")) })
	}, 200, 100)
	tt.Frame()
	page.Set(false)
	tt.Frame()
	a.markStaleOnWorkspace()
	tt.Frame()
	if reads["keep"] != 1 || reads["plain"] != 2 || reads["page"] != 1 || !tt.HasText("read 2") {
		t.Fatalf("after a workspace change: %v, %q", reads, tt.Texts())
	}
	page.Set(true)
	tt.Frame()
	if reads["page"] != 2 {
		t.Fatalf("shown again, a stale value was not read: %v", reads)
	}
	a.Reload("plain")
	if reads["plain"] != 3 {
		t.Fatalf("Reload did not read what shows: %v", reads)
	}
	if u := tt.OwnedWrites(); len(u) > 0 {
		t.Errorf("written while made: %v", u)
	}
}

// A search box's text is searched for once it holds still (Settled), and a
// newer search cancels an older one still going on (LoadLatest).
func TestSearchSettlesAndCancels(t *testing.T) {
	a := loadApp(t, false)
	q := ui.NewSignal("a")
	started, cancelled := make(chan string, 8), make(chan string, 8)
	var settled *ui.Signal[string]
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.Attach(c.Post)
		settled = Settled(a, q.Get, 50*time.Millisecond)
		LoadLatest(a, func() (string, Fetch[string]) {
			key := settled.Get()
			return key, func(ctx context.Context, s client.Source) (string, error) {
				started <- key
				<-ctx.Done()
				cancelled <- key
				return "", ctx.Err()
			}
		})
	}, 100, 100)
	wait := func(ch chan string) string {
		select {
		case k := <-ch:
			return k
		case <-time.After(2 * time.Second):
			t.Fatal("nothing happened")
			return ""
		}
	}
	if k := wait(started); k != "a" {
		t.Fatalf("searched first for %q", k)
	}
	for _, v := range []string{"ab", "abc"} {
		q.Set(v)
		tt.Frame()
		if got := settled.Peek(); got != "a" {
			t.Fatalf("while typing %q: %q", v, got)
		}
	}
	tt.Advance(100 * time.Millisecond)
	if k := wait(started); k != "abc" {
		t.Fatalf("searched for %q after the pause", k)
	}
	if k := wait(cancelled); k != "a" {
		t.Fatalf("cancelled %q", k)
	}
	q.Set("")
	tt.Frame()
	if got := settled.Peek(); got != "" {
		t.Fatalf("cleared: %q", got)
	}
	tt.Close()
}
