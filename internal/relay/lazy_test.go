package relay

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

// A reply streaming to a 0.0.22 peer (ten messages a second for a
// minute) crosses the relay in a few messages a second at most, the
// peer's lazy acknowledgements included, and all of it is acknowledged.
func TestStreamToALazyPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPipe(false)
		p.pump(t, 1)
		synctest.Wait()
		if !p.a.lazy.Load() || !p.b.lazy.Load() {
			t.Fatal("0.0.22 ends did not agree on lazy acknowledgements")
		}
		go func() {
			for i := 0; i < 600; i++ {
				if _, err := p.b.ReadMsg(); err != nil {
					return
				}
			}
		}()
		time.Sleep(5 * time.Second)
		before := p.msgs.Load()
		for i := 0; i < 600; i++ {
			if err := p.a.WriteMsg([]byte(fmt.Sprintf("word %d", i))); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(ackDelayLazy + batchBusyMax + time.Second)
		synctest.Wait()
		n := p.msgs.Load() - before
		if n > 100 {
			t.Fatalf("a minute of streaming took %d relay messages", n)
		}
		t.Logf("a minute of streaming: %d relay messages", n)
		p.a.mu.Lock()
		left := len(p.a.unacked)
		p.a.mu.Unlock()
		if left != 0 {
			t.Fatalf("%d frames left unacknowledged", left)
		}
		p.shut()
	})
}

// A peer from 0.0.14 to 0.0.21 takes batches but resends after 2 s: it
// is never told it is lazy, and what it sends is acknowledged well within
// its 2 s.
func TestAcksToAPeerBeforeLazy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPipe(false)
		p.b.caps = capBatch // the 0.0.21 end
		p.pump(t, 1)
		synctest.Wait()
		if !p.a.batching.Load() || p.a.lazy.Load() {
			t.Fatalf("batching %v lazy %v with a 0.0.21 peer", p.a.batching.Load(), p.a.lazy.Load())
		}
		go func() {
			for {
				if _, err := p.a.ReadMsg(); err != nil {
					return
				}
			}
		}()
		start := time.Now()
		if err := p.b.WriteMsg([]byte("from 0.0.21")); err != nil {
			t.Fatal(err)
		}
		for {
			p.b.mu.Lock()
			left := len(p.b.unacked)
			p.b.mu.Unlock()
			if left == 0 {
				break
			}
			if time.Since(start) > time.Second {
				t.Fatal("a 0.0.21 peer waited more than a second for its ACK")
			}
			time.Sleep(10 * time.Millisecond)
		}
		p.shut()
	})
}
