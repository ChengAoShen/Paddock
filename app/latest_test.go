package main

import (
	"testing"
	"time"
)

// put returns while do is still busy, and the last value is the one told.
func TestLatestNeverWaits(t *testing.T) {
	busy, got := make(chan struct{}), make(chan int, 10)
	l := newLatest(func(v int) { <-busy; got <- v })
	done := make(chan struct{})
	go func() {
		for i := range 5 {
			l.put(i)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("put waited for do")
	}
	close(busy)
	for last := -1; last != 4; {
		select {
		case last = <-got:
		case <-time.After(5 * time.Second):
			t.Fatalf("the last value never came, %d did", last)
		}
	}
}
