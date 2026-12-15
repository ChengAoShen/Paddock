package main

import (
	"context"
	"errors"
	"os"
	"paddock/internal/agentd"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/internal/config"
	"paddock/internal/remote"
)

// Paddock is the data source chosen in Settings, which the native UI reads
// and acts on (nuiBackend.Source), and the last workspace read, for the
// shell's badges and terminal titles.
type Paddock struct {
	mu     sync.Mutex
	src    client.Source
	cancel context.CancelFunc
	gen    uint64
	// onChange is called (off the main thread) after every change, for
	// the native shell to redraw its sidebar and badges.
	onChange func()
	// cache is the last workspace, for the native shell; cacheHash is
	// its client.WatchHash, to tell the pages when a read shows nothing new.
	cache     *client.Workspace
	cacheHash [32]byte
	// hub is the paired Hub the source reads ("" for another source):
	// its workspace is kept on this device (wscache.go).
	hub string
	// soonBusy is set while refreshSoon's reload runs and soonAgain when
	// another was asked for meanwhile: one more follows it, however many
	// were asked for.
	soonBusy, soonAgain bool
}

func (p *Paddock) source() client.Source {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.src
}

// use switches the data source and forwards its changes to the native UI.
func (p *Paddock) use(kind string) {
	// This computer's node stops before another source starts (this
	// computer's own agentd among them): never both.
	thisNodeLeave(kind)
	var src client.Source
	var hub string
	var kept *client.Workspace
	l := uiLanguage()
	client.SetLanguage(l, l != "zh")
	switch kind {
	case "live":
		o := client.LiveOptions{FileURL: fileURL}
		if dev := os.Getenv("PADDOCK_AGENTD"); dev != "" && !isPhone() {
			// Development: another agentd than this machine's own (a
			// throwaway one, with its own home), and no services started:
			// the gateway is the one of that home (PADDOCK_HOME), not
			// this machine's own.
			// release/scripts/dev.sh gives host:port; the client wants a URL.
			o.Agentd = "http://" + devAgentd()
			if cfg, err := config.Load(config.Path()); err == nil {
				o.Gateway = "http://" + cfg.Listen
			}
		} else if !isPhone() {
			o.Paired = localPaired
			o.RelayLimit = hubRelayLimit
			ensureLocal()
			// agentd in this process says what changed (no timed reads)
			o.Changes = localChanges(agentd.DefaultListen)
		}
		src = client.NewLive(o)
	case "hub":
		id := settings.get().Hub
		if id == "" {
			// not paired yet: the sample in development, else nothing
			// (a release phone offers the sample; it is not a default)
			if mygo.IsDev() {
				kind, src = "mock", sample.New(true)
			} else {
				src = sample.NewEmpty()
			}
			break
		}
		// What this device kept of the Hub is shown at once, marked as
		// updating, and while the Hub does not answer (wscache.go).
		hub, kept = id, useWorkspaceCache(id)
		ls := link.source(id)
		if l, ok := ls.(interface{ Seed(*client.Workspace) }); ok {
			l.Seed(kept)
		}
		src = ls
	default:
		if !sampleAllowed() {
			src = sample.NewEmpty()
			break
		}
		kind = "mock"
		if o, ok := soakOptions(); ok {
			src = sample.NewSoak(o)
		} else {
			src = sample.New(true)
		}
	}
	if !isPhone() {
		// "This machine" hosts the Hub for paired devices (hubhost.go)
		setHubHosting(kind == "live")
		forwardsFollowSource(kind)
	}
	ctx, gen := p.switchSourceKept(src, hub, kept)
	go p.watchSource(ctx, src, gen)
	if hub != "" {
		// A paired Hub is reached over the network (the relay: seconds):
		// the app opens on what it kept, or on its loading page, and
		// shows the Hub's workspace when it answers.
		go p.refresh(ctx, src, gen)
	} else {
		p.refresh(ctx, src, gen)
	}
	thisNodeFollowSource(kind)
}

func (p *Paddock) switchSource(src client.Source) (context.Context, uint64) {
	return p.switchSourceKept(src, "", nil)
}

// switchSourceKept switches to src, of the paired Hub hub ("" for another
// source), showing kept (its workspace as this device kept it) until the
// source is read.
func (p *Paddock) switchSourceKept(src client.Source, hub string, kept *client.Workspace) (context.Context, uint64) {
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	old, oldCancel := p.src, p.cancel
	p.gen++
	gen := p.gen
	p.src, p.cancel, p.cache, p.cacheHash, p.hub = src, cancel, kept, [32]byte{}, hub
	if oldCancel != nil {
		oldCancel()
	}
	p.mu.Unlock()
	if old != nil {
		_ = old.Close()
		nativeNotify(nui.Event{Kind: nui.EventSource})
	}
	return ctx, gen
}

func (p *Paddock) watchSource(ctx context.Context, src client.Source, gen uint64) {
	changes := src.Changes(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case ch, ok := <-changes:
			if !ok || ctx.Err() != nil {
				return
			}
			switch ch.Kind {
			case "session":
				nativeNotify(nui.Event{Kind: nui.EventSession, SessionID: ch.SessionID})
			default:
				// The source's change carries the workspace it read:
				// shown as it is, not read again.
				p.refreshWith(ctx, src, gen, ch.Workspace)
			}
		}
	}
}

// refresh reloads the workspace for the shell and tells the native UI.
func (p *Paddock) refresh(ctx context.Context, src client.Source, gen uint64) {
	p.refreshWith(ctx, src, gen, nil)
}

// refreshWith is refresh with the workspace already read (w), or nil to
// read it. The native UI gets the workspace with the event, so it does not
// read it a second time, and is told when nothing in it changed.
func (p *Paddock) refreshWith(ctx context.Context, src client.Source, gen uint64, w *client.Workspace) {
	if src == nil || ctx.Err() != nil {
		return
	}
	var err error
	if w == nil {
		w, err = src.Workspace(ctx)
	}
	var h [32]byte
	if err == nil {
		h = client.WatchHash(w)
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	prev, hub := p.cache, p.hub
	unchanged := err == nil && prev != nil && h == p.cacheHash
	if err == nil {
		p.cache, p.cacheHash = w, h
	}
	p.mu.Unlock()
	if err == nil {
		if hub != "" {
			saveWorkspaceCache(hub, w)
		}
		if prev != nil && prev.Cached {
			prev = nil // the first read of the source: no notices for what came while closed
		}
		notifyWorkspace(prev, w)
		nativeNotify(nui.Event{Kind: nui.EventWorkspace, Workspace: w, Unchanged: unchanged})
	}
	if p.onChange != nil {
		p.onChange()
	}
}

// refreshSoon re-reads the workspace off the caller's goroutine (after a
// Hub notification, a device change).
//
// Calls while a reload runs are folded into one more after it: every
// Hub notification calls this, and starting a whole workspace read for
// each piled reads up on the Hub (requests timing out, the Hub in GC).
func (p *Paddock) refreshSoon() {
	p.mu.Lock()
	if p.soonBusy {
		p.soonAgain = true
		p.mu.Unlock()
		return
	}
	p.soonBusy = true
	p.mu.Unlock()
	go func() {
		for {
			p.mu.Lock()
			src, gen := p.src, p.gen
			p.soonAgain = false
			p.mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			p.refresh(ctx, src, gen)
			cancel()
			p.mu.Lock()
			if !p.soonAgain {
				p.soonBusy = false
				p.mu.Unlock()
				return
			}
			p.mu.Unlock()
		}
	}()
}

// cached returns the last workspace read, or nil.
func (p *Paddock) cached() *client.Workspace {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cache
}

// SetSource switches between the sample workspace ("mock"), this
// machine's gateway and agentd ("live") and a paired Hub ("hub"; on a
// phone not paired yet, the empty workspace that asks to pair).
func (p *Paddock) SetSource(kind string) error {
	if kind != "mock" && kind != "live" && kind != "hub" {
		return errors.New("unknown data source " + kind)
	}
	if kind == "mock" && !sampleAllowed() {
		return errors.New("this build has no sample workspace")
	}
	if kind == "hub" && settings.get().Hub == "" && !isPhone() {
		return errors.New("pair with a Hub first: scan its code (paddock devices pair)")
	}
	settings.update(func(s *Settings) { s.Source = kind })
	p.use(kind)
	return nil
}

// devAgentd is PADDOCK_AGENTD's address (host:port) on a desktop: in
// development, the throwaway agentd that "live" shows; "" otherwise.
func devAgentd() string {
	if isPhone() {
		return ""
	}
	return strings.TrimPrefix(os.Getenv("PADDOCK_AGENTD"), "http://")
}

// localHubOptions is how this machine's services are dialled directly
// (terminals, port forwards): its own, or in development the throwaway
// agentd and its home's gateway.
func localHubOptions() remote.LocalOptions {
	o := remote.LocalOptions{Agentd: devAgentd()}
	if o.Agentd != "" {
		if cfg, err := config.Load(config.Path()); err == nil {
			o.Gateway = cfg.Listen
		}
	}
	return o
}

// soakOptions reads the soak test's settings (app/soak): PADDOCK_SOAK
// agents streaming PADDOCK_SOAK_RATE events a second each (1 by default)
// for PADDOCK_SOAK_FOR (forever by default), on the sample workspace.
func soakOptions() (sample.SoakOptions, bool) {
	n, _ := strconv.Atoi(os.Getenv("PADDOCK_SOAK"))
	if n <= 0 {
		return sample.SoakOptions{}, false
	}
	o := sample.SoakOptions{Agents: n}
	o.Rate, _ = strconv.ParseFloat(os.Getenv("PADDOCK_SOAK_RATE"), 64)
	o.For, _ = time.ParseDuration(os.Getenv("PADDOCK_SOAK_FOR"))
	return o, true
}
