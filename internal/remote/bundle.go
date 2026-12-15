package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// A bundle is several reads of the Hub's services (agentd, gateway, hub)
// asked in one request and answered in one (0.0.22). Through the relay
// each request is a round trip of billed messages, and a workspace read
// was twenty of them, in three rounds. Each read may name the tag (etag)
// of the answer the device has: an answer still the same comes back as
// 304 with no body, so a board that did not change costs one small round
// trip. Each read is served as the device's own request would be, with
// its permission. A Hub from before answers 404 and the device reads one
// by one as before.
//
//	POST http://hub/v1/bundle  {"get":[{"url":"http://agentd/v1/sessions","etag":"…"},…]}
//	→ {"answers":[{"status":200,"etag":"…","type":"application/json","json":…},
//	              {"status":304},
//	              {"status":200,"etag":"…","type":"text/plain","body":"<base64>"}, …]}
//
// An answer the bundle cannot carry (an event stream, more than
// BundleMaxBody) has status 0: the device asks for it on its own.
//
// {"get":[],"watch":true} asks only whether the session still watches
// (watch.go): the answer names its watch, and every watched read is
// checked at once, what changed told by a notice.
//
// {"get":[],"away":true} says the device went to the background (a phone
// on the LAN or a direct link; on the relay, the relay tells): it is told
// nothing, and pushed to, until its next bundle.

// BundleRequest is a bundle's request.
type BundleRequest struct {
	Get []BundleGet `json:"get"`
	// Watch asks the Hub to tell this session when any of these answers
	// changes (watch.go, 0.0.22); a Hub from before ignores it.
	Watch bool `json:"watch,omitempty"`
	// Away says the device went to the background (0.0.22); a Hub from
	// before answers an empty bundle.
	Away bool `json:"away,omitempty"`
}

// BundleGet is one read in a bundle.
type BundleGet struct {
	URL  string `json:"url"`
	ETag string `json:"etag,omitempty"`
}

// BundleResponse is a bundle's answer: one per read, in order.
type BundleResponse struct {
	Answers []BundleAnswer `json:"answers"`
	// Watch names the session's watch, when asked for: the reads asked
	// before under another name are not watched (a new session).
	Watch string `json:"watch,omitempty"`
}

// BundleAnswer is one read's answer.
type BundleAnswer struct {
	Status int    `json:"status"`
	ETag   string `json:"etag,omitempty"`
	Type   string `json:"type,omitempty"`
	// Header holds the answer's X-Paddock-* headers.
	Header map[string]string `json:"header,omitempty"`
	JSON   json.RawMessage   `json:"json,omitempty"`
	Body   []byte            `json:"body,omitempty"`
}

// Bundle limits.
const (
	BundleMaxReads = 64
	BundleMaxBody  = 4 << 20
	bundleWorkers  = 8
	bundleTimeout  = 10 * time.Second
)

// BundleETag is the tag of an answer's body.
func BundleETag(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:16])
}

func (s *Server) serveBundle(w http.ResponseWriter, r *http.Request) {
	c, ok := r.Context().Value(connKey{}).(*deviceConn)
	if !ok {
		http.Error(w, "no device", http.StatusInternalServerError)
		return
	}
	var req BundleRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Get) > BundleMaxReads {
		http.Error(w, "too many reads in one bundle", http.StatusBadRequest)
		return
	}
	if ls := s.sessionOf(c); ls != nil {
		if req.Away {
			ls.away.Store(true)
			writeJSON(w, BundleResponse{Answers: []BundleAnswer{}})
			return
		}
		if ls.away.Swap(false) {
			defer s.watchWake() // back: what it missed is checked
		}
	}
	out := BundleResponse{Answers: make([]BundleAnswer, len(req.Get))}
	bodies := make([][]byte, len(req.Get))
	sem := make(chan struct{}, bundleWorkers)
	var wg sync.WaitGroup
	for i, g := range req.Get {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			out.Answers[i], bodies[i] = s.bundleRead(r.Context(), c, g)
		})
	}
	wg.Wait()
	if req.Watch {
		out.Watch = s.watchBundle(c, req.Get, out.Answers, bodies)
		if len(req.Get) == 0 {
			// a device's check that it is still watched: what changed is
			// told by a notice (every read is checked now)
			s.watchWrote()
		}
	}
	writeJSON(w, out)
}

// bundleRead serves one read of a bundle; body is the answer's whole body
// (also of a 304).
func (s *Server) bundleRead(ctx context.Context, c *deviceConn, g BundleGet) (_ BundleAnswer, body []byte) {
	u, err := url.Parse(g.URL)
	if err != nil || u.Host == "" || u.Host == ServiceHub && strings.HasPrefix(u.Path, "/v1/bundle") {
		return BundleAnswer{Status: http.StatusBadRequest}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, bundleTimeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, g.URL, nil)
	if err != nil {
		return BundleAnswer{Status: http.StatusBadRequest}, nil
	}
	r.RequestURI = u.RequestURI()
	if c.Stream == nil {
		r.Header.Set(WatchHeader, "1") // the Hub's own check of a watched read (watch.go)
	}
	rec := &bundleRecorder{header: http.Header{}, cancel: cancel}
	if !serveRecovering(func() { s.serveService(u.Host, c, rec, r) }) || rec.skip {
		return BundleAnswer{}, nil
	}
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	body = rec.buf.Bytes()
	typ := rec.header.Get("Content-Type")
	isJSON := strings.Contains(typ, "json") && json.Valid(body)
	if isJSON {
		// a JSON answer is its JSON, without the space around it: the
		// device keeps it so, and its tag is of that (watch.go sends
		// what changed as a difference from it)
		body = bytes.TrimSpace(body)
	}
	a := BundleAnswer{Status: rec.status, ETag: BundleETag(body)}
	if g.ETag != "" && g.ETag == a.ETag {
		return BundleAnswer{Status: http.StatusNotModified, ETag: a.ETag}, body
	}
	a.Type = typ
	for k, v := range rec.header {
		if strings.HasPrefix(k, "X-Paddock-") && len(v) > 0 {
			if a.Header == nil {
				a.Header = map[string]string{}
			}
			a.Header[k] = v[0]
		}
	}
	if isJSON && len(body) > 0 {
		a.JSON = body
	} else {
		a.Body = body
	}
	return a, body
}

// serveRecovering runs serve, and says false if it panicked: a handler
// gives up on an answer that cannot be written (the proxy panics with
// http.ErrAbortHandler, which a server would recover).
func serveRecovering(serve func()) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	serve()
	return true
}

// bundleRecorder keeps an answer for a bundle, and gives up on one it
// cannot carry (an event stream, too long).
type bundleRecorder struct {
	header http.Header
	status int
	buf    bytes.Buffer
	skip   bool
	cancel context.CancelFunc
}

func (b *bundleRecorder) Header() http.Header { return b.header }

func (b *bundleRecorder) WriteHeader(code int) {
	if b.status != 0 {
		return
	}
	b.status = code
	if strings.HasPrefix(b.header.Get("Content-Type"), "text/event-stream") {
		b.skip = true
		b.cancel()
	}
}

func (b *bundleRecorder) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.WriteHeader(http.StatusOK)
	}
	if b.skip {
		return 0, context.Canceled
	}
	if b.buf.Len()+len(p) > BundleMaxBody {
		b.skip = true
		b.cancel()
		return 0, context.Canceled
	}
	return b.buf.Write(p)
}

func (b *bundleRecorder) Flush() {}
