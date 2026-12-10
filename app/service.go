package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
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
	// onChange is called (off the main thread) after every change, for
	// the native shell to redraw its sidebar and badges.
	onChange func()
	// cache is the last workspace, for the native shell.
	cache *client.Workspace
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
		}
		src = client.NewLive(o)
	case "hub":
		id := settings.get().Hub
		if id == "" {
			// not paired yet: the sample in development, else nothing
			// (a release phone offers the sample; it is not a default)
			if mygo.IsDev() {
				kind, src = "mock", client.NewMock(true)
			} else {
				src = client.NewEmpty()
			}
			break
		}
		src = link.source(id)
	default:
		if !sampleAllowed() {
			src = client.NewEmpty()
			break
		}
		kind = "mock"
		if o, ok := soakOptions(); ok {
			src = client.NewSoak(o)
		} else {
			src = client.NewMock(true)
		}
	}
	if !isPhone() {
		// "This machine" hosts the Hub for paired devices (hubhost.go)
		setHubHosting(kind == "live")
		forwardsFollowSource(kind)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	old, oldCancel := p.src, p.cancel
	p.src, p.cancel, p.cache = src, cancel, nil
	p.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if old != nil {
		_ = old.Close()
		nativeNotify(nui.Event{Kind: nui.EventSource})
	}
	go func() {
		for ch := range src.Changes(ctx) {
			switch ch.Kind {
			case "session":
				nativeNotify(nui.Event{Kind: nui.EventSession, SessionID: ch.SessionID})
			default:
				p.refresh(ctx)
			}
		}
	}()
	p.refresh(ctx)
	thisNodeFollowSource(kind)
}

// refresh reloads the workspace for the shell and tells the native UI.
func (p *Paddock) refresh(ctx context.Context) {
	src := p.source()
	if src == nil { // no source chosen yet (tests)
		return
	}
	w, err := src.Workspace(ctx)
	if err == nil {
		p.mu.Lock()
		prev := p.cache
		p.cache = w
		p.mu.Unlock()
		notifyWorkspace(prev, w)
		nativeNotify(nui.Event{Kind: nui.EventWorkspace})
	}
	if p.onChange != nil {
		p.onChange()
	}
}

// refreshSoon re-reads the workspace off the caller's goroutine (after a
// Hub notification, a device change).
func (p *Paddock) refreshSoon() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p.refresh(ctx)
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
		return errors.New("pair with a Hub first: scan its code (paddock pair)")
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
func soakOptions() (client.SoakOptions, bool) {
	n, _ := strconv.Atoi(os.Getenv("PADDOCK_SOAK"))
	if n <= 0 {
		return client.SoakOptions{}, false
	}
	o := client.SoakOptions{Agents: n}
	o.Rate, _ = strconv.ParseFloat(os.Getenv("PADDOCK_SOAK_RATE"), 64)
	o.For, _ = time.ParseDuration(os.Getenv("PADDOCK_SOAK_FOR"))
	return o, true
}
