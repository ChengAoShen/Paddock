package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// openHub is a Hub whose event stream sends n prompts, as a long
// session's backlog comes: a wait before the first (the Hub reading its
// log), pauses inside it (a slow link). header says where the backlog
// ends, as 0.0.20's Hub does; live are sent after the backlog.
type openHub struct {
	n      int
	header bool
	first  time.Duration // before the first event
	pause  time.Duration // every 50 events
	live   []int64       // seqs sent after the backlog (repeats allowed)

	mu     sync.Mutex
	sinces []int64
}

func (h *openHub) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		h.mu.Lock()
		h.sinces = append(h.sinces, since)
		h.mu.Unlock()
		if h.header {
			w.Header().Set("X-Paddock-Backlog", strconv.Itoa(max(h.n, int(since))))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fl := w.(http.Flusher)
		fl.Flush()
		send := func(seq int64) {
			b, _ := json.Marshal(AgentdEvent{Seq: seq, Kind: "prompt", Data: json.RawMessage(fmt.Sprintf(`{"text":"m%d"}`, seq))})
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", seq, b)
		}
		sleep := func(d time.Duration) { // ends with the request (a bubble does not wait out a sleep)
			select {
			case <-r.Context().Done():
			case <-time.After(d):
			}
		}
		if since < int64(h.n) {
			sleep(h.first)
		}
		for s := since + 1; s <= int64(h.n); s++ {
			send(s)
			if h.pause > 0 && s%50 == 0 {
				fl.Flush()
				sleep(h.pause)
			}
		}
		fl.Flush()
		for _, s := range h.live {
			if s > since {
				sleep(20 * time.Millisecond)
				send(s)
				fl.Flush()
			}
		}
		<-r.Context().Done()
	})
	return mux
}

// start serves the Hub on a real socket, for a test a synctest bubble
// cannot run (one that holds l.mu while time passes).
func (h *openHub) start(t *testing.T) *Live {
	srv := httptest.NewServer(h.handler())
	t.Cleanup(srv.Close)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	t.Cleanup(func() { l.Close() })
	return l
}

// live is a Live on the Hub served in process, for a synctest bubble.
func (h *openHub) inBubble(t *testing.T) *Live {
	l := NewLive(LiveOptions{Gateway: "http://hub", Agentd: "http://hub", HTTP: streamClient(h.handler())})
	t.Cleanup(func() { l.Close() })
	return l
}

// bubbled runs f in a synctest bubble with the app in front, and leaves
// a wake channel of no bubble for the tests after.
func bubbled(t *testing.T, f func(t *testing.T)) {
	synctest.Test(t, func(t *testing.T) {
		freshForeground()
		f(t)
	})
	freshForeground()
}

// streamClient serves h in process with each response streamed as it is
// written (handlerTransport's comes when the handler returns): a synctest
// bubble's stand-in for an httptest.Server.
func streamClient(h http.Handler) *http.Client {
	return &http.Client{Transport: streamTransport{h}, Timeout: 10 * time.Second}
}

type streamTransport struct{ h http.Handler }

func (s streamTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithCancel(r.Context())
	r = r.WithContext(ctx)
	pr, pw := io.Pipe()
	w := &streamWriter{header: http.Header{}, pw: pw, ready: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.h.ServeHTTP(w, r)
		w.WriteHeader(http.StatusOK)
		pw.Close()
	}()
	go func() {
		select {
		case <-ctx.Done(): // the client let go: the handler's writes fail
			pr.CloseWithError(ctx.Err())
		case <-done:
		}
	}()
	select {
	case <-w.ready:
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	}
	return &http.Response{Status: http.StatusText(w.code), StatusCode: w.code, Header: w.sent,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, ContentLength: -1,
		Body: streamBody{pr, cancel}, Request: r}, nil
}

type streamBody struct {
	*io.PipeReader
	cancel context.CancelFunc
}

func (b streamBody) Close() error { b.cancel(); return nil }

type streamWriter struct {
	header, sent http.Header
	pw           *io.PipeWriter
	code         int
	once         sync.Once
	ready        chan struct{}
}

func (w *streamWriter) Header() http.Header { return w.header }

func (w *streamWriter) WriteHeader(code int) {
	w.once.Do(func() {
		w.code, w.sent = code, w.header.Clone()
		close(w.ready)
	})
}

func (w *streamWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(b)
}

func (w *streamWriter) Flush() { w.WriteHeader(http.StatusOK) }

func (h *openHub) since() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]int64(nil), h.sinces...)
}

// watchOpen records, at each change of session id the pages are told
// of, how far its conversation had come.
func watchOpen(l *Live, id string) func() []int64 {
	var mu sync.Mutex
	var seen []int64
	ctx, cancel := context.WithCancel(context.Background())
	ch := l.Changes(ctx)
	go func() {
		for {
			var c Change
			select {
			case <-ctx.Done():
				return
			case c = <-ch:
			}
			if c.SessionID != id {
				continue
			}
			l.mu.Lock()
			var seq int64 = -1
			if lc := l.convs[id]; lc != nil {
				seq = lc.conv.Seq()
			}
			l.mu.Unlock()
			mu.Lock()
			seen = append(seen, seq)
			mu.Unlock()
		}
	}()
	return func() []int64 {
		time.Sleep(400 * time.Millisecond) // the pages are told once the stream is quiet
		cancel()
		mu.Lock()
		defer mu.Unlock()
		return append([]int64(nil), seen...)
	}
}

// Opening a long conversation shows it as it is now, at once: the first
// read has its latest messages, and the pages are never told of it half
// in (which drew it filling in from its first message).
func TestOpenShowsLatestAtOnce(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 600, header: true, first: 500 * time.Millisecond, pause: 200 * time.Millisecond}
		l := h.inBubble(t)
		seen := watchOpen(l, "s1")
		c := l.conv("s1")
		l.mu.Lock()
		last, items := c.Seq(), c.Window()
		l.mu.Unlock()
		if last != 600 {
			t.Fatalf("the first read had the conversation up to %d of 600", last)
		}
		if got := items[len(items)-1].Text; got != "m600" {
			t.Fatalf("latest item %q, want m600", got)
		}
		for _, s := range seen() {
			if s < 600 {
				t.Fatalf("the pages were told of the conversation half in (seq %d of 600)", s)
			}
		}
	})
}

// A conversation opened again after a while unused is not read again
// from its start: the stream goes on from the last seq folded.
func TestReopenGoesOnFromLastSeq(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 300, header: true}
		l := h.inBubble(t)
		l.conv("s1")
		l.idleConvs(0) // as after convIdle unused: no longer followed
		l.mu.Lock()
		followed := l.convs["s1"] != nil && l.convs["s1"].cancel != nil
		l.mu.Unlock()
		if followed {
			t.Fatal("still followed after idleConvs")
		}
		t0 := time.Now()
		c := l.conv("s1")
		if d := time.Since(t0); d > time.Second {
			t.Fatalf("reopening took %v", d)
		}
		l.mu.Lock()
		n := len(c.Window())
		l.mu.Unlock()
		if n == 0 {
			t.Fatal("reopened empty")
		}
		if s := h.since(); len(s) != 2 || s[0] != 0 || s[1] != 300 {
			t.Fatalf("streams asked since %v, want [0 300]", s)
		}
	})
}

// Only the keptConvs latest used of the conversations no longer followed
// are kept.
func TestKeptConvsBounded(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 3, header: true}
		l := h.inBubble(t)
		for i := range keptConvs + 3 {
			l.conv(fmt.Sprintf("s%d", i))
			time.Sleep(2 * time.Millisecond)
		}
		l.idleConvs(0)
		l.mu.Lock()
		defer l.mu.Unlock()
		if len(l.convs) != keptConvs {
			t.Fatalf("%d kept, want %d", len(l.convs), keptConvs)
		}
		if l.convs["s0"] != nil || l.convs[fmt.Sprintf("s%d", keptConvs+2)] == nil {
			t.Fatal("kept the wrong ones: the latest used stay")
		}
	})
}

// Older pages are read from one replay of the session, not one each.
func TestOlderPagesReplayOnce(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 700, header: true}
		l := h.inBubble(t)
		c := l.conv("s1")
		l.mu.Lock()
		first := c.Items()[0].ID
		l.mu.Unlock()
		ctx := context.Background()
		p1, err := l.Older(ctx, "s1", first, 100)
		if err != nil || len(p1) != 100 {
			t.Fatalf("first page: %d items, %v", len(p1), err)
		}
		if itemSeq(p1[len(p1)-1].ID) != itemSeq(first)-1 {
			t.Fatalf("first page ends at %s, want just before %s", p1[len(p1)-1].ID, first)
		}
		p2, err := l.Older(ctx, "s1", p1[0].ID, 100)
		if err != nil || len(p2) != 100 || itemSeq(p2[len(p2)-1].ID) != itemSeq(p1[0].ID)-1 {
			t.Fatalf("second page: %d items, %v", len(p2), err)
		}
		if s := h.since(); len(s) != 2 {
			t.Fatalf("streams asked %v: one follow and one replay", s)
		}
		l.dropConv("s1") // a rewind: the replay is read anew
		if _, err := l.Older(ctx, "s1", p1[0].ID, 100); err != nil {
			t.Fatal(err)
		}
		if s := h.since(); len(s) != 3 {
			t.Fatalf("streams asked %v after a drop", s)
		}
	})
}

// A Hub that does not say where the backlog ends (before 0.0.20) and is
// slow to send its first event is not taken as having none.
func TestOpenOldHubWaitsForFirstEvent(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 200, first: 700 * time.Millisecond}
		l := h.inBubble(t)
		c := l.conv("s1")
		l.mu.Lock()
		defer l.mu.Unlock()
		if c.Seq() != 200 {
			t.Fatalf("first read had seq %d of 200", c.Seq())
		}
	})
}

// Events after the backlog come once each and none is lost: one sent
// again across the backlog's end, and a reconnect, add nothing twice.
func TestOpenThenLiveEventsOnce(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 50, header: true, live: []int64{50, 51, 52, 52, 53}}
		l := h.inBubble(t)
		seen := watchOpen(l, "s1")
		c := l.conv("s1")
		deadline := time.Now().Add(3 * time.Second)
		for {
			l.mu.Lock()
			last := c.Seq()
			l.mu.Unlock()
			if last == 53 || time.Now().After(deadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		l.mu.Lock()
		var texts []string
		for _, it := range c.Window() {
			texts = append(texts, it.Text)
		}
		l.mu.Unlock()
		if len(texts) != 53 || texts[49] != "m50" || texts[50] != "m51" || texts[52] != "m53" {
			t.Fatalf("%d items, the last %v", len(texts), texts[max(0, len(texts)-5):])
		}
		if s := seen(); len(s) == 0 || s[len(s)-1] != 53 {
			t.Fatalf("pages told %v: the live events too", s)
		}
	})
}

// A follow stopped (idleConvs, dropConv, Close) folds nothing after: an
// event it had in hand when stopped, folded after a new follow began
// from the last seq, would make that one skip the events before it.
func TestStoppedFollowFoldsNothing(t *testing.T) {
	h := &openHub{n: 10, header: true, live: []int64{11}}
	l := h.start(t)
	c := l.conv("s1")
	l.mu.Lock()
	// the live event comes in and its follow waits for l.mu
	time.Sleep(300 * time.Millisecond)
	l.convs["s1"].stop()
	l.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	if c.Seq() != 10 {
		t.Fatalf("a stopped follow folded up to seq %d", c.Seq())
	}
}

// A page that no longer wants a conversation (its read ended) is not
// held for the whole of a long history; nor is a phone's notice.
func TestConvWaitEndsWithPage(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 20, header: true, first: 3 * time.Second}
		l := h.inBubble(t)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		t0 := time.Now()
		l.convWithin(ctx, "s1", convWait)
		if d := time.Since(t0); d > time.Second {
			t.Fatalf("the read waited %v after its page let go", d)
		}
		t0 = time.Now()
		l.CompletionText("s2")
		if d := time.Since(t0); d > completionWait+time.Second {
			t.Fatalf("CompletionText waited %v", d)
		}
	})
}

// Older pages over a slow link (pauses in the stream) are whole, and a
// replay cut short is not kept for the pages after.
func TestOlderPagesSlowLink(t *testing.T) {
	bubbled(t, func(t *testing.T) {
		h := &openHub{n: 400, header: true, pause: 400 * time.Millisecond}
		l := h.inBubble(t)
		c := l.conv("s1")
		l.mu.Lock()
		first := c.Items()[0].ID
		l.mu.Unlock()
		end := itemSeq(first)
		if end < 60 {
			t.Fatalf("window starts at %s: too few older items for the test", first)
		}
		p, err := l.Older(context.Background(), "s1", first, end)
		// all of them: from the first item to the one just before the window
		if err != nil || len(p) < end-1 || itemSeq(p[0].ID) > 1 || itemSeq(p[len(p)-1].ID) != end-1 {
			t.Fatalf("older page over a slow link: %d items before %s, %v", len(p), first, err)
		}
	})
}
