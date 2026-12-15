package agentd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"paddock/internal/changed"
)

// Change signals: who serves agentd's answers to others (the devices'
// Hub, which re-reads what a device watches) hears that something may
// have changed, instead of reading again on a timer. A signal says
// nothing of what changed; listeners coalesce them.
//
// They fire for every event of a session except the streamed text and
// terminal output (which change no list), for every write of a session's
// meta, for every request that is not a read (Handler, the extension's
// routes too), and for what the extension says changed (Changed: the
// team layer's events).

// What a signal is about.
const (
	ChangeEvent = "event" // a session's event
	ChangeMeta  = "meta"  // a session's meta was written
	ChangeWrite = "write" // a request that is not a read was served
	ChangeTeam  = "team"  // the team layer's event (Changed)
	ChangeGuard = "guard" // the guard's configuration was set
)

type changes struct {
	mu   sync.Mutex
	next int
	fns  map[int]func(what string)
}

// OnChange calls fn on each change signal until stop is called. fn runs
// on the goroutine that made the change, sometimes with a session
// locked: it must not block or call back into agentd.
func (m *Manager) OnChange(fn func(what string)) (stop func()) {
	c := &m.changes
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fns == nil {
		c.fns = map[int]func(string){}
	}
	id := c.next
	c.next++
	c.fns[id] = fn
	return func() {
		c.mu.Lock()
		delete(c.fns, id)
		c.mu.Unlock()
	}
}

// Changed tells the OnChange listeners that something changed.
func (m *Manager) Changed(what string) {
	c := &m.changes
	c.mu.Lock()
	for _, fn := range c.fns {
		fn(what)
	}
	c.mu.Unlock()
	m.signal.Notify()
}

// eventSeen hands e to the extension and tells the listeners.
func (m *Manager) eventSeen(e Event) {
	if x := m.extension(); x != nil {
		x.Event(e)
	}
	if !QuietKind(e.Kind) { // the streamed reply: no list changes with each piece
		m.Changed(ChangeEvent)
	}
}

// signalWrites tells the listeners after each request that is not a read.
func (m *Manager) signalWrites(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			m.Changed(ChangeWrite)
		}
	})
}

// changesSettle gathers the signals of a moment into one line of
// /v1/changes.
const changesSettle = 100 * time.Millisecond

// serveChanges is GET /v1/changes: a stream of the change signals (the
// Hub follows each node's, instead of reading it every few seconds). It
// begins with a comment line, then sends `data: <what>` lines, those of
// one moment as one, until the client goes.
func (m *Manager) serveChanges(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	sig := make(chan string, 1)
	stop := m.OnChange(func(what string) {
		select {
		case sig <- what:
		default:
		}
	})
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, ": changes\n\n")
	fl.Flush()
	for {
		var what string
		select {
		case <-r.Context().Done():
			return
		case what = <-sig:
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(changesSettle):
		}
		select {
		case <-sig: // of the same moment
		default:
		}
		if _, err := io.WriteString(w, "data: "+what+"\n\n"); err != nil {
			return
		}
		fl.Flush()
	}
}

// ErrNoChanges: the agentd is from before /v1/changes.
var ErrNoChanges = errors.New("agentd: no change stream")

// Changes follows the agentd's change signals (/v1/changes): the channel
// gets a value for each moment something changed, and closes when the
// stream ends. ErrNoChanges for an agentd from before.
func (r *Remote) Changes(ctx context.Context) (<-chan struct{}, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", r.Base+"/v1/changes", nil)
	if err != nil {
		return nil, err
	}
	res, err := r.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed {
		res.Body.Close()
		return nil, ErrNoChanges
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("agentd: %s", res.Status)
	}
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		defer res.Body.Close()
		br := bufio.NewReader(res.Body)
		for {
			line, err := br.ReadString('\n')
			if strings.HasPrefix(line, "data:") {
				select {
				case out <- struct{}{}:
				default: // one is waiting already
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return out, nil
}

// ChangeApproval: an approval was asked, answered or withdrawn.
const ChangeApproval = "approval"

// Changes is notified with every change signal (Changed): the Hub's loops
// that read what needs the person (the Needs-You watcher, the team bus
// sweep, the idle stop) wait on it instead of polling. The team layer
// notifies it too, after it has imported an event and on its own store
// writes.
func (m *Manager) Changes() *changed.Signal { return &m.signal }

// QuietKind says whether an event of kind changes no list (a turn's
// streamed update, a terminal's output): no signal is sent for it, and
// the team layer skips it too.
func QuietKind(kind string) bool { return kind == EventUpdate || kind == EventTermOutput }

// AnyAlive says whether a session's program runs, here or on a node: the
// Hub's sweeps over running members (the idle stop) have nothing to do
// while none does.
func (m *Manager) AnyAlive() bool {
	m.mu.Lock()
	live := make([]*Session, 0, len(m.live))
	for _, s := range m.live {
		live = append(live, s)
	}
	m.mu.Unlock()
	for _, s := range live {
		if isLive(s.Meta().Status) {
			return true
		}
	}
	if r := m.router(); r != nil {
		for _, meta := range r.Sessions() {
			if isLive(meta.Status) {
				return true
			}
		}
	}
	return false
}
