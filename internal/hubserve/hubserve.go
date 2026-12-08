// Package hubserve runs this machine's Hub for paired devices: the LAN
// listener with its mDNS advertisement, the relay link, pairing
// completion, sessions that reach agentd, the gateway and terminals, and
// notifications (in-app to connected devices, pushes through the relay).
// `paddock hub` and the desktop app (source "This computer") both run it,
// with the same identity and registry files under the Paddock home.
//
// One Hub per Paddock home: Start takes hub.lock there (an OS file lock,
// released when the process ends however it ends) and fails with a
// *BusyError while another process holds it, or while something else
// already listens on the LAN port (an older `paddock hub` without the
// lock). The process that does not host the Hub needs nothing from it:
// pairing offers, permissions and revocations are made in the shared
// registry files, which the running Hub re-reads.
package hubserve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/config"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

// SettingsFile is the Hub's remote settings under the Paddock home:
// {"relay": "wss://…" | "off", "listen": ":3537"}.
const SettingsFile = "remote.json"

// Settings are where the Hub listens and which relay it uses.
type Settings struct {
	Relay  string `json:"relay,omitempty"`  // resolved: "" is no relay
	Listen string `json:"listen,omitempty"` // e.g. ":3537"
}

// LoadSettings reads remote.json under home; PADDOCK_RELAY overrides its
// relay, which relay.URL resolves (unset is relay.DefaultURL, "off" is
// none). A missing file is the defaults.
func LoadSettings(home string) (Settings, error) {
	var s Settings
	var err error
	if b, rerr := os.ReadFile(filepath.Join(home, SettingsFile)); rerr == nil {
		if jerr := json.Unmarshal(b, &s); jerr != nil {
			err = fmt.Errorf("%s: %w", SettingsFile, jerr)
		}
	}
	if v := os.Getenv("PADDOCK_RELAY"); v != "" {
		s.Relay = v
	}
	s.Relay = relay.URL(s.Relay)
	if s.Listen == "" {
		s.Listen = ":" + strconv.Itoa(relay.DefaultLANPort)
	}
	return s, err
}

// RelayFlag reads a --relay value: empty, "off" or "none" is no relay.
func RelayFlag(v string) string {
	if v == "" {
		return ""
	}
	return relay.URL(v)
}

// Addrs is where devices can dial a Hub listening on listen: the listen
// address itself if it names a host, else every LAN / private-network
// address with port.
func Addrs(listen string, port int) []string {
	host, _, _ := net.SplitHostPort(listen)
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{net.JoinHostPort(host, strconv.Itoa(port))}
	}
	return relay.Addresses(port)
}

// ListenPort is listen's port (relay.DefaultLANPort if it has none).
func ListenPort(listen string) int {
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		return relay.DefaultLANPort
	}
	n, _ := strconv.Atoi(p)
	return n
}

// Listening reports whether something accepts connections on this
// machine's port.
func Listening(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Options configure a Hub; empty fields take the defaults.
type Options struct {
	Home   string // the Paddock home (config.Home())
	Listen string // LAN address, ":3537"
	Relay  string // resolved relay URL; "" is none
	Agentd string // agentd.DefaultListen
	// Gateway is the gateway's address; default the gateway.json under
	// Home's listen address.
	Gateway string
	MDNS    bool   // advertise on the local network
	Owner   string // who runs it, for BusyError: "paddock hub", "Paddock app"
	Log     *slog.Logger
	// Notify says whether a kind of notification is wanted ("approvals");
	// nil sends them all.
	Notify func(kind string) bool
	// ApprovalsEvery is how often agentd's approvals are polled; 3s.
	ApprovalsEvery time.Duration
}

// LockInfo is what hub.lock says about the process holding it.
type LockInfo struct {
	PID     int       `json:"pid"`
	Owner   string    `json:"owner,omitempty"`
	Listen  string    `json:"listen,omitempty"`
	Relay   string    `json:"relay,omitempty"`
	Started time.Time `json:"started"`
}

// BusyError says another process already hosts this home's Hub.
type BusyError struct{ Info LockInfo }

func (e *BusyError) Error() string {
	who := e.Info.Owner
	if who == "" {
		who = "another process"
	}
	if e.Info.PID > 0 {
		return fmt.Sprintf("this machine's Hub already runs in %s (pid %d)", who, e.Info.PID)
	}
	return fmt.Sprintf("this machine's Hub already runs in %s (port %s)", who, e.Info.Listen)
}

// Holder tells which process hosts home's Hub, if one does.
func Holder(home string) (LockInfo, bool) {
	l, err := acquire(home)
	if err == nil {
		l.release()
		return LockInfo{}, false
	}
	return readLock(home), errors.Is(err, errLocked)
}

func lockPath(home string) string { return filepath.Join(home, "hub.lock") }

func readLock(home string) LockInfo {
	var i LockInfo
	if b, err := os.ReadFile(lockPath(home) + ".json"); err == nil {
		_ = json.Unmarshal(b, &i)
	}
	return i
}

// Hub is a running Hub.
type Hub struct {
	ID, Name string
	Listen   string // as configured
	Port     int    // the LAN port listened on
	Relay    string // "" is none
	Server   *remote.Server

	link   *relay.HubLink
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Addrs is where devices can dial this Hub directly.
func (h *Hub) Addrs() []string { return Addrs(h.Listen, h.Port) }

// RelayOnline reports whether the relay link is up.
func (h *Hub) RelayOnline() bool { return h.link != nil && h.link.Online() }

// Done is closed once the Hub has stopped.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Err is why the Hub stopped (nil after Close), once Done is closed.
func (h *Hub) Err() error { <-h.done; return h.err }

// Close stops the Hub: sessions end, the relay link and the LAN listener
// close and hub.lock is released.
func (h *Hub) Close() {
	h.cancel()
	<-h.done
}

// Start brings up the Hub and returns once it listens (the relay link
// connects in the background). It runs until Close or ctx ends.
func Start(ctx context.Context, o Options) (*Hub, error) {
	if o.Home == "" {
		o.Home = config.Home()
	}
	if o.Listen == "" {
		o.Listen = ":" + strconv.Itoa(relay.DefaultLANPort)
	}
	if o.Agentd == "" {
		o.Agentd = agentd.DefaultListen
	}
	if o.Gateway == "" {
		cfg, err := config.Load(filepath.Join(o.Home, "gateway.json"))
		if err != nil {
			return nil, err
		}
		o.Gateway = cfg.Listen
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ApprovalsEvery <= 0 {
		o.ApprovalsEvery = 3 * time.Second
	}
	log := o.Log
	lk, err := acquire(o.Home)
	if errors.Is(err, errLocked) {
		return nil, &BusyError{Info: readLock(o.Home)}
	}
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			lk.release()
		}
	}()
	hub, err := pairing.LoadOrCreateHub(o.Home)
	if err != nil {
		return nil, err
	}
	reg := pairing.OpenRegistry(o.Home)
	ln, err := relay.ListenLAN(o.Listen)
	if err != nil {
		if p := ListenPort(o.Listen); p > 0 && Listening(p) {
			return nil, &BusyError{Info: LockInfo{Owner: "another process", Listen: o.Listen}}
		}
		return nil, fmt.Errorf("listen %s: %w", o.Listen, err)
	}
	port := ln.Port()
	info, _ := json.Marshal(LockInfo{PID: os.Getpid(), Owner: o.Owner, Listen: ln.Addr().String(), Relay: o.Relay, Started: time.Now()})
	_ = os.WriteFile(lockPath(o.Home)+".json", info, 0o600)
	if o.MDNS {
		if err := ln.Advertise(hub.ID()); err != nil {
			log.Warn("mDNS advertising unavailable", "err", err)
		}
	}
	srv := remote.NewServer(remote.ServerOptions{
		Hub: hub, Registry: reg, Log: log, Relay: o.Relay,
		Addrs: func() []string { return Addrs(o.Listen, port) },
	})
	srv.Proxy(remote.ServiceAgentd, o.Agentd, remote.AgentdPolicy)
	srv.Proxy(remote.ServiceGateway, o.Gateway, remote.GatewayPolicy)
	// Terminals: full devices type, view-only ones watch (TermService).
	srv.HandleStream(remote.ServiceTerm, pairing.PermView, remote.TermService(o.Agentd))

	ctx, cancel := context.WithCancel(ctx)
	h := &Hub{ID: hub.ID(), Name: hub.Name, Listen: o.Listen, Port: port, Relay: o.Relay, Server: srv,
		cancel: cancel, done: make(chan struct{})}
	var link *relay.HubLink
	if o.Relay != "" {
		link, err = relay.NewHubLink(relay.HubOptions{Relay: o.Relay, HubID: hub.ID(), Log: log,
			Token: func() string { return hub.IssueToken("hub", pairing.HubTokenTTL) }})
		if err != nil {
			cancel()
			srv.Close()
			ln.Close()
			return nil, err
		}
		h.link = link
	}
	ok = true

	var wg sync.WaitGroup
	errc := make(chan error, 1)
	goWG := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	goWG(func() {
		if err := srv.ServeLAN(ctx, ln); err != nil && ctx.Err() == nil {
			errc <- err
		}
	})
	goWG(func() { srv.Watch(ctx) })
	if link != nil {
		goWG(func() { _ = link.Run(ctx) })
		goWG(func() { _ = srv.ServeRelay(ctx, link) })
	}
	goWG(func() { watchApprovals(ctx, srv, o, log) })
	log.Info("hub serving", "id", hub.ID(), "name", hub.Name, "listen", ln.Addr().String(), "relay", o.Relay, "addrs", h.Addrs())
	go func() {
		select {
		case <-ctx.Done():
		case h.err = <-errc:
		}
		cancel()
		srv.Close()
		ln.Close()
		waited := make(chan struct{})
		go func() { wg.Wait(); close(waited) }()
		select {
		case <-waited:
		case <-time.After(5 * time.Second):
			log.Warn("hub: stopping took too long")
		}
		os.Remove(lockPath(o.Home) + ".json")
		lk.release()
		log.Info("hub stopped", "id", hub.ID())
		close(h.done)
	}()
	return h, nil
}

// Serve runs the Hub until ctx ends (`paddock hub`). ready, if set, is
// closed once it listens.
func Serve(ctx context.Context, o Options, ready chan<- struct{}) error {
	h, err := Start(ctx, o)
	if err != nil {
		return err
	}
	if ready != nil {
		close(ready)
	}
	<-h.Done()
	if h.err != nil {
		return h.err
	}
	return ctx.Err()
}

// watchApprovals notifies devices when approvals start waiting in agentd:
// in-app to connected ones, a push through the relay to the others.
func watchApprovals(ctx context.Context, srv *remote.Server, o Options, log *slog.Logger) {
	c := remote.Local(remote.LocalOptions{Agentd: o.Agentd})
	last := 0
	t := time.NewTicker(o.ApprovalsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var pending []json.RawMessage
		rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := c.Get(rctx, "http://agentd/v1/approvals", &pending)
		cancel()
		if err != nil {
			continue
		}
		if n := len(pending); n > last && (o.Notify == nil || o.Notify("approvals")) {
			body := "1 approval waiting"
			if n > 1 {
				body = fmt.Sprintf("%d approvals waiting", n)
			}
			nctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			reached, err := srv.Notify(nctx, remote.Notification{Title: "Paddock", Body: body, Badge: n, Collapse: "approvals", Need: pairing.PermApprove})
			cancel()
			log.Info("approvals waiting", "count", n, "notified", reached, "err", err)
		}
		last = len(pending)
	}
}
