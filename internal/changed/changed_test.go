package changed

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestNotifyCoalesces(t *testing.T) {
	var s Signal
	c, stop := s.Subscribe()
	defer stop()
	for range 5 {
		s.Notify()
	}
	select {
	case <-c:
	default:
		t.Fatal("no wake after Notify")
	}
	select {
	case <-c:
		t.Fatal("five notifications made more than one wake")
	default:
	}
	stop()
	s.Notify()
	select {
	case <-c:
		t.Fatal("woken after the subscription ended")
	default:
	}
}

func TestNilSignal(t *testing.T) {
	var s *Signal
	s.Notify()
	c, stop := s.Subscribe()
	defer stop()
	if c != nil {
		t.Fatal("a nil Signal gave a channel")
	}
}

func TestDebounceSettlesAndKeepsTheGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Signal
		c, stop := s.Subscribe()
		defer stop()
		d := Debounce{Settle: 300 * time.Millisecond, Gap: time.Second}
		ctx := context.Background()
		start := time.Now()
		s.Notify()
		<-c
		s.Notify() // during the settle: the same look
		if !d.Wait(ctx, c) {
			t.Fatal("Wait ended early")
		}
		if got := time.Since(start); got != 300*time.Millisecond {
			t.Fatalf("first look after %v, want 300ms", got)
		}
		select {
		case <-c:
			t.Fatal("the wake during the settle was not dropped")
		default:
		}
		s.Notify()
		<-c
		d.Wait(ctx, c)
		if got := time.Since(start); got != 1300*time.Millisecond {
			t.Fatalf("second look after %v, want 1.3s (the gap)", got)
		}
	})
}
