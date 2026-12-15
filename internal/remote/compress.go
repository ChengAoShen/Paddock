package remote

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"

	"paddock/internal/zdelta"
)

// Compression off this machine. Every relayed message is billed and
// carries at most a batch of 48 KiB, and a phone on Wi-Fi or a mobile
// network gains from fewer bytes too, so a device reaching the Hub any way
// but in its own process (0.0.22) asks for "zstd, gzip" (Accept-Encoding)
// and the Hub compresses what it answers, upgrades aside:
//
//   - zstd (fastest level) when asked: smaller than gzip at every size
//     measured (internal/zdelta) and as quick. Event streams too (the
//     folded stream of a conversation), flushed at each event: one stream
//     keeps its context, so each patch costs a fraction of its bytes.
//   - gzip for a device that asks only for it, event streams aside.
//   - An answer under zdelta.Min bytes goes as it is: compressing it
//     would add bytes.
//
// A Hub from before ignores the ask (and its agentd and gateway too); a
// device from before never asks.

var gzipPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return w }}

// zstdPool holds stream encoders: a window of 128 KiB keeps each small
// (a stream's context reaches back that far).
var zstdPool = sync.Pool{New: func() any {
	w, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1),
		zstd.WithWindowSize(1<<17), zstd.WithLowerEncoderMem(true))
	return w
}}

// encodingFor is the encoding r may have its answer in: "zstd", "gzip"
// or "".
func encodingFor(r *http.Request) string {
	if r.Header.Get("Upgrade") != "" || r.Method == http.MethodHead {
		return ""
	}
	ae := r.Header.Get("Accept-Encoding")
	switch {
	case strings.Contains(ae, "zstd"):
		return "zstd"
	case strings.Contains(ae, "gzip"):
		return "gzip"
	}
	return ""
}

// compressWriter compresses a response unless, when it decides, it is
// already encoded or compressed (pictures, archives), has no body, is too
// short to gain, or (gzip) is an event stream. It decides once it holds
// zdelta.Min bytes, or at a flush or the end.
type compressWriter struct {
	http.ResponseWriter
	enc     string // what the request may have
	code    int    // the status, held until decided
	decided bool
	held    bytes.Buffer
	gz      *gzip.Writer
	zs      *zstd.Encoder
}

func (c *compressWriter) WriteHeader(code int) {
	if c.code != 0 || c.decided {
		return
	}
	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified {
		c.decide(code, false)
		return
	}
	c.code = code
}

// decide writes the header, compressed or not; long says the body is
// worth compressing as far as its length goes.
func (c *compressWriter) decide(code int, long bool) {
	if c.decided {
		return
	}
	c.decided = true
	h := c.Header()
	ct := h.Get("Content-Type")
	stream := strings.HasPrefix(ct, "text/event-stream")
	compress := long && code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified &&
		h.Get("Content-Encoding") == "" && !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") &&
		!strings.HasPrefix(ct, "audio/") && !strings.Contains(ct, "zip") && !(stream && c.enc == "gzip")
	if compress {
		h.Set("Content-Encoding", c.enc)
		h.Del("Content-Length")
		h.Add("Vary", "Accept-Encoding")
		if c.enc == "zstd" {
			c.zs = zstdPool.Get().(*zstd.Encoder)
			c.zs.Reset(c.ResponseWriter)
		} else {
			c.gz = gzipPool.Get().(*gzip.Writer)
			c.gz.Reset(c.ResponseWriter)
		}
	}
	c.ResponseWriter.WriteHeader(code)
	if c.held.Len() > 0 {
		b := bytes.Clone(c.held.Bytes())
		c.held.Reset()
		_, _ = c.write(b)
	}
}

func (c *compressWriter) write(p []byte) (int, error) {
	switch {
	case c.zs != nil:
		return c.zs.Write(p)
	case c.gz != nil:
		return c.gz.Write(p)
	}
	return c.ResponseWriter.Write(p)
}

func (c *compressWriter) Write(p []byte) (int, error) {
	if c.decided {
		return c.write(p)
	}
	if c.Header().Get("Content-Type") == "" {
		c.Header().Set("Content-Type", http.DetectContentType(p))
	}
	if c.code == 0 {
		c.code = http.StatusOK
	}
	c.held.Write(p)
	if c.held.Len() >= zdelta.Min {
		c.decide(c.code, true)
	}
	return len(p), nil
}

func (c *compressWriter) Flush() {
	if !c.decided && c.code != 0 {
		// an event stream grows: compressed from its first event
		c.decide(c.code, strings.HasPrefix(c.Header().Get("Content-Type"), "text/event-stream") || c.held.Len() >= zdelta.Min)
	}
	switch {
	case c.zs != nil:
		_ = c.zs.Flush()
	case c.gz != nil:
		_ = c.gz.Flush()
	}
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (c *compressWriter) close() {
	if !c.decided && c.code != 0 {
		c.decide(c.code, c.held.Len() >= zdelta.Min)
	}
	if c.zs != nil {
		_ = c.zs.Close()
		c.zs.Reset(nil)
		zstdPool.Put(c.zs)
		c.zs = nil
	}
	if c.gz != nil {
		_ = c.gz.Close()
		gzipPool.Put(c.gz)
		c.gz = nil
	}
}

// Unwrap lets http.ResponseController reach the connection's writer.
func (c *compressWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// serveGzip serves r with h, compressed if it asks.
func serveGzip(h http.Handler, w http.ResponseWriter, r *http.Request) {
	enc := encodingFor(r)
	if enc == "" {
		h.ServeHTTP(w, r)
		return
	}
	c := &compressWriter{ResponseWriter: w, enc: enc}
	defer c.close()
	h.ServeHTTP(c, r)
}

// gzipTransport asks for zstd or gzip while the client is off this
// machine (compress), and undoes it.
type gzipTransport struct {
	next     http.RoundTripper
	compress func() bool
}

func (t gzipTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !t.compress() || r.Header.Get("Accept-Encoding") != "" || r.Header.Get("Range") != "" || r.Method == http.MethodHead {
		return t.next.RoundTrip(r)
	}
	r = r.Clone(r.Context())
	r.Header.Set("Accept-Encoding", "zstd, gzip")
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	switch resp.Header.Get("Content-Encoding") {
	case "gzip":
		resp.Body = &gunzipBody{body: resp.Body}
	case "zstd":
		resp.Body = &unzstdBody{body: resp.Body}
	default:
		return resp, nil
	}
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	resp.Uncompressed = true
	return resp, nil
}

func (t gzipTransport) CloseIdleConnections() {
	if ci, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		ci.CloseIdleConnections()
	}
}

// gunzipBody decompresses a body, opened on the first read.
type gunzipBody struct {
	body io.ReadCloser
	zr   *gzip.Reader
	err  error
}

func (b *gunzipBody) Read(p []byte) (int, error) {
	if b.zr == nil && b.err == nil {
		b.zr, b.err = gzip.NewReader(b.body)
	}
	if b.err != nil {
		return 0, b.err
	}
	return b.zr.Read(p)
}

func (b *gunzipBody) Close() error { return b.body.Close() }

// unzstdBody decompresses a zstd body as it comes (an event stream's
// events as they are flushed).
type unzstdBody struct {
	body io.ReadCloser
	zr   *zstd.Decoder
	err  error
}

// maxDecoded bounds what one answer may decode to.
const maxDecoded = 1 << 30

func (b *unzstdBody) Read(p []byte) (int, error) {
	if b.zr == nil && b.err == nil {
		b.zr, b.err = zstd.NewReader(b.body, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxDecoded))
	}
	if b.err != nil {
		return 0, b.err
	}
	return b.zr.Read(p)
}

func (b *unzstdBody) Close() error {
	if b.zr != nil {
		b.zr.Close()
	}
	return b.body.Close()
}
