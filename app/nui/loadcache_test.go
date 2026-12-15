package nui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// Load's cache has a bound: past loadKeep keys, a new one lets go of the
// values not shown for loadIdle, oldest first; values shown lately stay
// whatever their number. A keep: key is not read again on a workspace
// change; another key is.
func TestLoadCacheBoundAndKeep(t *testing.T) {
	b := NewSourceBackend(sample.New(false), Platform{Sample: true, ShellVersion: "test"})
	a := New(b, Options{Start: "/", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	fetch := func(ctx context.Context, s client.Source) (int, error) { return 1, nil }
	for i := range loadKeep {
		Load(a, fmt.Sprintf("old%d", i), fetch)
	}
	past := time.Now().Add(-time.Hour)
	for _, e := range a.cache {
		e.used = past // the app's own, from its start: the oldest
	}
	for i := range loadKeep {
		a.cache[fmt.Sprintf("old%d", i)].used = past.Add(time.Duration(i+1) * time.Second)
	}
	for i := range 10 {
		Load(a, fmt.Sprintf("new%d", i), fetch)
	}
	if len(a.cache) > loadKeep {
		t.Fatalf("%d keys kept, bound %d", len(a.cache), loadKeep)
	}
	if a.cache["old0"] != nil || a.cache["new9"] == nil {
		t.Fatalf("not the least recently shown let go: %d kept, old0 %v, new9 %v", len(a.cache), a.cache["old0"] != nil, a.cache["new9"] != nil)
	}
	// all shown just now: none is let go (no reading again every frame)
	for i := range loadKeep + 20 {
		Load(a, fmt.Sprintf("shown%d", i), fetch)
	}
	if len(a.cache) < loadKeep+20 {
		t.Fatalf("values shown just now were let go: %d kept", len(a.cache))
	}

	reads := map[string]int{}
	count := func(key string) func(ctx context.Context, s client.Source) (int, error) {
		return func(ctx context.Context, s client.Source) (int, error) { reads[key]++; return 1, nil }
	}
	Load(a, KeepPrefix+"img", count("keep"))
	Load(a, "plain", count("plain"))
	a.markStaleOnWorkspace()
	Load(a, KeepPrefix+"img", count("keep"))
	Load(a, "plain", count("plain"))
	if reads["keep"] != 1 || reads["plain"] != 2 {
		t.Fatalf("after a workspace change: keep read %d times, plain %d", reads["keep"], reads["plain"])
	}
}
