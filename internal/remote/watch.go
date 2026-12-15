package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/mux"
	"paddock/internal/relay"
	"paddock/internal/zdelta"
)

// Watched reads (0.0.22): push, not poll. Through the relay each message
// is a billed request of a Durable Object, so a device should hear from
// the Hub only when something changed.
//
// A device that bundles its reads with "watch":true (bundle.go) asks the
// Hub to tell it when any of their answers changes. The Hub keeps, per
// session, each read's URL, the tag of the answer the device has, and
// that answer, compressed (to send what changed as a difference from it).
// It reads them again itself, on its own machine where a read costs no
// relay message, when something may have changed them:
//
//   - With change signals (UseChanges: agentd runs in this process, and
//     says when a session's event, meta, or any write happened; Changed),
//     the reads agentd answers are read again watchSettle after a signal,
//     at most once every watchGap (the signals of that while coalesced). What no signal covers (the
//     gateway's, the nodes', the Hub's own) is read again every
//     watchSafeEvery, everything every watchSafeAll. Idle, the Hub does
//     nothing.
//   - Without (agentd is another process): those that change often
//     (watchHot) every watchHotEvery, the rest every watchColdEvery.
//
// Either way all of them are read again just after a device changed
// anything through the Hub. When some changed it sends one notify message:
//
//	{"t":"notify","watch":"<id>",
//	 "parts":[{"u":"http://agentd/v1/sessions","e":"<tag>","s":200,"t":"application/json",
//	           "b":"<tag of the answer it is a difference from>","z":"<zstd>"}, …],
//	 "changed":["<url too long to carry>", …]}
//
// A part is the new answer itself, zstd-compressed with the old one as
// its dictionary (zdelta): a changed status in a list of sessions is a few
// dozen bytes. A device applies a part only onto the answer tagged "b",
// and checks the result's tag; else, and for "changed", it reads it again.
// Clocks that move on every read (a snapshot's "built", the flow's "now",
// a node's "last_seen" and load) do not count as a change.
//
// The Hub tells nothing to a device the relay says is away (a phone that
// let its link go in the background, remote.Client.Away: the relay would
// store each message, and bill it); what changed meanwhile is told when
// it is back. A device knows it missed something
// when a bundle's answer names another watch than the one it had (a new
// session): it then reads everything again, with its tags (304s).
//
// A device from before asks no watch and is told nothing; a Hub from
// before ignores "watch" and the device polls as it did.

// How often watched reads are checked (variables for tests).
var (
	// with change signals: a check watchSettle after a signal (those of
	// the same moment with it; an approval's notice then goes in the same
	// relay message as the conversation's patch), at most one every
	// watchGap (a burst of signals is read once in a while)
	watchSettle    = 20 * time.Millisecond
	watchGap       = 300 * time.Millisecond
	watchSafeEvery = time.Minute
	watchSafeAll   = 10 * time.Minute
	// without
	watchHotEvery  = time.Second
	watchColdEvery = 15 * time.Second
)

const (
	// watchMaxURLs bounds the reads watched for one session. The answers
	// kept for differences are kept zstd-compressed: watchKeepBody bounds
	// one (as it is), watchKeepAll all of a session's (compressed); past
	// it the least recently kept go, and their next change goes whole.
	watchMaxURLs  = 96
	watchKeepBody = 512 << 10
	watchKeepAll  = 384 << 10
	// watchInline is how many encoded bytes of parts one notice carries;
	// what does not fit is named in "changed".
	watchInline = 24 << 10
)

// WatchHeader marks the Hub's own reads of what it watches: no device
// made them.
const WatchHeader = "X-Paddock-Watch"

// WatchPart is a changed answer in a notice.
type WatchPart struct {
	URL    string            `json:"u"`
	ETag   string            `json:"e"`
	Status int               `json:"s"`
	Type   string            `json:"t,omitempty"`
	Header map[string]string `json:"h,omitempty"`
	// Base is the tag of the answer Z is a difference from ("" for none);
	// JSON is a short JSON answer as it is.
	Base string          `json:"b,omitempty"`
	Z    []byte          `json:"z,omitempty"`
	JSON json.RawMessage `json:"j,omitempty"`
}

// watching is a Server's watch state.
type watching struct {
	watchMu   sync.Mutex
	watchOnce sync.Once
	// watchDirty: a device changed something since the last check.
	watchDirty atomic.Bool
	// watchSignals: change signals come (UseChanges); watchSignal: one
	// came since the last check; watchKick wakes the loop.
	watchSignals atomic.Bool
	watchSignal  atomic.Bool
	watchKick    chan struct{}
	// watchWakeups and watchReads count the loop's wakeups and its reads
	// (WatchStats).
	watchWakeups atomic.Int64
	watchReads   atomic.Int64
}

// watchSet is what one session watches.
type watchSet struct {
	id      string
	entries map[string]*watchEntry
	kept    int   // compressed bytes of answers kept
	clock   int64 // for keptAt
	// behind: the device was away when its reads were due; all are read
	// again when it is back.
	behind bool
}

type watchEntry struct {
	etag string // the answer the device has
	sig  string // its watchSig
	z    []byte // that answer zstd-compressed, nil when not kept
	told string // the sig told by URL alone (the device will read it)
	head map[string]string
	typ  string
	// keptAt orders the kept answers (the least recent goes first).
	keptAt int64
	// hot: read every second without signals. signalled: agentd answers
	// it, whose signals cover it; unsure: something else changes it too
	// (read every watchSafeEvery).
	hot, signalled, unsure bool
}

// watchMode is which of a session's reads a check reads again.
type watchMode int

const (
	watchAll      watchMode = iota
	watchHotOnly            // without signals, every watchHotEvery
	watchOnSignal           // agentd's, after its signal
	watchUnsure             // what no signal covers, every watchSafeEvery
)

func (e *watchEntry) due(m watchMode) bool {
	switch m {
	case watchHotOnly:
		return e.hot
	case watchOnSignal:
		return e.signalled
	case watchUnsure:
		return e.unsure
	}
	return true
}

// watchClass is how u's answer is told changed: agentd's (but its
// machines: nodes come and go on their own) by agentd's signals; the
// gateway's status and flow move with the agents' turns (signalled) and
// with other clients of the gateway (unsure); the rest only by the safety
// read.
func watchClass(u *url.URL) (signalled, unsure bool) {
	switch {
	case u.Host == ServiceAgentd && u.Path == "/v1/nodes":
		return false, true
	case u.Host == ServiceAgentd:
		return true, false
	case u.Host == ServiceGateway && (u.Path == "/paddock/status" || u.Path == "/paddock/flow"):
		return true, true
	}
	return false, true
}

// UseChanges says change signals come (Changed): watched reads are read
// again after them, and rarely else.
func (s *Server) UseChanges() { s.watchSignals.Store(true); s.watchWake() }

// Changed is a change signal: something agentd answers may have changed.
// Cheap and never blocking: it may be called with agentd's locks held.
func (s *Server) Changed() {
	s.watchSignal.Store(true)
	s.watchWake()
}

func (s *Server) watchWake() {
	select {
	case s.watchKick <- struct{}{}:
	default:
	}
}

// WatchStats reports the watch loop's wakeups and reads since the server
// began, and the bytes its watches keep (the answers, compressed, and an
// estimate of the rest).
func (s *Server) WatchStats() (wakeups, reads int64, kept int) {
	s.mu.Lock()
	var list []*liveSession
	for ls := range s.sessions {
		list = append(list, ls)
	}
	s.mu.Unlock()
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	for _, ls := range list {
		if w := ls.watch; w != nil {
			kept += w.kept + 64
			for u, e := range w.entries {
				kept += len(u) + len(e.etag) + len(e.sig) + len(e.told) + len(e.typ) + 160
				for k, v := range e.head {
					kept += len(k) + len(v) + 32
				}
			}
		}
	}
	return s.watchWakeups.Load(), s.watchReads.Load(), kept
}

// watchHot says whether a read changes often enough to check every second:
// the board's states, approvals, drafts and quotas. The rest (programs,
// models, library, …) are checked every watchColdEvery, and at once after
// a change made through the Hub.
func watchHot(u *url.URL) bool {
	switch u.Host + u.Path {
	case ServiceAgentd + "/v1/sessions", ServiceAgentd + "/v1/approvals", ServiceAgentd + "/v1/attention",
		ServiceAgentd + "/v1/drafts", ServiceAgentd + "/v1/snapshot", ServiceAgentd + "/v1/secretary",
		ServiceAgentd + "/v1/teams", ServiceAgentd + "/v1/workflows/board":
		return true
	}
	return false
}

// WatchKept says an answer of this status is kept by a device and
// watched: a read's answer, or that the Hub has no such thing (404, 405:
// a Hub without the part; it is asked again only if that changes).
func WatchKept(status int) bool {
	return status == http.StatusOK || status == http.StatusNotFound || status == http.StatusMethodNotAllowed
}

func newWatchID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// sessionOf is the live session of c.
func (s *Server) sessionOf(c *deviceConn) *liveSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ls := range s.sessions {
		if ls.session == c.sess() {
			return ls
		}
	}
	return nil
}

// watchBundle takes a watched bundle's reads as what the device has, and
// returns the session's watch id.
func (s *Server) watchBundle(c *deviceConn, gets []BundleGet, answers []BundleAnswer, bodies [][]byte) string {
	ls := s.sessionOf(c)
	if ls == nil {
		return ""
	}
	s.watchOnce.Do(func() { go s.watchLoop() })
	defer s.watchWake() // a first watch: the safety reads begin
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	w := ls.watch
	if w == nil {
		w = &watchSet{id: newWatchID(), entries: map[string]*watchEntry{}}
		ls.watch = w
	}
	for i, g := range gets {
		a := answers[i]
		if !WatchKept(a.Status) && a.Status != http.StatusNotModified {
			w.drop(g.URL)
			continue
		}
		e := w.entries[g.URL]
		if e == nil {
			if len(w.entries) >= watchMaxURLs {
				continue
			}
			u, err := url.Parse(g.URL)
			if err != nil {
				continue
			}
			e = &watchEntry{hot: watchHot(u)}
			e.signalled, e.unsure = watchClass(u)
			w.entries[g.URL] = e
		}
		e.etag, e.sig, e.told = a.ETag, watchSig(bodies[i]), ""
		if a.Status != http.StatusNotModified {
			e.typ, e.head = a.Type, a.Header
		}
		w.keep(e, bodies[i])
	}
	return w.id
}

func (w *watchSet) drop(u string) {
	if e := w.entries[u]; e != nil {
		w.kept -= len(e.z)
		delete(w.entries, u)
	}
}

// keep keeps body, compressed, as e's answer, letting the least recently
// kept others go when the session's answers would pass watchKeepAll.
func (w *watchSet) keep(e *watchEntry, body []byte) {
	w.kept -= len(e.z)
	e.z = nil
	if len(body) < minDictBase || len(body) > watchKeepBody {
		return // too short to be a base worth it, or too long to keep
	}
	z := zdelta.Encode(body, nil)
	if len(z) > watchKeepAll/2 {
		return
	}
	for w.kept+len(z) > watchKeepAll {
		var old *watchEntry
		for _, x := range w.entries {
			if x.z != nil && (old == nil || x.keptAt < old.keptAt) {
				old = x
			}
		}
		if old == nil {
			return
		}
		w.kept -= len(old.z)
		old.z = nil
	}
	w.clock++
	e.z, e.keptAt = z, w.clock
	w.kept += len(z)
}

// base is e's kept answer as it is, nil when not kept.
func (e *watchEntry) base() []byte {
	if e.z == nil {
		return nil
	}
	b, err := zdelta.Decode(e.z, nil, watchKeepBody)
	if err != nil {
		return nil
	}
	return b
}

// minDictBase is the shortest answer kept as a base (shorter ones go
// whole: zdelta.Min).
const minDictBase = zdelta.Min

// watches says whether the session ms watches its reads, and whether it
// is there to be told (the relay says its device is connected).
func (s *Server) watches(ms *mux.Session) (watching, here bool) {
	s.mu.Lock()
	link := s.link
	var ls *liveSession
	for x := range s.sessions {
		if x.session == ms {
			ls = x
		}
	}
	s.mu.Unlock()
	if ls == nil {
		return false, false
	}
	s.watchMu.Lock()
	watching = ls.watch != nil
	s.watchMu.Unlock()
	return watching, s.reachable(ls, link)
}

// reachable says whether ls's device is there to be told: it did not say
// it is away, and it is off the relay or the relay says it is connected.
func (s *Server) reachable(ls *liveSession, link *relay.HubLink) bool {
	if ls.away.Load() {
		return false
	}
	return ls.route != relay.RouteRelay || link == nil || ls.peer == "" || link.PeerOnline(ls.peer)
}

// watchWrote: a device changed something through the Hub; every watched
// read is checked soon.
func (s *Server) watchWrote() {
	s.watchDirty.Store(true)
	s.watchWake()
}

// watchLoop checks the watched reads until the server closes.
func (s *Server) watchLoop() {
	// the periods as the loop begins (a test sets them before)
	hotEvery, coldEvery, settle, gap, safeEvery, safeAll := watchHotEvery, watchColdEvery, watchSettle, watchGap, watchSafeEvery, watchSafeAll
	t := time.NewTimer(hotEvery)
	defer t.Stop()
	now := time.Now()
	lastCold, lastSafe, lastAll := now, now, now
	var lastCheck time.Time
	for {
		var wait time.Duration
		signals := s.watchSignals.Load()
		watched := len(s.watchedSessions()) > 0
		switch {
		case !watched:
			wait = -1 // nothing to check: asleep until a watch or a signal
		case !signals:
			wait = hotEvery
		default:
			wait = min(time.Until(lastSafe.Add(safeEvery)), time.Until(lastAll.Add(safeAll)))
		}
		if wait >= 0 {
			t.Reset(max(wait, 0))
		}
		kicked := false
		select {
		case <-s.done:
			return
		case <-s.watchKick:
			kicked = true
		case <-t.C:
		}
		t.Stop()
		s.watchWakeups.Add(1)
		if kicked {
			if !watched && !s.watchDirty.Load() && !s.watchSignal.Load() && !s.watchBehind() {
				continue // a first watch: the timers above begin
			}
			// a signal or a write: those that come in the next moment with
			// it, and not sooner than gap after the last check
			select {
			case <-s.done:
				return
			case <-time.After(max(settle, time.Until(lastCheck.Add(gap)))):
			}
		}
		now := time.Now()
		var mode watchMode
		dirty, signal := s.watchDirty.Swap(false), s.watchSignal.Swap(false)
		switch {
		case dirty:
			mode = watchAll
		case !signals:
			mode = watchHotOnly
			if now.Sub(lastCold) >= coldEvery {
				mode = watchAll
			}
		case now.Sub(lastAll) >= safeAll:
			mode = watchAll
		case signal && now.Sub(lastSafe) >= safeEvery:
			mode = watchAll // both due: one read of each
		case signal:
			mode = watchOnSignal
		case now.Sub(lastSafe) >= safeEvery:
			mode = watchUnsure
		default:
			mode = -1 // none: only those behind
		}
		lastCheck = now
		switch mode {
		case watchAll:
			lastCold, lastSafe, lastAll = now, now, now
		case watchUnsure:
			lastSafe = now
		}
		for _, ls := range s.watchedSessions() {
			m := mode
			s.watchMu.Lock()
			if ls.watch.behind {
				m, ls.watch.behind = watchAll, false
			}
			s.watchMu.Unlock()
			if m >= 0 {
				s.checkWatch(ls, m)
			}
		}
	}
}

// watchBehind says whether a session reachable now missed a check.
func (s *Server) watchBehind() bool {
	s.mu.Lock()
	link := s.link
	var list []*liveSession
	for ls := range s.sessions {
		list = append(list, ls)
	}
	s.mu.Unlock()
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	for _, ls := range list {
		if ls.watch != nil && ls.watch.behind && s.reachable(ls, link) {
			return true
		}
	}
	return false
}

// watchPeerBack: the relay says peer is connected again; its sessions
// are checked whole if they missed a check meanwhile.
func (s *Server) watchPeerBack(peer string) {
	s.mu.Lock()
	var list []*liveSession
	for ls := range s.sessions {
		if ls.peer == peer {
			list = append(list, ls)
		}
	}
	s.mu.Unlock()
	back := false
	s.watchMu.Lock()
	for _, ls := range list {
		back = back || ls.watch != nil && ls.watch.behind
	}
	s.watchMu.Unlock()
	if back {
		s.watchWake()
	}
}

// watchedSessions are the sessions to check: watching, and
// reachable now (the relay says the device is there). Those away are
// marked behind (checked whole when back).
func (s *Server) watchedSessions() []*liveSession {
	s.mu.Lock()
	link := s.link
	var list []*liveSession
	for ls := range s.sessions {
		list = append(list, ls)
	}
	s.mu.Unlock()
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	out := list[:0]
	for _, ls := range list {
		if ls.watch == nil || len(ls.watch.entries) == 0 {
			continue
		}
		if !s.reachable(ls, link) {
			ls.watch.behind = true
			continue
		}
		out = append(out, ls)
	}
	return out
}

// checkWatch reads ls's due reads again and tells it what changed.
func (s *Server) checkWatch(ls *liveSession, mode watchMode) {
	s.watchMu.Lock()
	w := ls.watch
	var due []string
	for u, e := range w.entries {
		if e.due(mode) {
			due = append(due, u)
		}
	}
	s.watchMu.Unlock()
	if len(due) == 0 {
		return
	}
	c := &deviceConn{dev: ls.dev, ms: ls.session}
	type fresh struct {
		url  string
		a    BundleAnswer
		body []byte
	}
	var changed []fresh
	ctx, cancel := context.WithTimeout(context.Background(), bundleTimeout)
	defer cancel()
	ctx = context.WithValue(ctx, connKey{}, c) // served as the device's own (DeviceFrom)
	for _, u := range due {
		s.watchReads.Add(1)
		a, body := s.bundleRead(ctx, c, BundleGet{URL: u})
		if !WatchKept(a.Status) {
			continue // not answering now: told when it answers again
		}
		s.watchMu.Lock()
		e := w.entries[u]
		same := e == nil || e.etag == a.ETag
		if !same {
			sig := watchSig(body)
			same = sig == e.sig || sig == e.told
		}
		s.watchMu.Unlock()
		if !same {
			changed = append(changed, fresh{u, a, body})
		}
	}
	if len(changed) == 0 {
		return
	}
	m := Message{T: "notify"}
	room := watchInline
	s.watchMu.Lock()
	m.Watch = w.id
	for _, f := range changed {
		e := w.entries[f.url]
		if e == nil {
			continue
		}
		p := WatchPart{URL: f.url, ETag: f.a.ETag, Status: f.a.Status, Type: f.a.Type, Header: f.a.Header}
		switch {
		case len(f.body) == 0:
			// neither: an empty answer
		case len(f.body) < zdelta.Min && strings.Contains(f.a.Type, "json") && json.Valid(f.body):
			p.JSON = bytes.TrimSpace(f.body)
		case e.z != nil:
			if base := e.base(); base != nil {
				p.Base, p.Z = e.etag, zdelta.Encode(f.body, base)
			} else {
				p.Z = zdelta.Encode(f.body, nil)
			}
		default:
			p.Z = zdelta.Encode(f.body, nil)
		}
		n := len(p.Z) + len(p.JSON)
		if n > room {
			m.Changed = append(m.Changed, f.url)
			e.told = watchSig(f.body)
			continue
		}
		room -= n
		m.Parts = append(m.Parts, p)
		e.etag, e.sig, e.told, e.typ, e.head = f.a.ETag, watchSig(f.body), "", f.a.Type, f.a.Header
		w.keep(e, f.body)
	}
	s.watchMu.Unlock()
	if len(m.Parts) > 0 || len(m.Changed) > 0 {
		_ = ls.session.SendMessage(mustJSON(m))
	}
}

// watchSig is what tells a changed answer: its bytes, the clocks that
// move on every read aside (a snapshot's built, the flow's now, a node's
// last_seen; load rounded to 5%).
func watchSig(body []byte) string {
	if bytes.Contains(body, []byte(`"built"`)) || bytes.Contains(body, []byte(`"now"`)) ||
		bytes.Contains(body, []byte(`"last_seen"`)) || bytes.Contains(body, []byte(`"load"`)) {
		var v any
		if json.Unmarshal(body, &v) == nil {
			if b, err := json.Marshal(steady(v)); err == nil {
				body = b
			}
		}
	}
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:16])
}

func steady(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			switch k {
			case "built", "now", "last_seen":
				delete(x, k)
			case "load", "mem":
				if f, ok := val.(float64); ok {
					x[k] = math.Round(f*20) / 20
				}
			default:
				x[k] = steady(val)
			}
		}
	case []any:
		for i := range x {
			x[i] = steady(x[i])
		}
	}
	return v
}
