//go:build !ios && !android

package main

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/hubserve"
	"paddock/internal/remote"
)

// This computer as a Hub (docs/DISTRIBUTED.md §10): while the workspace is
// "This machine", the app serves paired phones and laptops itself — the
// same internal/hubserve that `paddock hub` runs, with the same identity
// and registry under the Paddock home. One process per home hosts it
// (hub.lock): if a `paddock hub` already does, the app leaves it be and
// works through it (offers, permissions and revocations go to the shared
// registry, which it re-reads), and takes over once it exits (it tries
// again every few seconds, less often as it goes on). The relay setting
// (remote.json, PADDOCK_RELAY) is read as hosting starts and again when
// Settings changes it; a change restarts the Hub. A Hub that stops on its
// own starts again at once. While the Hub runs as configured nothing is
// checked on a timer.

type hubHost struct {
	passMu  sync.Mutex // one pass (or stop) at a time
	mu      sync.Mutex
	want    bool
	cur     *hubserve.Hub
	applied hubserve.Settings // what cur runs with
	busy    *hubserve.BusyError
	lastErr error
	cancel  context.CancelFunc
	kick    chan struct{}
	changed chan struct{} // closed and replaced after each pass
	started int           // passes started
	done    int           // the last finished pass
}

var hubHosting = &hubHost{kick: make(chan struct{}, 1), changed: make(chan struct{})}

// hubStart starts the Hub (a test replaces it to stay off the network).
var hubStart = hubserve.Start

// hubHostEvery is how soon the supervisor tries again to host a Hub that
// another process hosts (busy) or that failed to start; each try waits
// twice as long, up to hubHostRetryMax.
var (
	hubHostEvery    = 3 * time.Second
	hubHostRetryMax = 30 * time.Second
)

// setHubHosting turns hosting on (source "This machine") or off.
func setHubHosting(on bool) {
	h := hubHosting
	h.mu.Lock()
	h.want = on
	if on && h.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		h.cancel = cancel
		go h.run(ctx)
	}
	h.mu.Unlock()
	h.poke()
}

func (h *hubHost) poke() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

// hubRelayLimit reports whether the Hub hosted here heard from its relay
// that its room passed today's share of relayed messages.
func hubRelayLimit() bool {
	h := hubHosting
	h.mu.Lock()
	cur := h.cur
	h.mu.Unlock()
	return cur != nil && cur.RelayLimitReached()
}

// stopHubHosting stops the Hub synchronously (on quit).
func stopHubHosting() {
	h := hubHosting
	h.mu.Lock()
	h.want = false
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	h.mu.Unlock()
	h.passMu.Lock() // a pass under way finishes first
	defer h.passMu.Unlock()
	h.mu.Lock()
	cur := h.cur
	h.cur = nil
	h.mu.Unlock()
	if cur != nil {
		done := make(chan struct{})
		go func() { cur.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

func (h *hubHost) run(ctx context.Context) {
	retry := hubHostEvery
	for ctx.Err() == nil {
		h.pass(ctx)
		h.mu.Lock()
		want, cur := h.want, h.cur
		h.mu.Unlock()
		var tick <-chan time.Time
		var stopped <-chan struct{}
		switch {
		case want && cur == nil:
			// Busy or failed: try again in a while.
			tick = time.After(retry)
			retry = min(2*retry, hubHostRetryMax)
		case cur != nil:
			stopped = cur.Done() // stopped on its own: start it again
			retry = hubHostEvery
		}
		select {
		case <-ctx.Done():
			return
		case <-h.kick:
		case <-tick:
		case <-stopped:
		}
	}
}

// pass brings the Hub in line with what is wanted and configured.
func (h *hubHost) pass(ctx context.Context) {
	h.passMu.Lock()
	defer h.passMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	h.mu.Lock()
	h.started++
	gen := h.started
	want, cur, applied := h.want, h.cur, h.applied
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.done = gen
		close(h.changed)
		h.changed = make(chan struct{})
		h.mu.Unlock()
	}()
	if !want && cur == nil {
		h.mu.Lock()
		h.busy, h.lastErr = nil, nil
		h.mu.Unlock()
		return
	}
	home := config.Home()
	if cur != nil {
		select {
		case <-cur.Done():
			slog.Warn("hub stopped", "err", cur.Err())
			cur = nil
		default:
		}
	}
	st, serr := hubserve.LoadSettings(home)
	if serr != nil {
		slog.Warn("hub settings", "err", serr)
	}
	if cur != nil && (!want || !reflect.DeepEqual(st, applied)) {
		cur.Close()
		cur = nil
	}
	var busy *hubserve.BusyError
	var err error
	if want && cur == nil {
		ad := agentd.DefaultListen
		if dev := devAgentd(); dev != "" {
			ad = dev // development: the throwaway agentd the app shows
		}
		cur, err = hubStart(context.Background(), hubserve.Options{
			Home: home, Listen: st.Listen, Relay: st.Relay, Agentd: ad,
			MDNS: true, Owner: "the Paddock app", Log: slog.Default(),
			Notify: notifyWanted,
			// a full device may have this app update itself (hubupdate.go)
			Self:    remote.HubSelf{Release: appRelease(), Build: "app"},
			Updater: newAppUpdater(),
			// agentd in this process says what changed (no re-reads on timers)
			Changes: localChanges(ad),
		})
		if !errors.As(err, &busy) && err != nil {
			slog.Warn("hub unavailable", "err", err)
		}
		if err != nil {
			cur = nil
		}
	}
	h.mu.Lock()
	h.cur, h.applied, h.busy, h.lastErr = cur, st, busy, err
	h.mu.Unlock()
}

// notifyWanted says whether the person wants a kind of notification
// (Settings › Notifications); a kind not known is not sent.
func notifyWanted(kind string) bool {
	n := settings.get().Notify
	switch kind {
	case hubserve.KindApprovals:
		return n.Approvals
	case hubserve.KindDone:
		return n.Done
	case hubserve.KindErrors:
		return n.Errors
	case hubserve.KindQuota:
		return n.Quota
	case hubserve.KindMentions:
		return n.Mentions
	}
	return false
}

// running is the Hub this app hosts (nil if none), and whether another
// process on this machine hosts it instead.
func (h *hubHost) running() (*hubserve.Hub, *hubserve.BusyError, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur, h.busy, h.lastErr
}

// ready waits (up to d) for a pass that starts after the call, so a
// pairing offer made right after the app opened, or after the relay
// setting changed, finds the Hub as configured.
func (h *hubHost) ready(d time.Duration) (*hubserve.Hub, *hubserve.BusyError, error) {
	h.mu.Lock()
	target, loop := h.started+1, h.cancel != nil
	h.mu.Unlock()
	if loop {
		h.poke()
		deadline := time.After(d)
	wait:
		for {
			h.mu.Lock()
			ch, done := h.changed, h.done
			h.mu.Unlock()
			if done >= target {
				break
			}
			select {
			case <-ch:
			case <-deadline:
				break wait
			}
		}
	}
	return h.running()
}

// hubRelayChanged applies a new relay setting now.
func hubRelayChanged() { hubHosting.poke() }

// hubAfterChange applies a device change made in the registry to the
// Hub hosted here at once (a `paddock hub` elsewhere re-reads it).
func hubAfterChange() {
	if cur, _, _ := hubHosting.running(); cur != nil {
		cur.Server.Refresh()
	}
}

// hubOfferRoutes are the routes a new pairing offer carries: where this
// machine's Hub listens, and its relay. An error says no Hub serves.
func hubOfferRoutes() (addrs []string, relayURL string, err error) {
	cur, busy, herr := hubHosting.ready(2 * time.Second)
	st, _ := hubserve.LoadSettings(config.Home())
	switch {
	case cur != nil:
		return cur.Addrs(), cur.Relay, nil
	case busy != nil:
		listen := st.Listen
		if busy.Info.Listen != "" {
			listen = busy.Info.Listen
		}
		return hubserve.Addrs(listen, hubserve.ListenPort(listen)), relayOf(busy.Info, st), nil
	case herr != nil:
		return nil, "", errors.New("this machine's Hub is not running: " + herr.Error())
	}
	return nil, "", errors.New("this machine's Hub is not running: switch the workspace to This machine")
}

// relayOf is the relay the Hub in another process uses: what it wrote in
// hub.lock, or else the settings.
func relayOf(i hubserve.LockInfo, st hubserve.Settings) string {
	if i.PID > 0 {
		return i.Relay
	}
	return st.Relay
}

// liveSessions are the devices connected to the Hub hosted here, by id.
func liveSessions() map[string]string {
	cur, _, _ := hubHosting.running()
	if cur == nil {
		return nil
	}
	out := map[string]string{}
	for _, s := range cur.Server.Sessions() {
		out[s.Device.ID] = string(s.Route)
	}
	return out
}
