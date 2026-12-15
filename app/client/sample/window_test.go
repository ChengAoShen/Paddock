package sample

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

// TestSoakBounded streams fast and checks the soak source (and so the
// window) stays bounded, and that closing it leaves no goroutines.
func TestSoakBounded(t *testing.T) {
	s := NewSoak(SoakOptions{Agents: 20, Rate: 400})
	ctx, cancel := context.WithCancel(context.Background())
	ch := s.Changes(ctx)
	deadline := time.After(2 * time.Second)
	reads := 0
loop:
	for {
		select {
		case c := <-ch:
			if c.Kind == "session" && reads%50 == 0 {
				if _, err := s.Session(ctx, c.SessionID); err != nil {
					t.Fatal(err)
				}
			}
			reads++
		case <-deadline:
			break loop
		}
	}
	events, maxItems := s.Stats()
	if events < 20*client.MaxItems {
		t.Fatalf("only %d events streamed", events)
	}
	if maxItems > client.MaxItems+client.MaxItems/4+1 { // MaxItems and its trimming slack (window.go)
		t.Fatalf("a session holds %d items", maxItems)
	}
	cancel()
	s.Close()
	// Its own goroutines, by their frames: other tests' sources still poll
	// (and open connections) while this runs, so a count says nothing.
	own := func() string {
		buf := make([]byte, 1<<20)
		var left []string
		for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
			if strings.Contains(g, "client.(*Soak)") && !strings.Contains(g, "TestSoakBounded") {
				left = append(left, g)
			}
		}
		return strings.Join(left, "\n\n")
	}
	for i := 0; i < 50 && own() != ""; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if left := own(); left != "" {
		t.Fatalf("the soak source left goroutines after Close:\n%s", left)
	}
}
