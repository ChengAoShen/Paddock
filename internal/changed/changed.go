// Package changed tells loops that wait on data their own process
// produces that it may have changed, so they sleep until it does instead
// of polling. A Signal is notified by whoever writes (agentd on a session
// event or an approval, the store on a message, the pairing registry on a
// write); each waiting loop subscribes and looks again once its channel
// fires. Notify never blocks, and a subscriber holds at most one pending
// wake: many notifications before the loop looks are one look.
package changed

import (
	"context"
	"sync"
	"time"
)

// Signal is a change notification with any number of subscribers. The
// zero value is ready; a nil *Signal is never notified.
type Signal struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

// Notify wakes every subscriber (never blocks).
func (s *Signal) Notify() {
	if s == nil {
		return
	}
	s.mu.Lock()
	for c := range s.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

// Subscribe returns a channel that receives after each Notify (at most
// one wake pending), and the function that ends the subscription. On a
// nil Signal the channel never fires.
func (s *Signal) Subscribe() (<-chan struct{}, func()) {
	if s == nil {
		return nil, func() {}
	}
	c := make(chan struct{}, 1)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan struct{}]struct{}{}
	}
	s.subs[c] = struct{}{}
	s.mu.Unlock()
	return c, func() {
		s.mu.Lock()
		delete(s.subs, c)
		s.mu.Unlock()
	}
}

// Settle waits d after a wake and drops the wakes that came meanwhile, so
// a burst of changes is one look. It reports false when ctx ended first.
func Settle(ctx context.Context, c <-chan struct{}, d time.Duration) bool {
	if d > 0 {
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C:
		}
	}
	select {
	case <-c:
	default:
	}
	return ctx.Err() == nil
}

// Debounce is how long a loop woken by a Signal waits before it looks
// (Settle), and the least time between two looks it makes: a burst of
// changes is one look, and a busy Hub looks at most once a Gap.
type Debounce struct {
	Settle time.Duration // wait after a wake (300 ms)
	Gap    time.Duration // least time between looks (1 s)
	last   time.Time
}

// Wait is Settle for the wait due now: the longer of d.Settle and what is
// left of d.Gap since the last look. It records this look.
func (d *Debounce) Wait(ctx context.Context, c <-chan struct{}) bool {
	w := d.Settle
	if !d.last.IsZero() {
		if left := d.Gap - time.Since(d.last); left > w {
			w = left
		}
	}
	ok := Settle(ctx, c, w)
	d.last = time.Now()
	return ok
}

// Looked records a look made without a wake (a safety-net timer), for
// the gap.
func (d *Debounce) Looked() { d.last = time.Now() }
