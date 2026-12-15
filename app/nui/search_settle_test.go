package nui_test

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A search box's text is searched for once it holds still (Settle), and
// a newer search cancels an older one still going on (LoadLatest).
func TestSearchSettlesAndCancels(t *testing.T) {
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/home"})
	t.Cleanup(a.Close)
	ups := make(chan func(), 64)
	a.Attach(func(fn func()) { ups <- fn })
	drain := func(d time.Duration) {
		end := time.After(d)
		for {
			select {
			case fn := <-ups:
				fn()
			case <-end:
				return
			}
		}
	}
	drain(50 * time.Millisecond)

	if got := a.Settle("q", "a", 50*time.Millisecond); got != "a" {
		t.Fatalf("first value: %q", got)
	}
	for _, v := range []string{"ab", "abc"} {
		if got := a.Settle("q", v, 50*time.Millisecond); got != "a" {
			t.Fatalf("while typing %q: %q", v, got)
		}
	}
	drain(150 * time.Millisecond)
	if got := a.Settle("q", "abc", 50*time.Millisecond); got != "abc" {
		t.Fatalf("after the pause: %q", got)
	}
	if got := a.Settle("q", "", 50*time.Millisecond); got != "" {
		t.Fatalf("cleared: %q", got)
	}

	cancelled := make(chan string, 2)
	slow := func(key string) func(ctx context.Context, s client.Source) (string, error) {
		return func(ctx context.Context, s client.Source) (string, error) {
			select {
			case <-ctx.Done():
				cancelled <- key
				return "", ctx.Err()
			case <-time.After(5 * time.Second):
				return key, nil
			}
		}
	}
	nui.LoadLatest(a, "search", "s:1", slow("s:1"))
	nui.LoadLatest(a, "search", "s:1", slow("s:1")) // the same: goes on
	nui.LoadLatest(a, "search", "s:2", slow("s:2"))
	select {
	case k := <-cancelled:
		if k != "s:1" {
			t.Fatalf("cancelled %s", k)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the older search was not cancelled")
	}
	select {
	case k := <-cancelled:
		t.Fatalf("cancelled %s too", k)
	case <-time.After(100 * time.Millisecond):
	}
}
