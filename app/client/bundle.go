package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Bundled reads (the Hub's POST http://hub/v1/bundle, internal/remote/
// bundle.go). Through the relay each request is a round trip of billed
// messages, and a workspace read was twenty of them in three rounds. Now
// a Live of a remote Hub asks, in one request, for every read its last
// read of the same kind made (a workspace read, the probe), naming the
// tag of each answer it has; the Hub answers all at once, 304 for those
// unchanged. The reads then take their answers from the bundle instead of
// the network (bundleTransport), and anything new is read as before, and
// bundled the next time. A Hub without bundles answers 404: asked again
// after bundleRetry.

const bundleRetry = 10 * time.Minute

type bundleKey struct{}

// readBundle is one read's bundle: the answers fetched ahead, and the
// URLs read under it (for the next bundle of its kind).
type readBundle struct {
	kind string
	mu   sync.Mutex
	got  map[string]*bundledAnswer
	read []string
}

type bundledAnswer struct {
	status int
	header http.Header
	body   []byte
	etag   string
}

// bundles is a Live's bundle state.
type bundles struct {
	mu   sync.Mutex
	urls map[string][]string       // kind → the URLs its last read made
	have map[string]*bundledAnswer // URL → the last answer, by its tag
	none time.Time                 // the Hub said it has no bundles
	// watch is the Hub's watch of this device's reads (watch.go): while
	// it is on, an answer kept is the Hub's answer still unless it is
	// stale (the Hub said it changed). "" when not watched.
	watch string
	// writes is Live.writes at the last read: a write since makes every
	// kept answer stale.
	writes uint64
	stale  map[string]bool
	// asked is when a bundle last went to the Hub (the safety read is
	// due watchSafety after it).
	asked time.Time
}

// withBundle fetches the bundle for a read of kind and puts it in ctx.
// Nothing is fetched for a Live of this machine, a Hub without bundles,
// or the first read of a kind.
func (l *Live) withBundle(ctx context.Context, kind string) context.Context {
	if l.bundleURL == "" {
		return ctx
	}
	b := &readBundle{kind: kind}
	ctx = context.WithValue(ctx, bundleKey{}, b)
	l.bnd.mu.Lock()
	// What this device changed on the Hub is asked for again now, not
	// when the Hub's notice of it comes.
	if w := l.writes.Load(); w != l.bnd.writes {
		l.bnd.writes = w
		l.staleAllLocked()
	}
	urls := l.bnd.urls[kind]
	skip := !l.bnd.none.IsZero() && time.Since(l.bnd.none) < bundleRetry
	req := struct {
		Get   []bundleGet `json:"get"`
		Watch bool        `json:"watch"`
	}{Watch: true}
	watched := l.bnd.watch
	got := map[string]*bundledAnswer{}
	for _, u := range urls {
		a := l.bnd.have[u]
		if watched != "" && a != nil && !l.bnd.stale[u] {
			got[u] = a // the Hub would have said it changed
			continue
		}
		g := bundleGet{URL: u}
		if a != nil {
			g.ETag = a.etag
		}
		req.Get = append(req.Get, g)
	}
	partial := len(got) > 0
	l.bnd.mu.Unlock()
	if skip || len(urls) < 2 {
		return ctx
	}
	b.got = got
	if len(req.Get) == 0 {
		return ctx // nothing changed since the last read: nothing asked
	}
	body, _ := json.Marshal(req)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, l.bundleURL+"/v1/bundle", bytes.NewReader(body))
	if err != nil {
		return ctx
	}
	r.Header.Set("Content-Type", "application/json")
	l.noteAsked()
	res, err := l.raw.RoundTrip(r) // not a write (writeTracker), and not itself bundled
	if err != nil && ctx.Err() == nil {
		// once more: a stream of a session that just ended (a phone back
		// in front); the bundle only reads
		r, _ = http.NewRequestWithContext(ctx, http.MethodPost, l.bundleURL+"/v1/bundle", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		res, err = l.raw.RoundTrip(r)
	}
	if err != nil {
		return ctx
	}
	defer res.Body.Close()
	if missingRoute(res.StatusCode) { // a Hub before 0.0.22 (oldhub.go)
		l.bnd.mu.Lock()
		l.bnd.none = time.Now()
		l.bnd.mu.Unlock()
		return ctx
	}
	var out struct {
		Answers []bundleAnswerWire `json:"answers"`
		Watch   string             `json:"watch"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(&out) != nil || len(out.Answers) != len(req.Get) {
		b.got = nil
		return ctx
	}
	l.bnd.mu.Lock()
	if l.bnd.have == nil {
		l.bnd.have = map[string]*bundledAnswer{}
	}
	if partial && out.Watch != watched {
		// Another session (the Hub restarted, the link was made again):
		// what it did not watch is read again at once, with its tags.
		l.staleAllLocked()
		defer l.wake()
	}
	l.bnd.watch = out.Watch
	for i, a := range out.Answers {
		u := req.Get[i].URL
		delete(l.bnd.stale, u)
		switch {
		case a.Status == http.StatusNotModified:
			if h := l.bnd.have[u]; h != nil && h.etag == a.ETag {
				got[u] = h
			}
		case a.Status > 0:
			h := http.Header{}
			if a.Type != "" {
				h.Set("Content-Type", a.Type)
			}
			for k, v := range a.Header {
				h.Set(k, v)
			}
			body := a.Body
			if a.JSON != nil {
				body = a.JSON
			}
			ans := &bundledAnswer{status: a.Status, header: h, body: body, etag: a.ETag}
			got[u] = ans
			if a.ETag != "" && keptStatus(a.Status) {
				l.bnd.have[u] = ans
			} else {
				delete(l.bnd.have, u)
			}
		}
	}
	l.bnd.mu.Unlock()
	return ctx
}

// keptStatus is remote.WatchKept: an answer kept, and watched by the
// Hub: a read's, or that the Hub has no such part (asked again only when
// that changes).
func keptStatus(status int) bool {
	return status == http.StatusOK || status == http.StatusNotFound || status == http.StatusMethodNotAllowed
}

// stillWatched asks the Hub, in one small round trip, whether it still
// watches this device's reads under the watch it named (the long safety
// read; what changed then comes as a notice). False when it does not (a
// new session: everything is read again) or did not answer.
func (l *Live) stillWatched(ctx context.Context) bool {
	l.bnd.mu.Lock()
	watched := l.bnd.watch
	urls := l.bnd.urls["workspace"]
	whole := len(urls) > 0
	for _, u := range urls {
		whole = whole && l.bnd.have[u] != nil
	}
	l.bnd.mu.Unlock()
	if watched == "" || l.bundleURL == "" || !whole {
		return false // not every part of a workspace read is watched yet
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, l.bundleURL+"/v1/bundle", bytes.NewReader([]byte(`{"get":[],"watch":true}`)))
	if err != nil {
		return false
	}
	r.Header.Set("Content-Type", "application/json")
	l.noteAsked()
	res, err := l.raw.RoundTrip(r)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var out struct {
		Watch string `json:"watch"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil {
		return false
	}
	return out.Watch == watched
}

func (l *Live) noteAsked() {
	l.bnd.mu.Lock()
	l.bnd.asked = time.Now()
	l.bnd.mu.Unlock()
}

// safetyIn is how long until the safety read is due: watchSafety after
// the Hub was last asked (a read the notices answered asks nothing, and
// the session must hear from this device before the Hub ends a quiet one).
func (l *Live) safetyIn() time.Duration {
	l.bnd.mu.Lock()
	defer l.bnd.mu.Unlock()
	return max(time.Second, watchSafety-time.Since(l.bnd.asked))
}

// staleAllLocked: every answer kept is to be asked again (with its tag).
func (l *Live) staleAllLocked() {
	if l.bnd.stale == nil {
		l.bnd.stale = map[string]bool{}
	}
	for u := range l.bnd.have {
		l.bnd.stale[u] = true
	}
}

// staleAll is staleAllLocked, for a read that checks everything (the
// app back in front, the long safety read).
func (l *Live) staleAll() {
	l.bnd.mu.Lock()
	l.staleAllLocked()
	l.bnd.mu.Unlock()
}

// watched says whether the Hub tells this device what changed.
func (l *Live) watched() bool {
	l.bnd.mu.Lock()
	defer l.bnd.mu.Unlock()
	return l.bnd.watch != "" && (l.bnd.none.IsZero() || time.Since(l.bnd.none) >= bundleRetry)
}

// doneBundle keeps the URLs the read under ctx made, for the next bundle
// of its kind; the answers kept are those of URLs some kind still reads.
func (l *Live) doneBundle(ctx context.Context) {
	b, _ := ctx.Value(bundleKey{}).(*readBundle)
	if b == nil {
		return
	}
	b.mu.Lock()
	read := slices.Clone(b.read)
	b.mu.Unlock()
	slices.Sort(read)
	read = slices.Compact(read)
	if len(read) > 60 {
		read = read[:60]
	}
	l.bnd.mu.Lock()
	defer l.bnd.mu.Unlock()
	if l.bnd.urls == nil {
		l.bnd.urls = map[string][]string{}
	}
	if l.bnd.watch != "" {
		// Watched, a read takes what it can from the answers kept, and
		// some reads skip a part they kept themselves (the snapshot):
		// the parts read before stay in the next bundle, so the Hub keeps
		// watching them, as many as fit.
		for _, u := range l.bnd.urls[b.kind] {
			if len(read) >= 60 {
				break
			}
			if !slices.Contains(read, u) {
				read = append(read, u)
			}
		}
		slices.Sort(read)
	}
	l.bnd.urls[b.kind] = read
	for u := range l.bnd.have {
		used := false
		for _, us := range l.bnd.urls {
			used = used || slices.Contains(us, u)
		}
		if !used {
			delete(l.bnd.have, u)
		}
	}
}

type bundleGet struct {
	URL  string `json:"url"`
	ETag string `json:"etag,omitempty"`
}

type bundleAnswerWire struct {
	Status int               `json:"status"`
	ETag   string            `json:"etag"`
	Type   string            `json:"type"`
	Header map[string]string `json:"header"`
	JSON   json.RawMessage   `json:"json"`
	Body   []byte            `json:"body"`
}

// bundleTransport answers a read from its bundle when it has it, and
// notes the reads made under one.
type bundleTransport struct {
	next http.RoundTripper
}

func (t bundleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := r.Context().Value(bundleKey{}).(*readBundle)
	if b == nil || r.Method != http.MethodGet || r.Header.Get("Accept") == "text/event-stream" {
		return t.next.RoundTrip(r)
	}
	u := r.URL.String()
	b.mu.Lock()
	b.read = append(b.read, u)
	a := b.got[u]
	b.mu.Unlock()
	if a == nil {
		return t.next.RoundTrip(r)
	}
	h := a.header.Clone()
	h.Set("Content-Length", strconv.Itoa(len(a.body)))
	return &http.Response{Status: strconv.Itoa(a.status) + " " + http.StatusText(a.status), StatusCode: a.status,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: h, Body: io.NopCloser(bytes.NewReader(a.body)),
		ContentLength: int64(len(a.body)), Request: r}, nil
}

func (t bundleTransport) CloseIdleConnections() {
	if ci, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		ci.CloseIdleConnections()
	}
}
