package mux

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/secure"
)

// countT counts the frames a session sends.
type countT struct {
	pipeT
	n *atomic.Int64
}

func (c countT) Send(b []byte) error { c.n.Add(1); return c.pipeT.Send(b) }

func quietPair(ca, cb Config) (a, b *Session, sentA, sentB *atomic.Int64) {
	pa, pb := secure.Pipe()
	sentA, sentB = new(atomic.Int64), new(atomic.Int64)
	ca.Client = true
	return New(countT{pipeT{pa}, sentA}, ca), New(countT{pipeT{pb}, sentB}, cb), sentA, sentB
}

func alive(s *Session) bool {
	select {
	case <-s.Done():
		return false
	default:
		return true
	}
}

// Two quiet ends (a device and a Hub of 0.0.22 through the relay) send
// nothing while nothing happens, and the Hub's end goes only after Idle.
func TestQuietSessionsSendNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dev, hub, sentD, sentH := quietPair(Config{Quiet: true}, Config{Quiet: true, Idle: 30 * time.Minute})
		time.Sleep(29 * time.Minute)
		synctest.Wait()
		if n := sentD.Load() + sentH.Load(); n != 0 {
			t.Fatalf("idle quiet sessions sent %d frames", n)
		}
		if !alive(dev) || !alive(hub) {
			t.Fatal("a quiet session ended before its idle time")
		}
		if dev.SinceSent() < 29*time.Minute {
			t.Fatalf("SinceSent %v", dev.SinceSent())
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if alive(hub) {
			t.Fatal("the Hub kept a session nothing came on for its idle time")
		}
		dev.Close()
	})
}

// A device from before 0.0.22 pings every 15 s and ends its session when
// nothing answers for 45 s; a quiet Hub answers its pings, and keeps the
// session while they come. And the other way round: a quiet device with a
// Hub from before, which pings.
func TestQuietWithAnOlderPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old, hub, _, _ := quietPair(Config{}, Config{Quiet: true, Idle: DefaultIdle})
		dev, oldHub, _, _ := quietPair(Config{Quiet: true}, Config{})
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		for _, s := range []*Session{old, hub, dev, oldHub} {
			if !alive(s) {
				t.Fatal("a session with an older peer ended")
			}
		}
		old.Close()
		dev.Close()
	})
}
