package relay

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestBatchFrameRoundTrip(t *testing.T) {
	s := newSessionID()
	in := [][]byte{chFrame(s, chData, 1, []byte("a")), chFrame(s, chAck, 7, nil), chFrame(s, chData, 2, bytes.Repeat([]byte("x"), 1000))}
	b := batchFrame(s, in)
	sess, kind, _, body, ok := parseChFrame(b)
	if !ok || sess != s || kind != chBatch {
		t.Fatalf("header: %v %d", ok, kind)
	}
	var out [][]byte
	unbatch(body, func(f []byte) { out = append(out, f) })
	if len(out) != len(in) {
		t.Fatalf("got %d frames", len(out))
	}
	for i := range in {
		if !bytes.Equal(in[i], out[i]) {
			t.Fatalf("frame %d differs", i)
		}
	}
	// Truncated, too short, and nested batches stop or are left out.
	unbatch(body[:len(body)-1], func(f []byte) { out = append(out, f) })
	if len(out) != len(in)+2 {
		t.Fatalf("truncated: %d", len(out))
	}
	n := 0
	unbatch(batchFrame(s, [][]byte{b})[chHeader:], func([]byte) { n++ })
	unbatch([]byte{0, 0, 0, 3, 1, 2, 3}, func([]byte) { n++ })
	if n != 0 {
		t.Fatal("nested or short frames were let through")
	}
}

// pipe joins two channels as the relay would, counting the messages that
// cross it. legacy makes b behave as a 0.0.13 peer: it ignores CAPS and
// BATCH (as its handle did, with no case for them) and never announces.
type pipe struct {
	a, b     *channel
	msgs     atomic.Int64
	batches  atomic.Int64
	toLegacy atomic.Int64 // CAPS or BATCH reaching the legacy end
	queues   []chan []byte
}

// shut ends both channels and the goroutines carrying their frames.
func (p *pipe) shut() {
	p.a.Close()
	p.b.Close()
	time.Sleep(batchBusyMax + time.Second) // what was queued leaves
	for _, q := range p.queues {
		close(q)
	}
}

func newPipe(legacy bool) *pipe {
	p := &pipe{}
	// One queue per direction, delivered in order, as over the relay.
	link := func(to **channel, toLegacy bool) func([]byte) error {
		q := make(chan []byte, 1<<14)
		p.queues = append(p.queues, q)
		go func() {
			for f := range q {
				_, kind, seq, body, _ := parseChFrame(f)
				(*to).handle(kind, seq, body)
			}
		}()
		return func(f []byte) error {
			_, kind, _, _, _ := parseChFrame(f)
			if toLegacy && (kind == chCaps || kind == chBatch) {
				p.toLegacy.Add(1)
				return nil // 0.0.13's handle has no case for them
			}
			if !toLegacy && legacy && kind == chCaps {
				return nil // a legacy end never sends one
			}
			p.msgs.Add(1)
			if kind == chBatch {
				p.batches.Add(1)
			}
			q <- append([]byte(nil), f...)
			return nil
		}
	}
	sess := newSessionID()
	p.a = newChannel(sess, link(&p.b, legacy))
	p.b = newChannel(sess, link(&p.a, false))
	p.a.announceFirst = true
	return p
}

// pump writes n messages a→b and reads them in order.
func (p *pipe) pump(t *testing.T, n int) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		for i := 0; i < n; i++ {
			m, err := p.b.ReadMsg()
			if err != nil {
				done <- err
				return
			}
			if want := fmt.Sprintf("m%d", i); string(m) != want {
				done <- fmt.Errorf("got %q, want %q", m, want)
				return
			}
		}
		done <- nil
	}()
	for i := 0; i < n; i++ {
		if err := p.a.WriteMsg([]byte(fmt.Sprintf("m%d", i))); err != nil {
			t.Fatal(err)
		}
		if i%10 == 0 {
			time.Sleep(time.Millisecond) // a stream, not one burst
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
}

func TestChannelsNegotiateBatching(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPipe(false)
		p.pump(t, 1)
		synctest.Wait()
		if !p.a.batching.Load() || !p.b.batching.Load() {
			t.Fatal("the ends did not agree on batching")
		}
		before := p.msgs.Load()
		p.pump(t, 300)
		time.Sleep(ackDelayLazy + batchBusyMax + 50*time.Millisecond) // the last ACK
		synctest.Wait()
		used := p.msgs.Load() - before
		if used > 60 {
			t.Fatalf("300 messages took %d relay messages with batching", used)
		}
		if p.batches.Load() == 0 {
			t.Fatal("no batch was sent")
		}
		p.a.mu.Lock()
		left := len(p.a.unacked)
		p.a.mu.Unlock()
		if left != 0 {
			t.Fatalf("%d frames left unacknowledged", left)
		}
		p.shut()
	})
}

func TestChannelNeverBatchesToALegacyPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPipe(true)
		p.pump(t, 300)
		time.Sleep(ackDelay + 50*time.Millisecond)
		p.a.reconnected()
		p.b.reconnected()
		p.pump(t, 10)
		if p.a.batching.Load() {
			t.Fatal("batching with a peer that never announced")
		}
		if p.batches.Load() != 0 {
			t.Fatal("a batch reached a legacy peer")
		}
		// Only CAPS reach it (ignored, as 0.0.13 does): never a BATCH.
		if p.toLegacy.Load() == 0 {
			t.Fatal("the new end never announced")
		}
		p.shut()
	})
}

func TestBatchingKeepsCloseLast(t *testing.T) {
	p := newPipe(false)
	p.pump(t, 1)
	waitFor(t, func() bool { return p.a.batching.Load() })
	go func() {
		for {
			if _, err := p.b.ReadMsg(); err != nil {
				return
			}
		}
	}()
	for i := 0; i < 5; i++ {
		_ = p.a.WriteMsg([]byte("last words"))
	}
	p.a.Close()
	select {
	case <-p.b.done:
	case <-time.After(2 * time.Second):
		t.Fatal("CLOSE did not arrive")
	}
}

func TestReconnectResendsOnlyWhatIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		c := newChannel(newSessionID(), func([]byte) error { sent.Add(1); return nil })
		for i := 0; i < 10; i++ {
			_ = c.WriteMsg([]byte("x"))
		}
		sent.Store(0)
		c.reconnected()
		// The other end acknowledges 8 of them within the grace period.
		c.handle(chAck, 8, nil)
		time.Sleep(reconnectGrace + 100*time.Millisecond)
		synctest.Wait()
		if n := sent.Load(); n != 2 {
			t.Fatalf("resent %d frames after reconnect, want 2", n)
		}
		c.Close()
	})
}

// A relay (or a proxy before it) that does not answer protocol pings: the
// link falls back to the text "ping", and is dropped when nothing at all
// comes back.
func TestPingFallsBackToTextPing(t *testing.T) {
	var texts atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		// Reading would answer protocol pings: wait, then count what came.
		time.Sleep(300 * time.Millisecond)
		for {
			typ, p, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			if typ == websocket.MessageText && string(p) == "ping" {
				texts.Add(1)
			}
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	start := time.Now()
	done := make(chan struct{})
	go func() {
		pingLink(ctx, c, func() time.Time { return start }, 50*time.Millisecond, 30*time.Millisecond)
		close(done)
	}()
	select {
	case <-done: // dropped as idle: nothing but pongs came back
	case <-time.After(3 * time.Second):
		t.Fatal("a quiet link was not dropped")
	}
	waitFor(t, func() bool { return texts.Load() > 0 })
}

func TestHubNotesTheRelaysDailyLimit(t *testing.T) {
	f := setup(t)
	if f.link.LimitReached() {
		t.Fatal("limited from the start")
	}
	f.srv.TellHub(`{"t":"limit","day":"2000-01-01","count":5,"cap":4}`)
	time.Sleep(50 * time.Millisecond)
	if f.link.LimitReached() {
		t.Fatal("an old day's limit counts today")
	}
	today := time.Now().UTC().Format(time.DateOnly)
	f.srv.TellHub(`{"t":"limit","day":"` + today + `","count":5,"cap":4}`)
	waitFor(t, f.link.LimitReached)
}
