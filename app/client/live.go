package client

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/netproxy"
)

// Live is this machine's (or, with a custom HTTP client, a remote Hub's)
// gateway and agentd.
type Live struct {
	kind    string
	name    string
	link    func() (string, string)
	paired  func(context.Context) ([]Device, error)
	local   *LocalSignIns
	gateway *Gateway
	agentd  *Agentd
	// FileURL makes the URL a page loads an attachment from.
	fileURL func(ref string) string

	mu    sync.Mutex
	convs map[string]*liveConv
	// left are the conversations opened and since forgotten (keptConvs),
	// each with its last change seen (kickConvs).
	left  map[string]time.Time
	older olderCache // live_session.go
	// rawEvents: the Hub has no folded stream (before 0.0.22): the app
	// folds the raw events itself (oldhub.go).
	rawEvents bool
	subs      map[chan Change]struct{}
	lastHash  [32]byte
	// seen is the last workspace read while the Hub answered: shown,
	// marked unreachable, while it does not.
	seen *Workspace
	// seenAt is when seen was read, and seenGen the gen it was read in:
	// a session's page reuses it for a while (recentWorkspace).
	seenAt  time.Time
	seenGen uint64
	// gen counts wakes (actions, status changes): a workspace read before
	// one is not reused.
	gen uint64
	// kick wakes the workspace watcher early (a session's status
	// changed, an approval came or went).
	kick   chan struct{}
	closed chan struct{}
	once   sync.Once
	// archived is which sessions are archived (live_convs.go).
	archived archivedSet
	// hubSelf asks the Hub its release; the answer is kept a minute.
	hubSelf            func(ctx context.Context) (string, string, error)
	selfMu             sync.Mutex
	selfRel, selfBuild string
	selfAt             time.Time
	// selfLimit is whoami's relay_limit when read with a bundle
	// (selfLimitOK).
	selfLimit, selfLimitOK bool
	// shown is the Hub's machine as the device list names it (machine).
	shown atomic.Value
	// relayLimit: see LiveOptions.RelayLimit.
	relayLimit func() bool
	// away: see LiveOptions.Away.
	away func(bool)
	// signalled: this machine's agentd says what changed (LiveOptions.Changes).
	signalled bool
	// snap is the Hub's last snapshot (snapshot.go), kept through a read
	// that failed (until snapMaxAge after snapAt, when it was read);
	// noSnapAt is when the Hub said it has none (404).
	snapMu sync.Mutex
	snap   *Snapshot
	snapAt time.Time
	// snapFresh: snap may be reused without a fetch; snapGen counts
	// invalidations (invalidateSnapshot).
	snapFresh bool
	// snapWrites is writes as the snapshot was read.
	snapWrites uint64
	snapGen    uint64
	noSnapAt   time.Time
	// zonePut is the zone this device last tried to set an unset 我的时区
	// to (zone.go).
	zoneMu  sync.Mutex
	zonePut string
	// writes counts the requests through this Live that are not reads
	// (writeTracker); slow is the lists kept a while (slowlists.go).
	writes atomic.Uint64
	slow   slowLists
	// told counts what this Live was told others changed: another
	// device's actions on this machine, a joined Hub's notices.
	told atomic.Uint64
	// modelsAsked: the pool's models are being asked for apart (poolModels)
	modelsAsked atomic.Bool
	// bundleURL is the Hub's own service, which bundles reads (bundle.go):
	// "" for this machine's; raw is the transport under the Live's.
	bundleURL string
	raw       http.RoundTripper
	bnd       bundles
	// fullSig is the probe's fingerprint of the last whole read (under
	// mu, with seen); fullSigOK when all its parts were read.
	fullSig   [32]byte
	fullSigOK bool
	// attn is the Hub's Needs-You queue as last read: kept through a read
	// that failed, so the queue (and what notifies) does not flicker.
	attnMu sync.Mutex
	attn   []AttentionItem
}

// hubRelease is the Paddock release the Hub runs and what hosts it, asked
// at most once a minute ("" when unknown). A Hub that watches this
// device's reads is asked with them (GET hub /v1/whoami, bundled and
// watched): it costs nothing more, and a change is told.
func (l *Live) hubRelease(ctx context.Context) (release, build string) {
	if l.bundleURL != "" && l.watched() {
		var who struct {
			Hub struct {
				Release    string `json:"release"`
				Build      string `json:"build"`
				RelayLimit bool   `json:"relay_limit"`
			} `json:"hub"`
		}
		if err := getJSON(ctx, l.agentd.HTTP, l.bundleURL+"/v1/whoami", &who); err == nil {
			l.selfMu.Lock()
			l.selfRel, l.selfBuild, l.selfAt = who.Hub.Release, who.Hub.Build, time.Now()
			l.selfLimit, l.selfLimitOK = who.Hub.RelayLimit, true
			l.selfMu.Unlock()
			return who.Hub.Release, who.Hub.Build
		}
	}
	if l.hubSelf == nil {
		return "", ""
	}
	l.selfMu.Lock()
	defer l.selfMu.Unlock()
	if !l.selfAt.IsZero() && time.Since(l.selfAt) < time.Minute {
		return l.selfRel, l.selfBuild
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, b, err := l.hubSelf(rctx)
	if err != nil {
		return l.selfRel, l.selfBuild // asked again next time
	}
	l.selfRel, l.selfBuild, l.selfAt, l.selfLimitOK = r, b, time.Now(), false
	return r, b
}

// hubRelayLimit: see LiveOptions.RelayLimit; as whoami said it when read
// with the bundle.
func (l *Live) hubRelayLimit() bool {
	l.selfMu.Lock()
	limit, ok := l.selfLimit, l.selfLimitOK
	l.selfMu.Unlock()
	if ok {
		return limit
	}
	return l.relayLimit != nil && l.relayLimit()
}

// LiveOptions configure Live.
type LiveOptions struct {
	Gateway string // base URL, DefaultGateway when empty
	Agentd  string // base URL, DefaultAgentd when empty
	// HTTP carries the requests: a plain client for this machine, or one
	// whose transport goes through the relay to a remote Hub.
	HTTP *http.Client
	// FileURL makes page URLs for attachments ("att:<hash>").
	FileURL func(ref string) string
	// Kind names the source, "live" by default.
	Kind string
	// Link reports how the Hub is reached (local, lan, private, direct,
	// relay; "" while disconnected) and this device's permission there.
	Link func() (route, perm string)
	// Paired lists the devices paired with the Hub, for Devices.
	Paired func(ctx context.Context) ([]Device, error)
	// Name is the Hub's name; this machine's when empty.
	Name string
	// Local is this computer's agent sign-ins, offered to a Hub it is
	// joined to (signinimport.go).
	Local *LocalSignIns
	// HubSelf says the Paddock release the Hub runs and what hosts it
	// ("app" or "cli"); nil, or "" release, when unknown.
	HubSelf func(ctx context.Context) (release, build string, err error)
	// RelayLimit reports whether the Hub's relay room passed its daily
	// share of messages (HubInfo.RelayLimit); nil when unknown.
	RelayLimit func() bool
	// Bundle is the base URL of the Hub's own service ("http://hub"),
	// which answers bundled reads (bundle.go); "" for this machine.
	Bundle string
	// Away is told when a phone's watcher stops for the background
	// (true) and starts again in front (false): the link lets the Hub
	// know, and lets the relay go a while after (remote.Client.Away).
	Away func(away bool)
	// Changes subscribes to the change signals of this machine's agentd
	// when it runs in this process (agentd.Manager.OnChange): the
	// workspace is read after them instead of every few seconds, and not
	// at all while the window is hidden (localSafety in front).
	Changes func(fn func(what string)) (stop func())
}

// With change signals this machine's workspace is read again after them,
// and else every localSafety in front (what no signal covers: the
// gateway's quotas from other clients); hidden, only after them, at
// most every wakeGapHidden.
const (
	localSafety   = 5 * time.Minute
	wakeGapHidden = 30 * time.Second
)

// NewLive makes a Live source and starts watching for changes.
func NewLive(o LiveOptions) *Live {
	if o.Gateway == "" {
		o.Gateway = DefaultGateway
	}
	if o.Agentd == "" {
		o.Agentd = DefaultAgentd
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Transport: netproxy.Local.Transport, Timeout: 10 * time.Second} // the Hub: never through a proxy
	}
	if o.FileURL == nil {
		o.FileURL = func(ref string) string { return ref }
	}
	if o.Kind == "" {
		o.Kind = "live"
	}
	l := &Live{kind: o.Kind, name: o.Name, link: o.Link, paired: o.Paired, local: o.Local, hubSelf: o.HubSelf, relayLimit: o.RelayLimit, away: o.Away,
		fileURL: o.FileURL, convs: map[string]*liveConv{}, subs: map[chan Change]struct{}{}, kick: make(chan struct{}, 1), closed: make(chan struct{})}
	// Every request goes through writeTracker: an action of this device
	// has the kept lists read again (slowlists.go).
	hc := *o.HTTP
	next := hc.Transport
	if next == nil {
		next = netproxy.Local.Transport
	}
	l.raw, l.bundleURL = next, o.Bundle
	hc.Transport = writeTracker{next: bundleTransport{next: next}, writes: &l.writes}
	l.gateway, l.agentd = &Gateway{Base: o.Gateway, HTTP: &hc}, &Agentd{Base: o.Agentd, HTTP: &hc}
	if o.Changes != nil && o.Link == nil {
		sig := make(chan struct{}, 1)
		l.signalled = true
		stop := o.Changes(func(what string) {
			if what == "write" { // agentd.ChangeWrite: someone's action
				l.told.Add(1)
			}
			// agentd may hold its locks here: hand it over, never block
			select {
			case sig <- struct{}{}:
			default:
			}
		})
		go func() {
			defer stop()
			for {
				select {
				case <-l.closed:
					return
				case <-sig:
					l.wake()
				}
			}
		}()
	}
	go l.poll()
	return l
}

func (l *Live) Kind() string { return l.kind }

// Close stops watching.
func (l *Live) Close() error {
	l.once.Do(func() {
		close(l.closed)
		l.mu.Lock()
		for _, c := range l.convs {
			c.stop()
		}
		l.mu.Unlock()
	})
	return nil
}

func (l *Live) notify(ch Change) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for s := range l.subs {
		select {
		case s <- ch:
		default:
		}
	}
}

// Changes delivers changes until ctx ends.
func (l *Live) Changes(ctx context.Context) <-chan Change {
	ch := make(chan Change, 32)
	l.mu.Lock()
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
		case <-l.closed:
		}
		l.mu.Lock()
		delete(l.subs, ch)
		l.mu.Unlock()
	}()
	return ch
}

// Watch intervals: agentd has no workspace-wide event stream yet, so the
// workspace is re-read on a timer that backs off while nothing changes
// (CONCEPTS-愿景-2026-11 (git history) §13.5: no busy polling, only timers with backoff) and is
// woken early by the session streams and by actions.
//
// Through the relay every request and answer is billed to its Durable
// Object (shared by every Paddock user), so a Hub reached that way is read
// less often, and much less while the app is in the background (the
// session streams still wake the watcher for approvals and turns ending).
const (
	watchMin = 3 * time.Second
	watchMax = 60 * time.Second
	// watchOffline is the longest wait while the Hub does not answer.
	watchOffline = 10 * time.Second

	watchMinRelay = 6 * time.Second
	watchMaxRelay = 2 * time.Minute

	watchMinAway     = 30 * time.Second
	watchMaxAway     = 5 * time.Minute
	watchOfflineAway = 2 * time.Minute
)

// foreground is whether the app is in front (SetForeground); fgWake is
// closed, and replaced, when it comes back.
var (
	foreground atomic.Bool
	fgMu       sync.Mutex
	fgWake     = make(chan struct{})
)

func init() { foreground.Store(true) }

// SetForeground tells the watchers whether the app is in front (its window
// shown and active, a phone's app open). A remote Hub is read much less
// often while it is not; coming back reads it at once.
func SetForeground(fg bool) {
	if foreground.Swap(fg) == fg || !fg && !awayStops.Load() {
		return
	}
	// back in front: read at once; a phone leaving it: stop at once
	// (and let the relay link go: LiveOptions.Away)
	wakeWatchers()
}

func wakeWatchers() {
	fgMu.Lock()
	close(fgWake)
	fgWake = make(chan struct{})
	fgMu.Unlock()
}

// awayStops: the watchers stop while the app is not in front (a phone:
// pushes tell of approvals and turns ending meanwhile, and the system
// soon suspends it anyway); else they read less often.
var awayStops atomic.Bool

// StopWhenAway makes the watchers of a remote Hub stop reading it while
// the app is not in front, and stop following conversations; back in
// front they read it at once. The phone sets it.
func StopWhenAway(stop bool) { awayStops.Store(stop) }

func foregroundWake() <-chan struct{} {
	fgMu.Lock()
	defer fgMu.Unlock()
	return fgWake
}

// watchLimits are the watcher's shortest and longest waits, and the
// longest while the Hub does not answer, for how the Hub is reached now.
func (l *Live) watchLimits() (lo, hi, offline time.Duration) {
	if l.link == nil {
		return watchMin, watchMax, watchOffline // this machine's own
	}
	if !foreground.Load() {
		return watchMinAway, watchMaxAway, watchOfflineAway
	}
	if route, _ := l.link(); route == "relay" {
		return watchMinRelay, watchMaxRelay, watchOffline
	}
	return watchMin, watchMax, watchOffline
}

// wake re-reads the workspace soon and resets the backoff.
func (l *Live) wake() {
	l.mu.Lock()
	l.gen++
	l.mu.Unlock()
	l.invalidateSnapshot()
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// Wakes are merged: a burst of them (a turn's status events, an approval
// asked and answered) is one read, wakeSettle after the first, and reads
// they bring are at least wakeGap apart (wakeGapRelay through the relay,
// where each is a dozen billed messages).
const (
	wakeSettle   = 250 * time.Millisecond
	wakeGap      = 2 * time.Second
	wakeGapRelay = 4 * time.Second
)

// wakeAfter is how long a wake waits, the last read having begun at last.
func (l *Live) wakeAfter(last time.Time) time.Duration {
	gap := wakeGap
	if l.link != nil {
		if route, _ := l.link(); route == "relay" {
			gap = wakeGapRelay
		}
	}
	if l.watched() {
		return wakeSettleWatched
	}
	if l.signalled && !foreground.Load() {
		gap = wakeGapHidden
	}
	return max(wakeSettle, time.Until(last.Add(gap)))
}

// Push, not poll: while the Hub watches this device's reads (notice.go)
// nothing is read on a timer but a long safety read (watchSafety, which
// also keeps a quiet relay session from going stale: relayStale is 25
// minutes); a read happens when the Hub says something changed, when this
// device acts, when the link is made again and when the app comes back to
// the front. Its kept answers stand for the rest.
const (
	watchSafety = 24 * time.Minute
	// wakeSettleWatched: a wake while watched reads what the notice
	// brought, which costs no message.
	wakeSettleWatched = 20 * time.Millisecond
)

// poll re-reads the gateway and agentd, on a backing-off timer or when
// woken, and tells of a change when what they return differs.
func (l *Live) poll() {
	wait := watchMin
	t := time.NewTimer(wait)
	defer t.Stop()
	stop := func() {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}
	// woken: a wake is waiting for its read (wakeAfter); lastRead is
	// when the last whole read began.
	woken := false
	// gone counts the reads in a row that found the Hub not answering:
	// it is tried less and less often (goneWait), and at once when the
	// app comes back to the front.
	gone := 0
	var lastRead time.Time
	for {
		lo, _, _ := l.watchLimits()
		kicked := false
		select {
		case <-l.closed:
			return
		case <-t.C:
			if !woken && l.signalled && !foreground.Load() {
				continue // hidden: read after a signal only
			}
			if !woken && l.watched() {
				// The safety read: one small round trip says whether the
				// Hub still watches (what changed then comes as a notice);
				// else every answer kept is checked.
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				still := l.stillWatched(ctx)
				cancel()
				if still {
					t.Reset(watchSafety)
					continue
				}
				l.staleAll()
			}
		case <-l.kick:
			if !woken {
				woken = true
				stop()
				t.Reset(l.wakeAfter(lastRead))
			}
			continue
		case <-foregroundWake():
			stop()
			wait, gone = watchMin, 0
			if l.watched() {
				l.staleAll()
			}
		}
		if fg := foregroundWake(); awayStops.Load() && l.link != nil && !foreground.Load() {
			// A phone in the background reads nothing and follows no
			// conversation, and the Hub tells it nothing; back in front
			// it reads at once, every answer checked.
			stop()
			l.idleConvs(0)
			if l.away != nil {
				l.away(true)
			}
			select {
			case <-l.closed:
				return
			case <-fg:
			}
			if l.away != nil {
				l.away(false)
			}
			l.staleAll()
			wait = watchMin
		}
		if woken {
			// the read a wake waited for (or one that comes first)
			kicked, woken, wait = true, false, lo
		}
		// A timer, or the app back in front: the Hub is asked whether its
		// board changed (one round trip) before it is read whole
		// (slowlists.go). A wake reads it whole. A watched Hub needs no
		// asking: the read takes only what changed.
		if !kicked && !l.watched() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			same := l.unchangedSinceFull(ctx)
			cancel()
			if same {
				_, hi, _ := l.watchLimits()
				wait = min(max(wait*2, lo), hi)
				t.Reset(wait)
				continue
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		lastRead = time.Now()
		w, err := l.Workspace(ctx)
		cancel()
		lo, hi, offline := l.watchLimits()
		if err != nil {
			wait = min(max(wait*2, lo), hi)
			if l.link != nil {
				gone++
				wait = max(wait, goneWait(gone, offline))
			}
			t.Reset(wait)
			continue
		}
		h := workspaceWatchHash(w)
		l.mu.Lock()
		changed := h != l.lastHash
		l.lastHash = h
		// Stop following conversations no page asked for in a while.
		l.idleConvsLocked(convIdle)
		l.mu.Unlock()
		if changed {
			wait = lo
			l.notify(Change{Kind: "workspace", Workspace: w})
		} else {
			wait = min(max(wait*2, lo), hi)
		}
		if l.watched() {
			wait = l.safetyIn()
		}
		if l.signalled {
			if !foreground.Load() {
				continue // hidden: read after a signal only (or back in front)
			}
			wait = localSafety
		}
		if !w.Hub.Online && l.link == nil {
			wait = min(wait, offline) // this machine's: its services start soon
		} else if !w.Hub.Online {
			gone++
			wait = goneWait(gone, offline) // soon at first, then rarely
		} else {
			gone = 0
		}
		t.Reset(wait)
	}
}

// goneMax is the longest wait between tries of a Hub that does not
// answer (a phone's Hub that is gone, or off): two tries at offline, then
// twice as long each time up to it.
const goneMax = 10 * time.Minute

func goneWait(gone int, offline time.Duration) time.Duration {
	if gone <= 2 {
		return offline
	}
	return min(offline<<min(gone-2, 10), goneMax)
}

// workspaceWatchHash is what the watcher compares to tell a change. Clocks
// that move on every read are left out (when it was read, the flow's and
// the snapshot's time, a node's last heartbeat) and a node's load, memory
// and latency are rounded: with them every idle read was a "change", which
// kept the watcher at its shortest wait and redrew every page each time.
func workspaceWatchHash(w *Workspace) [sha256.Size]byte {
	snapshot := *w
	snapshot.Updated = time.Time{}
	if w.Flow != nil {
		f := *w.Flow
		f.Now = time.Time{}
		snapshot.Flow = &f
	}
	if w.Snapshot != nil {
		s := *w.Snapshot
		s.Built = time.Time{}
		snapshot.Snapshot = &s
	}
	snapshot.Devices = make([]Device, len(w.Devices))
	for i, d := range w.Devices {
		d.LastSeen = time.Time{}
		d.Load = math.Round(d.Load*20) / 20 // 5%
		d.Mem = math.Round(d.Mem*20) / 20
		d.Latency = d.Latency / 50 * 50 // 50 ms
		snapshot.Devices[i] = d
	}
	b, _ := json.Marshal(&snapshot)
	return sha256.Sum256(b)
}

// recentWorkspace is the last workspace read, if it is younger than
// watchMin and nothing woke the watcher since; else a new read. A
// session's detail needs only its agent, task and team from it, and it was
// read anew for every change of every open conversation: a dozen requests
// to the gateway and agentd and all their lists decoded, many times a
// second with several agents streaming (most of the app's garbage, and so
// of its GC).
func (l *Live) recentWorkspace(ctx context.Context) (*Workspace, error) {
	l.mu.Lock()
	w := l.seen
	fresh := w != nil && l.seenGen == l.gen && time.Since(l.seenAt) < watchMin
	l.mu.Unlock()
	if fresh {
		return w, nil
	}
	return l.Workspace(ctx)
}

var hostname = sync.OnceValue(func() string {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local")
	if h == "" {
		h = noHostName()
	}
	return h
})

func mapStatus(s string) Status {
	switch s {
	case "starting":
		return StatusStarting
	case "running":
		return StatusRunning
	case "waiting":
		return StatusWaiting
	case "idle":
		return StatusIdle
	case "stopped", "exited":
		return StatusStopped
	case "error":
		return StatusError
	}
	return Status(s)
}

// endError is a session's error when it failed (to start, or after) or
// its agent exited by itself: "exited" shows as stopped, and its reason
// went with it.
func endError(status, err string) string {
	if status == "error" || status == "exited" {
		return err
	}
	return ""
}

// Workspace composes the workspace from the gateway and agentd. Either
// may be down: the workspace then says so in Notices.
// unreachableHub says a paired Hub does not answer, in the pages'
// language; the workspace watcher keeps trying.
func unreachableHub(name string) string {
	if Lang() == "zh" {
		return "连不上 " + name + "。它开着吗？本设备和它在同一网络吗，或者它的中继开了吗？正在重新连接…"
	}
	return "Cannot reach " + name + ". Is it on, and is this device on its network or its relay on? Reconnecting…"
}

func (l *Live) Workspace(ctx context.Context) (*Workspace, error) {
	ctx = l.withBundle(ctx, "workspace")
	defer l.doneBundle(ctx)
	ctx = context.WithValue(ctx, hubReadKey{}, l) // HubGet
	l.mu.Lock()
	gen := l.gen
	l.mu.Unlock()
	w := &Workspace{Source: l.kind, Updated: time.Now().UTC(),
		Hub: HubInfo{Name: l.machine(), Address: l.agentd.Base, Link: "local", Perm: "full"}}
	w.Here = l.machine()
	if l.kind == "hub" {
		w.Here = hostname()
	}
	if l.link != nil {
		route, perm := l.link()
		w.Hub.Link, w.Hub.Perm = nonEmpty(route, "offline"), nonEmpty(perm, "view")
		w.Hub.Encrypted = route != "local"
	}
	w.Hub.Release, w.Hub.Build = l.hubRelease(ctx)
	w.Hub.RelayLimit = l.hubRelayLimit()
	var (
		wg       sync.WaitGroup
		gs       *GatewayStatus
		gerr     error
		agents   []AgentdAgent
		sessions []AgentdMeta
		hidden   map[string]bool
		approv   []AgentdApproval
		limits   map[string]LimitInfo
		wfs      []WorkflowInfo
		aerr     error
		tl       teamLayer
		defs     map[string]AgentDefault
		models   []string
		nodes    []NodeStatus
		nerr     error
		sec      *secretaryWire
		lib      []LibraryItem
		drafts   []Draft
		attn     []AttentionItem
		attnErr  error
		events   []Deadline
		snap     *Snapshot
		noSnap   bool
		zone     string
	)
	var probe probeParts
	wg.Add(4)
	go func() { defer wg.Done(); gs, gerr = l.gateway.Status(ctx) }()
	go func() { defer wg.Done(); w.RouteLog, w.Flow = l.gateway.Routes(ctx), l.gateway.Flow(ctx) }()
	go func() {
		defer wg.Done()
		models = l.poolModels(ctx)
	}()
	go func() {
		defer wg.Done()
		// The programs, the sessions and the approvals at once; the rest
		// needs them to have answered.
		var serr, perr error
		var first sync.WaitGroup
		first.Add(3)
		go func() {
			defer first.Done()
			agents, aerr = l.slow.agents.get(l, slowKeep, func() ([]AgentdAgent, error) { return l.agentd.Agents(ctx) })
		}()
		go func() { defer first.Done(); sessions, serr = l.agentd.Sessions(ctx) }()
		go func() { defer first.Done(); approv, perr = l.agentd.Queue(ctx) }()
		first.Wait()
		if aerr == nil {
			aerr = serr
		}
		if aerr == nil {
			aerr = perr
		}
		if aerr != nil {
			return
		}
		probe.Sessions, probe.Approvals = slices.Clone(sessions), approv
		if aerr == nil {
			// Archived conversations stay searchable but leave the board;
			// deleted ones (kept 30 days; agentd's session index does not
			// know) leave it too.
			hidden = l.archivedIDs(ctx)
			if g := goneIdle(sessions); len(g) > 0 {
				hidden = maps.Clone(hidden) // the archived set is kept: not written to
				if hidden == nil {
					hidden = map[string]bool{}
				}
				maps.Copy(hidden, g)
			}
			if len(hidden) > 0 {
				sessions = slices.DeleteFunc(sessions, func(s AgentdMeta) bool { return hidden[s.ID] })
			}
		}
		// The rest all at once: through the relay each was a round trip
		// after the last.
		var rest sync.WaitGroup
		run := func(fn func()) {
			rest.Add(1)
			go func() { defer rest.Done(); fn() }()
		}
		if slices.ContainsFunc(approv, func(a AgentdApproval) bool { return a.Type == "workflow_limit" }) {
			run(func() { limits, _ = l.agentd.workflowApprovals(ctx) })
		}
		run(func() {
			tl = l.readTeams(ctx)
			tl.teams, tl.hidden = withoutHidden(tl.teams, hidden), hidden
		})
		run(func() { wfs, _ = l.Workflows(ctx) }) // nil when this agentd has no workflow engine
		run(func() {
			defs, _ = l.slow.defaults.get(l, slowKeep, func() (map[string]AgentDefault, error) { return l.agentd.Defaults(ctx) })
		})
		run(func() {
			nodes, nerr = l.slow.nodes.get(l, nodesKeep, func() ([]NodeStatus, error) { return l.agentd.Nodes(ctx) })
		})
		run(func() { sec, _ = l.agentd.secretary(ctx) }) // nil when this agentd has no secretary (secretary.go)
		run(func() { drafts = l.agentd.drafts(ctx) })    // drafts.go: none from a Hub without them
		run(func() {
			lib, _ = l.slow.library.get(l, slowKeep, func() ([]LibraryItem, error) { return l.agentd.Library(ctx), nil })
		})
		if l.attentionApart() {
			// a Hub whose snapshot does not carry the queue (oldhub.go)
			run(func() { attn, attnErr = l.agentd.readAttention(ctx) })
		}
		run(func() { events, _ = l.Deadlines(ctx, "") })
		run(func() {
			// zone.go: 我的时区, set from this device's when unset; "" is not kept
			zone, _ = l.slow.zone.get(l, slowKeep, func() (string, error) {
				if z := l.myZone(ctx); z != "" {
					return z, nil
				}
				return "", errNoZone
			})
		})
		run(func() { snap, noSnap = l.readSnapshot(ctx) })
		rest.Wait()
		if snap.hasAttention() {
			// the queue as the snapshot carries it
			attn, attnErr = snap.Attention, nil
			probe.Attention = nil
		} else {
			probe.Attention = attn
		}
		probe.Drafts, probe.Snapshot = drafts, snap
	}()
	wg.Wait()
	w.Snapshot = snap
	if gerr == nil {
		probe.Gateway = gs
	}
	// A joined machine whose Hub answers but has no flow route is from
	// before the routing routes (or its policy refuses them).
	w.Hub.OldRouting = l.link != nil && gerr == nil && w.Flow == nil
	if w.RouteLog == nil {
		w.RouteLog = []RouteEntry{}
	}

	if gerr == nil {
		w.Hub.Gateway = true
		w.Accounts = gs.Accounts()
		w.OwnLogins = gs.ownLogins()
		NameAccounts(w)
		w.Groups = gs.Groups
		w.CostUSD, w.CostCNY = gs.CostUSD, gs.CostCNY
		w.Failover = gs.Failover
		w.Mask = gs.Mask
	} else {
		w.Notices = append(w.Notices, "The gateway is not answering at "+l.gateway.Base+": start it with `paddock`.")
	}
	if aerr == nil {
		w.Hub.Agentd = true
	} else {
		w.Notices = append(w.Notices, "agentd is not answering at "+l.agentd.Base+": start it with `paddock hub start` or open the app.")
	}
	w.Hub.Online = w.Hub.Gateway || w.Hub.Agentd
	if l.kind == "hub" && !w.Hub.Online {
		// Another machine's Hub (a phone's, a joined machine's): one line
		// that names it, not the services' addresses and commands to run
		// them here.
		w.Notices = []string{unreachableNotice(w.Hub.Name, aerr)}
	}

	w.Workflows = wfs
	w.Events = events
	w.MyZone = zone
	if lib != nil {
		w.Library = lib
	}
	w.Defaults = defs
	if w.Defaults == nil {
		w.Defaults = map[string]AgentDefault{}
	}
	w.Models = ModelList(models, w.Groups)
	// The Hub machine's versions, as it reports them among the nodes.
	versions := map[string]string{}
	if nerr == nil {
		for _, n := range nodes {
			if n.Kind == "hub" && n.Info != nil {
				ins, _ := dedupPrograms(n.Info.Agents)
				for _, a := range ins {
					versions[a.ID] = a.Version
				}
			}
		}
	}
	// The programs are on the Hub's machine, named as the device list
	// names it (its label or computer name): the host name the app knows
	// matched no machine of the pages' lists, which then showed none.
	hubMachine := l.machine()
	if nerr == nil {
		for _, n := range nodes {
			if n.Kind == "hub" {
				hubMachine = nonEmpty(n.Label, n.Name)
				break
			}
		}
	}
	// and every page names it so (the Hub's name, the conversations'
	// machine), not by its host name: one machine, one name
	if hubMachine != "" {
		if hubMachine != w.Hub.Name {
			l.shown.Store(hubMachine)
		}
		// This machine named as the Hub's machine: on the first read (its
		// host name was the Hub's name) and on every read after (the Hub's
		// name is then the shown one), or here flipped from read to read.
		if w.Here == w.Hub.Name || w.Here == nonEmpty(l.name, hostname()) {
			w.Here = hubMachine
		}
		w.Hub.Name = hubMachine
	}
	byID := map[string]AgentdAgent{}
	for _, a := range agents {
		byID[a.ID] = a
		d := w.Defaults[a.ID]
		p := Program{ID: a.ID, Name: a.Name, Icon: a.Icon, Device: nonEmpty(d.Device, hubMachine), Version: versions[a.ID], Installed: a.Installed,
			ACP: "native", Wiring: ifThen(d.Direct, "direct", "gateway"), Install: a.Install, Model: d.Model}
		if !a.Installed {
			p.Wiring = "unwired"
		}
		p.Tunable, p.UserDefaultMode = a.Tunable, a.UserDefaultMode
		p.NoMCP, p.GatewayOnly, p.SignIn = a.NoMCP, a.GatewayOnly, a.SignIn
		p.NoAsk, p.Can = a.NoAsk, a.Can
		p.MinVersion = a.MinVersion
		if r := a.Reported; r != nil {
			p.Reported = &AgentReported{Modes: r.Modes, Models: r.Models, Options: configOptions(r.Options), Capabilities: r.Capabilities}
		}
		w.Programs = append(w.Programs, p)
	}
	projects := map[string]bool{}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].Updated.After(sessions[j].Updated) })
	running := 0
	for _, s := range sessions {
		repo := s.Repo
		if repo == "" {
			repo = checkoutOf(s.Dir)
		}
		pid := "p:" + repo
		if !projects[pid] {
			projects[pid] = true
			// the project's branch is its checkout's, not a session's worktree branch
			br := s.RepoBranch
			if br == "" && s.Worktree == "" {
				br = s.Branch
			}
			w.Projects = append(w.Projects, Project{ID: pid, Name: filepath.Base(repo), Path: repo, Branch: br, Gone: s.DirGone, Away: s.DiskAway})
		}
		title := convTitle(s.Title)
		if title == "" {
			title = fmt.Sprintf("%s in %s", nonEmpty(s.AgentName, s.Agent), filepath.Base(s.Dir))
		}
		st := mapStatus(s.Status)
		if st == StatusRunning || st == StatusWaiting || st == StatusStarting {
			running++
		}
		w.Tasks = append(w.Tasks, Task{ID: s.ID, ProjectID: pid, Title: title, Branch: s.Branch,
			Template: "solo", Lead: s.ID, Created: s.Created, Updated: s.Updated})
		icon := s.Icon
		if icon == "" {
			icon = byID[s.Agent].Icon
		}
		activity := ""
		switch st {
		case StatusWaiting:
			activity = "Waiting for your approval"
		case StatusRunning:
			activity = "Working"
		case StatusError:
			activity = s.Error
		}
		if s.Outage != nil {
			activity = s.Outage.Text()
		}
		if s.Offline {
			activity = "Node " + s.Node + " is offline"
		}
		mode, until := modeOf(s)
		w.Agents = append(w.Agents, Agent{ID: s.ID, TaskID: s.ID, Name: "Lead", Role: RoleLead, Program: s.Agent, Mode: mode, ModeUntil: until, PlanOver: planOver(s),
			ProgramName: nonEmpty(s.AgentName, byID[s.Agent].Name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model),
			Device: nonEmpty(s.Node, l.machine()), Offline: s.Offline, Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, StartedAs: s.SignIn.Name(), SignedInAs: s.SignInNow.Name(), Status: st, Background: st == StatusIdle && s.Background > 0, Activity: activity, Error: endError(s.Status, s.Error), Branch: s.Branch, Dir: s.Dir, Turns: s.Turns,
			Started: s.Created, Updated: s.Updated, View: viewOf(s.View), AutoCompact: s.AutoCompact, Asleep: restingStop(st, s.StopReason, historyOf(s.History)), Outage: s.Outage, Browser: s.Browser, History: historyOf(s.History)})
	}
	if aerr == nil {
		l.kickConvs(sessions)
	}
	if tl.err == nil && aerr == nil {
		l.applyTeams(w, tl, sessions, byID)
	}
	NameLeads(w)
	w.Projects = ListedProjects(w)
	agentOf := map[string]Agent{}
	for _, a := range w.Agents {
		agentOf[a.ID] = a
	}
	for _, a := range approv {
		if hidden[a.Session] {
			continue
		}
		switch agentOf[a.Session].Status {
		case StatusStopped, StatusError:
			if a.Type == "permission" || a.Type == "question" || a.Type == "mode" {
				continue
			}
		}
		if hidden[a.Session] {
			continue
		}
		// One queue: what an agent answers now is kept apart, so nothing
		// that counts what waits for the person counts it.
		if a.ForAgent() {
			w.Routed = append(w.Routed, approvalOf(a, agentOf[a.Session], limits))
			continue
		}
		w.Approvals = append(w.Approvals, approvalOf(a, agentOf[a.Session], limits))
	}
	applySecretary(w, sec)
	applyStates(w, snap, noSnap) // states.go: the snapshot's
	w.Drafts = drafts
	w.Attention = l.keepAttention(attn, attnErr)
	if aerr == nil {
		w.BgTasks = l.backgroundTasks(ctx, sessions) // graphkids.go
	}
	if nerr == nil && len(nodes) > 0 {
		w.Devices = nodeDevices(nodes)
		for i := range w.Devices {
			if l.kind == "hub" {
				// Another machine's Hub: this machine is among its nodes
				// when it runs agents for it, by the name it joined as.
				d := w.Devices[i]
				w.Devices[i].This = d.Kind != "hub" && strings.EqualFold(strings.TrimSuffix(strings.TrimPrefix(d.ID, "node:"), ".local"), w.Here)
			}
		}
	} else {
		w.Devices = []Device{{ID: "this", Name: l.machine(), Kind: "hub", OS: runtime.GOOS, Online: w.Hub.Agentd,
			Agentd: ifThen(w.Hub.Agentd, "running", ""), Agents: running, Address: hubAddress(l.kind, l.agentd.Base), This: l.kind != "hub"}}
	}
	w.SignIns = l.machineSignIns(nodes)
	if l.paired != nil {
		if ds, err := l.paired(ctx); err == nil {
			w.Devices = append(w.Devices, ds...)
		}
	}
	if aerr == nil && tl.err != nil {
		w.Notices = append(w.Notices, "This agentd has no team layer ("+tl.err.Error()+"): each session shows as a task of its own.")
	}
	if n := hubTooOldNotice(w.Hub.Name, w.Hub.Release); n != "" && w.Hub.Online {
		w.Notices = append(w.Notices, n) // oldhub.go
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if w.Hub.Online {
		l.seen, l.seenAt, l.seenGen = w, time.Now(), gen
		l.fullSigOK = aerr == nil && attnErr == nil
		if l.fullSigOK {
			l.fullSig = probe.sig()
		}
		return w, nil
	}
	return lastSeen(l.seen, w), nil
}

// Seed gives the Live the workspace this device kept from its last run
// (the shell's disk cache): shown, marked offline, while the Hub does not
// answer, rather than an empty workspace. A read of the Hub replaces it.
func (l *Live) Seed(w *Workspace) {
	if w == nil {
		return
	}
	l.mu.Lock()
	if l.seen == nil {
		l.seen = w // seenAt zero: never reused as a recent read
	}
	l.mu.Unlock()
}

// lastSeen is what the pages show while the Hub does not answer (now):
// what it last said (seen), with the Hub's state and notices of now and
// the Hub's machine offline; now itself before the Hub ever answered.
func lastSeen(seen, now *Workspace) *Workspace {
	if seen == nil {
		return now
	}
	w := *seen
	w.Updated, w.Notices = now.Updated, now.Notices
	rel, build := w.Hub.Release, w.Hub.Build
	w.Hub = now.Hub
	w.Hub.Release, w.Hub.Build = rel, build
	w.Devices = slices.Clone(seen.Devices)
	for i, d := range w.Devices {
		if d.Kind == "hub" {
			w.Devices[i].Online, w.Devices[i].Agentd = false, ""
		}
	}
	return &w
}

func nonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func ifThen(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}

// CreateTask starts a task as a team on the Hub (live_team.go): the lead
// gets the prompt; a single agent needs none and starts idle, for the
// person to talk to.
func (l *Live) CreateTask(ctx context.Context, t NewTask) (*Task, error) {
	if len(t.Members) == 0 {
		return nil, errors.New("a task needs at least one agent")
	}
	if t.ProjectPath == "" {
		return nil, errors.New("choose a project")
	}
	if strings.TrimSpace(t.Prompt) == "" && len(t.Members) != 1 {
		return nil, errors.New("describe the task")
	}
	return l.createTeam(ctx, t)
}

// checkoutOf is the project checkout a session's directory belongs to: a
// directory inside one of Paddock's worktrees (<repo>/.paddock/worktrees/
// <id>, where a review workflow's reviewer works in the author's tree
// without a repo of its own) is the repo's; any other is itself.
func checkoutOf(dir string) string {
	sep := string(filepath.Separator)
	if i := strings.LastIndex(dir, sep+".paddock"+sep+"worktrees"+sep); i > 0 {
		return dir[:i]
	}
	return dir
}

// keepAttention is the Needs-You queue to show: the Hub's, just read, or
// on an error the last one read (none yet: empty). The client never
// derives it itself.
func (l *Live) keepAttention(attn []AttentionItem, err error) []AttentionItem {
	l.attnMu.Lock()
	defer l.attnMu.Unlock()
	if err == nil {
		l.attn = attn
	}
	if l.attn == nil {
		return []AttentionItem{}
	}
	return withoutAcceptance(slices.Clone(l.attn))
}

// Woke tells the watchers that the computer woke from sleep: they read at
// once, whether or not the app is in front. The Hub's notices of what
// changed meanwhile were lost, and a window left open never went away, so
// SetForeground has nothing to say.
func Woke() { wakeWatchers() }
