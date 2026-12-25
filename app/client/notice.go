package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	"paddock/internal/zdelta"
)

// Push, not poll (0.0.22): a Hub that watches this device's reads
// (internal/remote/watch.go) tells it what changed in a notify message,
// with the new answers in it, each sent as its difference from the answer
// the device has. HubNotice takes them in as if a bundle had brought them
// and wakes the watcher, whose read then finds them here: a change on the
// Hub shows after one message from it, and nothing crosses the relay
// while nothing changes.

// HubNotice is a notify message about watched reads.
type HubNotice struct {
	Watch   string
	Parts   []NoticePart
	Changed []string
}

// NoticePart is one changed answer (remote.WatchPart).
type NoticePart struct {
	URL    string            `json:"u"`
	ETag   string            `json:"e"`
	Status int               `json:"s"`
	Type   string            `json:"t,omitempty"`
	Header map[string]string `json:"h,omitempty"`
	Base   string            `json:"b,omitempty"`
	Z      []byte            `json:"z,omitempty"`
	JSON   []byte            `json:"j,omitempty"`
}

// noticeMax bounds an answer a notice carries.
const noticeMax = 16 << 20

// bundleTag is remote.BundleETag.
func bundleTag(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:16])
}

// HubNotice takes in what the Hub says changed. A part that does not fit
// what this device has (another base, a bad result) and every URL named
// alone are read again at the next read.
func (l *Live) HubNotice(n HubNotice) {
	l.bnd.mu.Lock()
	if l.bnd.stale == nil {
		l.bnd.stale = map[string]bool{}
	}
	if l.bnd.have == nil {
		l.bnd.have = map[string]*bundledAnswer{}
	}
	for _, u := range n.Changed {
		l.bnd.stale[u] = true
	}
	for _, p := range n.Parts {
		if !l.applyPartLocked(p, n.Watch) {
			l.bnd.stale[p.URL] = true
		}
	}
	l.bnd.mu.Unlock()
	l.told.Add(1)
	l.wake()
}

// applyPartLocked puts a part among the answers kept; false when it
// cannot.
func (l *Live) applyPartLocked(p NoticePart, watch string) bool {
	if watch == "" || watch != l.bnd.watch || !keptStatus(p.Status) {
		return false
	}
	var base []byte
	if p.Base != "" {
		h := l.bnd.have[p.URL]
		if h == nil || h.etag != p.Base {
			return false
		}
		base = h.body
	}
	var body []byte
	switch {
	case len(p.Z) > 0:
		b, err := zdelta.Decode(p.Z, base, noticeMax)
		if err != nil {
			return false
		}
		body = b
	default:
		body = p.JSON
	}
	if bundleTag(body) != p.ETag {
		return false
	}
	h := http.Header{}
	if p.Type != "" {
		h.Set("Content-Type", p.Type)
	}
	for k, v := range p.Header {
		h.Set(k, v)
	}
	l.bnd.have[p.URL] = &bundledAnswer{status: p.Status, header: h, body: body, etag: p.ETag}
	delete(l.bnd.stale, p.URL)
	return true
}

// hubReadKey carries, in a workspace read's context, the Live reading.
type hubReadKey struct{}

// HubGet reads the Hub's own service (path under http://hub, JSON into
// out) as part of the workspace read ctx belongs to: bundled with it, and
// watched (a Hub's paired devices, read with each workspace read, were a
// round trip of their own). handled is false outside such a read, or for
// a Live without the Hub's service: the caller reads it its own way.
func HubGet(ctx context.Context, path string, out any) (handled bool, err error) {
	l, _ := ctx.Value(hubReadKey{}).(*Live)
	if l == nil || l.bundleURL == "" {
		return false, nil
	}
	return true, getJSON(ctx, l.agentd.HTTP, l.bundleURL+path, out)
}
