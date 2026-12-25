package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Slow lists: what a workspace read asks for that seldom changes (the
// agent programs, their defaults, the models, the library, the machines,
// 我的时区). Through the relay every request is a round trip and a billed
// message, and the workspace was read with all of them each time; now each
// is kept a while and read again after it, or at once after this device
// changed anything on the Hub (any request but a read: writeTracker).
// So it is when the Hub says that another device changed something.
const (
	slowKeep  = 2 * time.Minute
	nodesKeep = 30 * time.Second // machines going on- and offline
)

// kept is one slow list and when it was read.
type kept[T any] struct {
	mu     sync.Mutex
	val    T
	at     time.Time
	writes uint64 // l.writes and l.told when it was read
}

// get is the list, read again when older than keep or when a device
// changed something on the Hub since; a read that fails is not kept.
func (k *kept[T]) get(l *Live, keep time.Duration, fetch func() (T, error)) (T, error) {
	w := l.writes.Load() + l.told.Load()
	k.mu.Lock()
	if !k.at.IsZero() && time.Since(k.at) < keep && k.writes == w {
		v := k.val
		k.mu.Unlock()
		return v, nil
	}
	k.mu.Unlock()
	v, err := fetch()
	if err != nil {
		return v, err
	}
	k.mu.Lock()
	k.val, k.at, k.writes = v, time.Now(), w
	k.mu.Unlock()
	return v, nil
}

// last is the list as it was last read, however long ago.
func (k *kept[T]) last() T {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.val
}

// modelsLate is how long the pool's models are waited for apart from a
// workspace read.
const modelsLate = 30 * time.Second

// poolModels are the pool's models for a workspace read. When the gateway
// does not say in time (its first listing after a start asks the vendors),
// they are those it said last, and they are asked for again apart, the
// workspace read once more when they come: without them Claude Code's
// model menu had no other vendor's model until the next whole read.
func (l *Live) poolModels(ctx context.Context) []string {
	models, err := l.slow.models.get(l, slowKeep, func() ([]string, error) { return l.gateway.Models(ctx) })
	if err == nil {
		return models
	}
	if l.modelsAsked.CompareAndSwap(false, true) {
		go func() {
			defer l.modelsAsked.Store(false)
			_, err := l.slow.models.get(l, 0, func() ([]string, error) {
				return l.gateway.modelsWithin(context.Background(), modelsLate)
			})
			if err == nil {
				l.notify(Change{Kind: "workspace"})
			}
		}()
	}
	return l.slow.models.last()
}

// errNoZone: the Hub has no 我的时区 (or did not say): not kept.
var errNoZone = errors.New("no time zone")

// slowLists are a Live's kept lists.
type slowLists struct {
	agents   kept[[]AgentdAgent]
	defaults kept[map[string]AgentDefault]
	models   kept[[]string]
	library  kept[[]LibraryItem]
	nodes    kept[[]NodeStatus]
	zone     kept[string]
}

// writeTracker counts the requests through a Live that are not reads: an
// action of this device, after which the kept lists are read again.
type writeTracker struct {
	next   http.RoundTripper
	writes *atomic.Uint64
}

func (t writeTracker) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		t.writes.Add(1)
	}
	return t.next.RoundTrip(r)
}

func (t writeTracker) CloseIdleConnections() {
	if ci, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		ci.CloseIdleConnections()
	}
}

// ── The probe ───────────────────────────────────────────────

// A watcher's timer, and the app coming back to the front, first ask the
// Hub what the board is made of (probe): its snapshot, sessions,
// approvals, attention, drafts and the gateway's status, all at once (one round trip). The whole
// workspace is read only when that differs from the last whole read, or
// the last is older than fullEvery. A wake (an action, a session's status,
// an approval pushed) reads it all at once as before.
const fullEvery = 5 * time.Minute

// probeParts is what the probe compares: the same as a whole read got.
type probeParts struct {
	Sessions  []AgentdMeta     `json:"sessions"`
	Approvals []AgentdApproval `json:"approvals"`
	Attention []AttentionItem  `json:"attention"`
	Drafts    []Draft          `json:"drafts"`
	Snapshot  *Snapshot        `json:"snapshot"`
	// Gateway is the gateway's status (the quotas), nil when it did not
	// answer.
	Gateway *GatewayStatus `json:"gateway"`
}

// sig is the parts' fingerprint, the snapshot's build time aside.
func (p probeParts) sig() [32]byte {
	if p.Snapshot != nil {
		s := *p.Snapshot
		s.Built = time.Time{}
		p.Snapshot = &s
	}
	b, _ := json.Marshal(p)
	return sha256.Sum256(b)
}

// probe reads the parts; ok is false when any read failed.
func (l *Live) probe(ctx context.Context) (sig [32]byte, ok bool) {
	ctx = l.withBundle(ctx, "probe")
	defer l.doneBundle(ctx)
	var (
		p                probeParts
		wg               sync.WaitGroup
		serr, aerr, terr error
		snapErr          error
	)
	wg.Add(6)
	go func() {
		defer wg.Done()
		if gs, err := l.gateway.Status(ctx); err == nil {
			p.Gateway = gs
		}
	}()
	go func() { defer wg.Done(); p.Sessions, serr = l.agentd.Sessions(ctx) }()
	go func() { defer wg.Done(); p.Approvals, aerr = l.agentd.Approvals(ctx) }()
	go func() {
		defer wg.Done()
		if l.attentionApart() { // oldhub.go
			p.Attention, terr = l.agentd.readAttention(ctx)
		}
	}()
	go func() { defer wg.Done(); p.Drafts = l.agentd.drafts(ctx) }()
	go func() {
		defer wg.Done()
		p.Snapshot, snapErr = l.agentd.Snapshot(ctx)
		if snapErr == errNoSnapshot {
			p.Snapshot, snapErr = nil, nil
		}
	}()
	wg.Wait()
	if serr != nil || aerr != nil || terr != nil || snapErr != nil {
		return sig, false
	}
	if p.Snapshot.hasAttention() {
		p.Attention = nil // the snapshot carries the queue, as the whole read takes it
	}
	return p.sig(), true
}

// unchangedSinceFull says whether the Hub's board is as the last whole
// read found it, by the probe, and that read is recent: the watcher then
// keeps what it has.
func (l *Live) unchangedSinceFull(ctx context.Context) bool {
	l.mu.Lock()
	have, at, want, gen := l.seen != nil && l.fullSigOK, l.seenAt, l.fullSig, l.gen
	ok := have && l.seenGen == gen && time.Since(at) < fullEvery
	l.mu.Unlock()
	if !ok {
		return false
	}
	sig, ok := l.probe(ctx)
	if ok && sig == want {
		return true
	}
	// Something changed: the snapshot kept from the last read is not
	// reused by the whole read that follows.
	l.invalidateSnapshot()
	return false
}
