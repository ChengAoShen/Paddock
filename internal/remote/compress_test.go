package remote

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// Through the relay a 0.0.22 device asks for zstd and the Hub compresses
// its answers (fewer, smaller relayed messages); the app reads them as
// before. Event streams are compressed too, and still stream.
func TestRelayAnswersAreCompressed(t *testing.T) {
	e := newEnv(t)
	big := strings.Repeat(`{"id":"s1","title":"a conversation","status":"idle"},`, 2000)
	var gotEncoding string
	e.srv.Handle("big", pairing.PermView, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, big)
	}))
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteRelay)
	c := connect(t, dev, store, rec, relay.RouteRelay, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	before := e.rl.Received()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://big/x", nil)
	resp, err := c.HTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != big {
		t.Fatalf("got %d bytes, want %d", len(b), len(big))
	}
	if gotEncoding != "zstd, gzip" {
		t.Fatalf("Accept-Encoding %q", gotEncoding)
	}
	// 106 KB of JSON: three batches uncompressed, one compressed.
	time.Sleep(time.Second)
	if n := e.rl.Received() - before; n > 4 {
		t.Fatalf("the answer took %d relay messages", n)
	}
	// An event stream is compressed, and still streams.
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, "http://agentd/v1/sessions/s1/events", nil)
	resp, err = c.HTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "data: event") {
		t.Fatalf("events: %q", b)
	}
}

// The encoding is chosen per answer: zstd when asked, gzip for a device
// that asks only for it (no event stream then), and an answer too short
// to gain goes as it is.
func TestCompressChoice(t *testing.T) {
	big := strings.Repeat(`{"id":"s1","status":"idle"},`, 50)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/small":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: a\n\n")
			w.(http.Flusher).Flush()
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, big)
		}
	})
	for _, c := range []struct{ ask, path, want string }{
		{"zstd, gzip", "/big", "zstd"}, {"gzip", "/big", "gzip"}, {"", "/big", ""},
		{"zstd, gzip", "/small", ""}, {"zstd, gzip", "/events", "zstd"}, {"gzip", "/events", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, c.path, nil)
		if c.ask != "" {
			r.Header.Set("Accept-Encoding", c.ask)
		}
		w := httptest.NewRecorder()
		serveGzip(h, w, r)
		if got := w.Header().Get("Content-Encoding"); got != c.want {
			t.Errorf("%s asking %q: encoding %q, want %q", c.path, c.ask, got, c.want)
		}
		resp := w.Result()
		resp.Body = io.NopCloser(w.Body)
		switch c.want {
		case "zstd":
			resp.Body = &unzstdBody{body: resp.Body}
		case "gzip":
			resp.Body = &gunzipBody{body: resp.Body}
		}
		b, err := io.ReadAll(resp.Body)
		if err != nil || len(b) == 0 {
			t.Errorf("%s asking %q: %v, %q", c.path, c.ask, err, b)
		}
	}
}
