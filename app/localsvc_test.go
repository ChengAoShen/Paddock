package main

import (
	"sync/atomic"
	"testing"
	"time"
)

// Quitting closes this machine's services once, and waits for them a
// bounded time: a close that hangs does not keep the app from ending.
func TestCloseLocalOnceBounded(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	localMu.Lock()
	localStop = func() { calls.Add(1); <-release } // hangs until the test ends
	localMu.Unlock()
	start := time.Now()
	closeLocal(200 * time.Millisecond)
	if d := time.Since(start); d < 200*time.Millisecond || d > 2*time.Second {
		t.Fatalf("closeLocal returned after %v, want about 200ms", d)
	}
	closeLocal(200 * time.Millisecond) // a second call closes nothing again
	if n := calls.Load(); n != 1 {
		t.Fatalf("Close called %d times, want 1", n)
	}

	// A close that finishes is waited for, not the whole bound.
	localMu.Lock()
	localStop = func() { calls.Add(1) }
	localMu.Unlock()
	start = time.Now()
	closeLocal(5 * time.Second)
	if d := time.Since(start); d > time.Second || calls.Load() != 2 {
		t.Fatalf("a quick close: %v, %d calls", d, calls.Load())
	}
}
