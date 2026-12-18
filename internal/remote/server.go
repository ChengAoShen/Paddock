package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/mux"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/secure"
)

// ServerOptions configure the Hub side.
type ServerOptions struct {
	Hub      *pairing.Hub
	Registry *pairing.Registry
	Log      *slog.Logger
	// Addrs and Relay are told to devices so they can find the Hub later;
	// SetRelay changes the relay and tells the connected devices at once.
	Addrs func() []string
	Relay string
	// HandshakeTimeout bounds each handshake; default 15s.
	HandshakeTimeout time.Duration
	// WatchEvery is how often the registry is re-read to drop revoked
	// devices when no write of it was heard (a write by another process:
	// `paddock pair`, `paddock devices`); default 30s. A write in this
	// process is heard at once (pairing.Registry.Changes).
	WatchEvery time.Duration
	// Self is what the Hub says of itself to devices (whoami).
	Self HubSelf
	// Updater updates the Hub's own Paddock at a full device's request
	// (hub /v1/update); nil: it cannot from here.
	Updater HubUpdater
	// Running counts the agents running on the Hub's machine, which an
	// update stops.
	Running func(ctx context.Context) (int, error)
}

// Server is the Hub side of remote access.
type Server struct {
	opts ServerOptions
	log  *slog.Logger

	mu       sync.Mutex
	http     map[string]httpService
	streams  map[string]streamService
	sessions map[*liveSession]struct{}
	link     *relay.HubLink

	relayMu sync.Mutex
	relay   string // the relay devices are told (SetRelay)

	conns   chan net.Conn
	kick    chan struct{} // Refresh: re-read the registry now
	httpSrv *http.Server
	once    sync.Once
	done    chan struct{}
	touches sync.WaitGroup // sessions' last_seen writers, waited for by Close
	upd     updates
	watching
}

type httpService struct {
	need   pairing.Perm
	policy Policy
	h      http.Handler
}

type streamService struct {
	need pairing.Perm
	h    func(st *mux.Stream, dev *pairing.PairedDevice)
}

// liveSession is one connected device.
type liveSession struct {
	dev     pairing.PairedDevice
	route   relay.Route
	since   time.Time
	session *mux.Session
	// peer is the device's name on the relay ("" off it); watch is what
	// it asked to be told of (watch.go), under Server.watchMu.
	peer  string
	watch *watchSet
	// away: the device said it went to the background (BundleRequest.Away),
	// on a link the relay does not tell of (LAN, direct); its next bundle
	// says it is back.
	away atomic.Bool
}

// NewServer prepares a Hub server. Add services with Proxy, Handle and
// HandleStream, then feed it connections with ServeLAN / ServeRelay /
// ServeConn.
func NewServer(o ServerOptions) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.HandshakeTimeout <= 0 {
		o.HandshakeTimeout = 15 * time.Second
	}
	if o.WatchEvery <= 0 {
		o.WatchEvery = 30 * time.Second
	}
	s := &Server{opts: o, log: o.Log, relay: o.Relay, http: map[string]httpService{}, streams: map[string]streamService{},
		sessions: map[*liveSession]struct{}{}, conns: make(chan net.Conn, 16), kick: make(chan struct{}, 1), done: make(chan struct{})}
	s.watchKick = make(chan struct{}, 1)
	s.httpSrv = &http.Server{
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 30 * time.Second,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connKey{}, c)
		},
	}
	go s.httpSrv.Serve(streamListener{s})
	s.Handle(ServiceHub, pairing.PermView, HubPolicy, s.hubAPI())
	return s
}

// Close stops serving and ends every session.
func (s *Server) Close() error {
	s.once.Do(func() {
		close(s.done)
		s.httpSrv.Close()
		for _, ls := range s.Sessions() {
			ls.session.Close()
		}
		// a session's last_seen is written as it ends: let it be
		ended := make(chan struct{})
		go func() { s.touches.Wait(); close(ended) }()
		select {
		case <-ended:
		case <-time.After(2 * time.Second):
		}
	})
	return nil
}

// Proxy serves a local HTTP service (agentd, gateway) to devices: each
// request is checked against policy and forwarded to addr with a loopback
// Host and no browser Origin, as the local service expects. Streaming
// responses (SSE event streams) and WebSocket upgrades pass through.
func (s *Server) Proxy(name, addr string, policy Policy) {
	s.ProxyAs(name, addr, pairing.PermView, policy)
}

// ProxyAs is Proxy for devices with at least need.
func (s *Server) ProxyAs(name, addr string, need pairing.Perm, policy Policy) {
	target := &url.URL{Scheme: "http", Host: addr}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.Out.Header.Del("Origin")
			pr.Out.Header.Del("Cookie")
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, name+" unavailable: "+err.Error(), http.StatusBadGateway)
		},
	}
	s.Handle(name, need, policy, rp)
}

// Handle serves an in-process HTTP service to devices with at least need
// (and passing policy, if set).
func (s *Server) Handle(name string, need pairing.Perm, policy Policy, h http.Handler) {
	s.mu.Lock()
	s.http[name] = httpService{need: need, policy: policy, h: h}
	s.mu.Unlock()
}

// HandleStream serves raw byte streams (terminals, file transfer) opened
// with Client.Dial(name) by devices with at least need.
func (s *Server) HandleStream(name string, need pairing.Perm, h func(st *mux.Stream, dev *pairing.PairedDevice)) {
	s.mu.Lock()
	s.streams[name] = streamService{need: need, h: h}
	s.mu.Unlock()
}

// TouchEvery is how often a connected device's last_seen is written. It
// is written when the device connects and when it leaves; while it is
// connected DevicesNow says "now" without the file, so this only bounds
// what a crash of the Hub leaves in it.
var TouchEvery = 30 * time.Minute

// DevicesNow lists the paired devices as they are now: one with a live
// session is Online, seen now, by its live route. This is what decides
// whether a device is online, wherever it is shown.
func (s *Server) DevicesNow() ([]pairing.PairedDevice, error) {
	list, err := s.opts.Registry.Devices()
	if err != nil {
		return nil, err
	}
	live := map[string]relay.Route{}
	s.mu.Lock()
	link := s.link
	s.mu.Unlock()
	for _, si := range s.Sessions() {
		// A quiet session through the relay outlives the phone's link
		// there (it comes back to it): online is what the relay says.
		if si.Route == relay.RouteRelay && link != nil && !link.PeerOnline(pairing.DeviceSubject(si.Device.ID)) {
			continue
		}
		live[si.Device.ID] = si.Route
	}
	now := time.Now().UTC()
	for i := range list {
		if r, ok := live[list[i].ID]; ok && !list[i].Revoked {
			list[i].Online, list[i].LastSeen, list[i].LastRoute = true, now, string(r)
		}
	}
	return list, nil
}

// SessionInfo describes a connected device.
type SessionInfo struct {
	Device  pairing.PairedDevice
	Route   relay.Route
	Since   time.Time
	session *mux.Session
}

// Sessions lists connected devices.
func (s *Server) Sessions() []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SessionInfo, 0, len(s.sessions))
	for ls := range s.sessions {
		out = append(out, SessionInfo{Device: ls.dev, Route: ls.route, Since: ls.since, session: ls.session})
	}
	return out
}

// ServeLAN accepts device connections from a LAN listener until ctx ends.
func (s *Server) ServeLAN(ctx context.Context, ln *relay.LANListener) error {
	go func() { <-ctx.Done(); ln.Close() }()
	for {
		conn, addr, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		route := relay.RouteFor(addr.String())
		go s.ServeConn(ctx, conn, route, "")
	}
}

// ServePool accepts, from the listener the Hub opens while it shares its
// pool on the local network (internal/poollend), the machines paired to
// borrow it (pairing.PermPool) and their pairing, and nobody else; the
// Hub's other routes refuse them. It returns when ctx ends or ln closes.
func (s *Server) ServePool(ctx context.Context, ln *relay.LANListener) error {
	go func() { <-ctx.Done(); ln.Close() }()
	for {
		conn, addr, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		go s.serveConn(ctx, conn, relay.RouteFor(addr.String()), "", true)
	}
}

// DropPool ends the sessions of the machines borrowing the pool (sharing
// turned off).
func (s *Server) DropPool() {
	for _, ls := range s.Sessions() {
		if ls.Device.Perm == pairing.PermPool {
			ls.session.Close()
		}
	}
}

// ServeRelay accepts device sessions arriving through the relay link (the
// caller runs link.Run).
func (s *Server) ServeRelay(ctx context.Context, link *relay.HubLink) error {
	s.mu.Lock()
	s.link = link
	s.mu.Unlock()
	link.OnPeerBack(s.watchPeerBack)
	for {
		pc, err := link.Accept(ctx)
		if err != nil {
			return err
		}
		go s.ServeConn(ctx, pc, relay.RouteRelay, pc.Peer)
	}
}

// ServeConn runs one device connection: handshake, then either pairing or
// a multiplexed session, until it ends. relayPeer is the relay's
// authenticated subject for relay connections ("" otherwise).
func (s *Server) ServeConn(ctx context.Context, conn secure.MsgConn, route relay.Route, relayPeer string) {
	s.serveConn(ctx, conn, route, relayPeer, false)
}

// serveConn is ServeConn; pool says the connection came to the pool's
// listener (ServePool), where only pool machines are let in, and only
// there.
func (s *Server) serveConn(ctx context.Context, conn secure.MsgConn, route relay.Route, relayPeer string, pool bool) {
	var dev *pairing.PairedDevice
	var offer string
	var quiet bool
	hctx, cancel := context.WithTimeout(ctx, s.opts.HandshakeTimeout)
	sess, err := secure.Server(hctx, conn, secure.ServerConfig{
		Static:   secure.Key(s.opts.Hub.Noise),
		Prologue: Prologue(s.opts.Hub.ID()),
		Keys:     s.opts.Hub.Keys(), // for a phone with a short code
		Check: func(h secure.Hello) ([]byte, []byte, error) {
			var hi hello
			_ = json.Unmarshal(h.Payload, &hi)
			switch h.Mode {
			case secure.ModePairing:
				if relayPeer != "" && relayPeer != pairing.PairingSubject(hi.Offer) {
					return nil, nil, errors.New("relay subject does not match the offer")
				}
				if perm, err := s.opts.Registry.OfferPerm(hi.Offer); err == nil && (perm == pairing.PermPool) != pool {
					return nil, nil, errors.New("this offer is for another listener")
				}
				psk, err := s.opts.Registry.OfferSecret(hi.Offer)
				if err != nil {
					return nil, nil, err
				}
				offer = hi.Offer
				return psk, nil, nil
			case secure.ModeIK:
				d, err := s.opts.Registry.Lookup(h.PeerStatic)
				if err != nil {
					return nil, nil, err
				}
				if (d.Perm == pairing.PermPool) != pool {
					return nil, nil, errors.New("not served on this listener")
				}
				if relayPeer != "" && relayPeer != pairing.DeviceSubject(d.ID) {
					return nil, nil, errors.New("relay subject does not match the device")
				}
				dev, quiet = d, hi.Quiet
				return nil, mustJSON(welcome{Device: d.ID, Perm: d.Perm, HubName: s.opts.Hub.Name}), nil
			}
			return nil, nil, errors.New("unknown mode")
		},
	})
	cancel()
	if err != nil {
		s.log.Debug("handshake failed", "route", route, "err", err)
		return
	}
	if offer != "" {
		s.completePairing(ctx, sess, offer, route, pool)
		return
	}
	s.serveSession(ctx, sess, dev, route, quiet, relayPeer)
}

func (s *Server) addrs() []string {
	if s.opts.Addrs == nil {
		return nil
	}
	return s.opts.Addrs()
}

// A machine paired to borrow the pool (pool) is told no addresses and no
// relay: it keeps the sharing listener's address from its code, and the
// relay is never its way.
func (s *Server) completePairing(ctx context.Context, sess *secure.Session, offer string, route relay.Route, pool bool) {
	defer sess.Close()
	type res struct {
		p   []byte
		err error
	}
	ch := make(chan res, 1)
	go func() { p, err := sess.Recv(); ch <- res{p, err} }()
	var r res
	select {
	case r = <-ch:
	case <-time.After(s.opts.HandshakeTimeout):
		return
	case <-ctx.Done():
		return
	}
	if r.err != nil {
		// Wrong PSK: the device never saw the code.
		s.log.Warn("pairing attempt failed", "route", route, "err", r.err)
		return
	}
	var req pairRequest
	if err := json.Unmarshal(r.p, &req); err != nil || req.T != "pair" {
		sess.Send(mustJSON(pairResult{T: "error", Error: "bad pairing request"}))
		return
	}
	d, err := s.opts.Registry.CompletePairing(pairing.PairRequest{OfferID: offer, PublicKey: sess.PeerStatic(), Name: req.Name, Platform: req.Platform})
	if err != nil {
		sess.Send(mustJSON(pairResult{T: "error", Error: err.Error()}))
		return
	}
	s.log.Info("device paired", "id", d.ID, "name", d.Name, "perm", d.Perm, "route", route)
	out := pairResult{T: "paired", Device: d.ID, Perm: d.Perm, HubName: s.opts.Hub.Name, Addrs: s.addrs(), Relay: s.relayURL()}
	if pool {
		out.Addrs, out.Relay = nil, ""
	}
	if s.relayURL() != "" && !pool {
		out.RelayToken = s.opts.Hub.IssueToken(pairing.DeviceSubject(d.ID), pairing.DeviceTokenTTL)
	}
	_ = sess.Send(mustJSON(out))
	// Wait for the device to hang up (or a moment) so the reply is not
	// cut off by our close.
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
	}
}

// sessionTransport adapts a secure.Session to mux.Transport.
type sessionTransport struct{ *secure.Session }

func (s *Server) serveSession(ctx context.Context, sess *secure.Session, dev *pairing.PairedDevice, route relay.Route, quiet bool, relayPeer string) {
	// Through the relay every frame is a billed message: the Hub sends no
	// pings there. A device from before 0.0.22 pings every 15 s, so its
	// session ends as before when those stop; a quiet one is kept a long
	// while (a phone in the background comes back to it).
	ls := &liveSession{dev: *dev, route: route, since: time.Now(), peer: relayPeer}
	var cfg mux.Config
	if route == relay.RouteRelay {
		cfg.Quiet = true
		cfg.Idle = mux.DefaultIdle
		if quiet {
			cfg.Idle = RelayIdle
		}
	}
	ms := mux.New(sessionTransport{sess}, cfg)
	s.mu.Lock()
	ls.session = ms
	s.sessions[ls] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.sessions, ls)
		s.mu.Unlock()
		ms.Close()
	}()
	_ = s.opts.Registry.Touch(dev.ID, string(route))
	s.log.Info("device connected", "id", dev.ID, "name", dev.Name, "route", route)
	if dev.Perm != pairing.PermPool { // a pool machine keeps the sharing listener's address
		if s.relayURL() != "" {
			_ = ms.SendMessage(mustJSON(Message{T: "token", Token: s.opts.Hub.IssueToken(pairing.DeviceSubject(dev.ID), pairing.DeviceTokenTTL)}))
		}
		_ = ms.SendMessage(s.addrsMessage())
	}
	s.touches.Add(1)
	go func() {
		defer s.touches.Done()
		// last_seen stays fresh while the device is connected, and says
		// when it left once it has.
		t := time.NewTicker(TouchEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				ms.Close()
			case <-ms.Done():
				_ = s.opts.Registry.Touch(dev.ID, string(route))
				return
			case <-t.C:
				_ = s.opts.Registry.Touch(dev.ID, string(route))
			}
		}
	}()
	for {
		st, err := ms.Accept()
		if err != nil {
			s.log.Info("device disconnected", "id", dev.ID, "err", err)
			return
		}
		s.dispatch(ls, st)
	}
}

func (s *Server) dispatch(ls *liveSession, st *mux.Stream) {
	name := st.Header.Service
	s.mu.Lock()
	hs, isHTTP := s.http[name]
	ss, isStream := s.streams[name]
	dev := ls.dev // a copy: Watch updates ls.dev's permission under s.mu
	s.mu.Unlock()
	perm := dev.Perm
	switch {
	case isHTTP:
		if !perm.Allows(hs.need) {
			st.Reset("forbidden")
			return
		}
		c := &deviceConn{Stream: st, dev: dev}
		select {
		case s.conns <- c:
		case <-s.done:
			st.Reset("shutting down")
		}
	case isStream:
		if !perm.Allows(ss.need) {
			st.Reset("forbidden")
			return
		}
		go ss.h(st, &dev)
	default:
		st.Reset("unknown service " + name)
	}
}

// deviceConn is a stream tagged with the device that opened it.
type deviceConn struct {
	*mux.Stream
	dev pairing.PairedDevice
	// ms is the session of a conn with no stream (the watcher's reads).
	ms *mux.Session
}

// sess is the device's session.
func (c *deviceConn) sess() *mux.Session {
	if c.Stream == nil {
		return c.ms
	}
	return c.Stream.Session()
}

type connKey struct{}

// streamListener feeds HTTP streams to the shared http.Server.
type streamListener struct{ s *Server }

func (l streamListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.s.conns:
		return c, nil
	case <-l.s.done:
		return nil, net.ErrClosed
	}
}
func (l streamListener) Close() error   { return nil }
func (l streamListener) Addr() net.Addr { return mux.Addr{Service: "remote"} }

// DeviceFrom returns the device making a request served by Handle.
func DeviceFrom(r *http.Request) (*pairing.PairedDevice, bool) {
	c, ok := r.Context().Value(connKey{}).(*deviceConn)
	if !ok {
		return nil, false
	}
	d := c.dev
	return &d, true
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	c, ok := r.Context().Value(connKey{}).(*deviceConn)
	if !ok {
		http.Error(w, "no device", http.StatusInternalServerError)
		return
	}
	s.serveService(c.Header.Service, c, w, r)
}

// serveService serves a device's request of service name (its stream's,
// or one of a bundle's: bundle.go) as the device may.
func (s *Server) serveService(name string, c *deviceConn, w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	svc, ok := s.http[name]
	perm := c.dev.Perm
	// The live permission may have changed since the stream opened.
	for ls := range s.sessions {
		if ls.session == c.sess() {
			perm = ls.dev.Perm
		}
	}
	s.mu.Unlock()
	if !ok {
		http.Error(w, "unknown service", http.StatusNotFound)
		return
	}
	if code, msg := refusal(svc, perm, r); code != "" {
		w.Header().Set(RefusalHeader, code)
		http.Error(w, msg, http.StatusForbidden)
		return
	}
	r.Header.Set("X-Paddock-Device", c.dev.ID)
	r.Header.Set("X-Paddock-Device-Name", url.QueryEscape(c.dev.Name))
	serveGzip(svc.h, w, r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !(name == ServiceHub && r.URL.Path == "/v1/bundle") {
		s.watchWrote() // something may have changed: every watched read is checked (watch.go)
	}
}

// RefusalHeader carries why the Hub refused a device's request, as a
// code: RefusedHubOnly, or "needs_" and the permission it needs
// ("needs_full"). The body says the same in words. A Hub from before it
// answers 403 with "forbidden: device permission is …" and no header.
const RefusalHeader = "X-Paddock-Refusal"

// RefusedHubOnly: no device may do this, only the Hub itself (model
// requests, the Hub's own tunnels).
const RefusedHubOnly = "hub_only"

// refusal is why a device with perm may not make r: a code (RefusalHeader)
// and a sentence for people and API users; "" when it may.
func refusal(svc httpService, perm pairing.Perm, r *http.Request) (code, msg string) {
	allows := func(p pairing.Perm) bool { return p.Allows(svc.need) && (svc.policy == nil || svc.policy(p, r)) }
	if allows(perm) {
		return "", ""
	}
	for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove, pairing.PermFull} {
		if allows(p) {
			return "needs_" + string(p), fmt.Sprintf("refused: %s %s needs %s permission on this Hub, and this device has %s",
				r.Method, r.URL.Path, p, permName(perm))
		}
	}
	return RefusedHubOnly, fmt.Sprintf("refused: only the Hub itself may %s %s; model requests and stored keys never leave it, whatever a device's permission",
		r.Method, r.URL.Path)
}

func permName(p pairing.Perm) string {
	if p == "" {
		return "none"
	}
	return string(p)
}

// hubAPI is the Hub's own API (service "hub"):
//
//	GET  /v1/whoami        this device's record, and the Hub's (HubSelf)
//	PUT  /v1/push          register this device's push target (PushTarget JSON); DELETE clears it
//	GET  /v1/devices       all paired devices (full permission)
//	GET  /v1/sessions      connected devices (full permission)
//	POST /v1/offers        a pairing offer for another device (OfferRequest; full)
//	PUT  /v1/devices/{id}/perm    another device's permission (PermRequest; full)
//	POST /v1/devices/{id}/revoke  revoke another device (full)
//	GET|POST /v1/update, GET /v1/update/status  the Hub updating itself (full; update.go)
//	POST /v1/bundle        several reads of the Hub's services in one round trip (bundle.go)
//
// A Hub from before the last three answers them 404 (ErrHubTooOld).
func (s *Server) hubAPI() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/bundle", s.serveBundle)
	m.HandleFunc("GET /v1/whoami", func(w http.ResponseWriter, r *http.Request) {
		d, _ := DeviceFrom(r)
		s.mu.Lock()
		link := s.link
		s.mu.Unlock()
		writeJSON(w, Whoami{Device: d, Hub: WhoamiHub{ID: s.opts.Hub.ID(), Name: s.opts.Hub.Name, HubSelf: s.opts.Self,
			RelayLimit: link != nil && link.LimitReached()}})
	})
	m.HandleFunc("PUT /v1/push", func(w http.ResponseWriter, r *http.Request) {
		d, _ := DeviceFrom(r)
		var t pairing.PushTarget
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&t); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if (t.Platform != "apns" && t.Platform != "fcm") || t.Token == "" || len(t.Token) > 512 {
			http.Error(w, "platform must be apns or fcm, with a token", http.StatusBadRequest)
			return
		}
		if t.PreviewKey != "" && !validPreviewKey(t.PreviewKey) {
			http.Error(w, "invalid push preview key", http.StatusBadRequest)
			return
		}
		if t.Language != "zh" {
			t.Language = ""
		}
		if err := s.opts.Registry.SetPush(d.ID, &t); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	m.HandleFunc("DELETE /v1/push", func(w http.ResponseWriter, r *http.Request) {
		d, _ := DeviceFrom(r)
		_ = s.opts.Registry.SetPush(d.ID, nil)
		writeJSON(w, map[string]bool{"ok": true})
	})
	full := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if d, _ := DeviceFrom(r); d == nil || !d.Perm.Allows(pairing.PermFull) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			h(w, r)
		}
	}
	m.HandleFunc("GET /v1/devices", full(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.DevicesNow()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// machines borrowing the pool are listed in Settings › Privacy
		list = slices.DeleteFunc(list, func(d pairing.PairedDevice) bool { return d.Perm == pairing.PermPool })
		list = pairing.Listed(list)
		for i := range list {
			if list[i].Push != nil {
				list[i].Push = &pairing.PushTarget{Platform: list[i].Push.Platform}
			}
		}
		writeJSON(w, list)
	}))
	m.HandleFunc("POST /v1/offers", full(func(w http.ResponseWriter, r *http.Request) {
		d, _ := DeviceFrom(r)
		var req OfferRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p := req.Perm
		if p == "" {
			p = pairing.PermApprove
		}
		if !p.Valid() {
			http.Error(w, fmt.Sprintf("unknown permission %q", req.Perm), http.StatusBadRequest)
			return
		}
		if !s.livePerm(d).Allows(p) {
			http.Error(w, "forbidden: a device cannot give more than its own permission", http.StatusForbidden)
			return
		}
		// The routes are this Hub's own, as `paddock pair` and the Hub's
		// desktop put in theirs; so is the TTL.
		off, err := s.opts.Registry.CreateOffer(s.opts.Hub, pairing.OfferOptions{TTL: OfferTTL, Perm: p,
			Name: trimName(req.Name, 64), Addrs: s.addrs(), Relay: s.relayURL(), By: d.ID})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.log.Info("pairing offer made for a device", "by", d.ID, "name", d.Name, "perm", p)
		s.Refresh() // open its relay rendezvous now
		writeJSON(w, OfferReply{URL: off.URL(), Short: off.ShortURL(relay.DefaultURL), ID: off.ID, Expires: off.Expires, Perm: p, Relay: off.Relay, HubName: off.HubName})
	}))
	// Another device's permission or revocation. A device may not change
	// or revoke itself this way (it forgets the Hub instead), so the
	// device acting keeps its full permission: the Hub is never left
	// without the device managing it from here (and the Hub's own machine
	// manages every device anyway). It cannot give more than it has.
	other := func(w http.ResponseWriter, r *http.Request) (*pairing.PairedDevice, *pairing.PairedDevice, bool) {
		d, _ := DeviceFrom(r)
		t, err := s.opts.Registry.Device(r.PathValue("id"))
		if err != nil {
			http.Error(w, "no such device", http.StatusNotFound)
			return nil, nil, false
		}
		if t.ID == d.ID {
			http.Error(w, "forbidden: a device cannot change or revoke itself; forget the Hub on it instead", http.StatusForbidden)
			return nil, nil, false
		}
		return d, t, true
	}
	m.HandleFunc("PUT /v1/devices/{id}/perm", full(func(w http.ResponseWriter, r *http.Request) {
		d, t, ok := other(w, r)
		if !ok {
			return
		}
		var req PermRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || !req.Perm.Valid() {
			http.Error(w, "perm must be view, approve or full", http.StatusBadRequest)
			return
		}
		if !s.livePerm(d).Allows(req.Perm) {
			http.Error(w, "forbidden: a device cannot give more than its own permission", http.StatusForbidden)
			return
		}
		if err := s.opts.Registry.SetPerm(t.ID, req.Perm); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.log.Info("device permission changed by a device", "by", d.ID, "device", t.ID, "perm", req.Perm)
		s.Refresh()
		writeJSON(w, map[string]bool{"ok": true})
	}))
	m.HandleFunc("POST /v1/devices/{id}/revoke", full(func(w http.ResponseWriter, r *http.Request) {
		d, t, ok := other(w, r)
		if !ok {
			return
		}
		if err := s.opts.Registry.Revoke(t.ID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.log.Info("device revoked by a device", "by", d.ID, "device", t.ID)
		s.Refresh()
		writeJSON(w, map[string]bool{"ok": true})
	}))
	s.updateAPI(m, full)
	m.HandleFunc("GET /v1/sessions", full(func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			Device string    `json:"device"`
			Name   string    `json:"name"`
			Route  string    `json:"route"`
			Since  time.Time `json:"since"`
		}
		var out []row
		for _, si := range s.Sessions() {
			out = append(out, row{si.Device.ID, si.Device.Name, string(si.Route), si.Since})
		}
		writeJSON(w, out)
	}))
	return m
}

// OfferTTL is how long a pairing offer made for a device stays good: as
// long as one made on the Hub's machine (`paddock pair`, the desktop).
const OfferTTL = 10 * time.Minute

// OfferRequest asks the Hub for a pairing offer (POST hub /v1/offers).
type OfferRequest struct {
	Perm pairing.Perm `json:"perm"`           // at most the asking device's own
	Name string       `json:"name,omitempty"` // suggested device name
}

// OfferReply is the offer made: its link (the QR code's text), what it
// gives and whether it carries a relay.
type OfferReply struct {
	URL string `json:"url"`
	// Short is the same offer as a short code (pairing.ShortVersion);
	// a Hub before 0.0.8 sends none.
	Short   string       `json:"short,omitempty"`
	ID      string       `json:"id"`
	Expires int64        `json:"expires"`
	Perm    pairing.Perm `json:"perm"`
	Relay   string       `json:"relay,omitempty"`
	HubName string       `json:"hub_name,omitempty"`
}

// PermRequest sets a device's permission (PUT hub /v1/devices/{id}/perm).
type PermRequest struct {
	Perm pairing.Perm `json:"perm"`
}

// livePerm is d's permission now (the registry's), not as its session
// started: a device demoted meanwhile gives no more than it has.
func (s *Server) livePerm(d *pairing.PairedDevice) pairing.Perm {
	if cur, err := s.opts.Registry.Device(d.ID); err == nil && !cur.Revoked {
		return cur.Perm
	}
	return ""
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// watchRetry is how soon Watch looks again while the relay has yet to
// hear something (a revocation, an open offer): it may be offline.
var watchRetry = 2 * time.Second

// Watch re-reads the registry until ctx ends: sessions of revoked or
// removed devices are closed (and the relay told to refuse them),
// permission changes take effect on open sessions, and open pairing
// offers, wherever they were made (`paddock pair`, the desktop), get their
// short code's rendezvous at the relay. It looks after every write of the
// registry in this process (pairing.Registry.Changes) and on Refresh, and
// else every WatchEvery; while the relay has yet to hear something, every
// watchRetry.
func (s *Server) Watch(ctx context.Context) {
	t := time.NewTimer(s.opts.WatchEvery)
	defer t.Stop()
	written, stop := s.opts.Registry.Changes().Subscribe()
	defer stop()
	told := map[string]bool{}
	offered := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		case <-written:
		}
		if s.registryLook(ctx, told, offered) {
			t.Reset(watchRetry)
		} else {
			t.Reset(s.opts.WatchEvery)
		}
	}
}

// registryLook is one look of Watch; it reports whether the relay has yet
// to hear something.
func (s *Server) registryLook(ctx context.Context, told, offered map[string]bool) (pending bool) {
	list, err := s.opts.Registry.Devices()
	if err != nil {
		return false
	}
	byID := map[string]pairing.PairedDevice{}
	for _, d := range list {
		byID[d.ID] = d
	}
	var kill []*mux.Session
	s.mu.Lock()
	link := s.link
	for ls := range s.sessions {
		d, ok := byID[ls.dev.ID]
		if !ok || d.Revoked {
			kill = append(kill, ls.session)
			continue
		}
		ls.dev.Perm = d.Perm
	}
	s.mu.Unlock()
	for _, ms := range kill {
		ms.Close()
	}
	if link == nil {
		return false
	}
	for _, d := range list {
		if d.Revoked && !told[d.ID] {
			if link.Online() {
				rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				if link.Revoke(rctx, pairing.DeviceSubject(d.ID), time.Now().Add(pairing.DeviceTokenTTL)) == nil {
					told[d.ID] = true
				}
				cancel()
			}
			pending = pending || !told[d.ID]
		}
	}
	if link.Online() {
		s.openRendezvous(ctx, link, offered)
	}
	if offers, err := s.opts.Registry.OpenOffers(); err == nil {
		for _, o := range offers {
			pending = pending || !offered[o.ID]
		}
	}
	return pending
}

// openRendezvous tells the relay about open offers it has not heard of
// (offered), so a phone with the short code can reach the Hub through it.
// A relay that has no rendezvous (an older one) is asked once per offer:
// the short code then works on the LAN only, the long one everywhere.
func (s *Server) openRendezvous(ctx context.Context, link *relay.HubLink, offered map[string]bool) {
	offers, err := s.opts.Registry.OpenOffers()
	if err != nil {
		return
	}
	for _, o := range offers {
		if offered[o.ID] {
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := link.Offer(rctx, o.ID, o.Expires)
		cancel()
		switch {
		case err == nil:
			offered[o.ID] = true
		case errors.Is(err, relay.ErrNoRendezvous):
			offered[o.ID] = true
			s.log.Warn("the relay has no rendezvous for short pairing codes; the long code works through it", "err", err)
		default:
			s.log.Debug("relay rendezvous", "err", err) // tried again next time
		}
	}
}

// Refresh makes Watch re-read the registry now rather than at its next
// tick, after a revoke or permission change made in this process.
func (s *Server) Refresh() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Notification is a summary sent to devices: in-app to connected ones,
// and as a push (through the relay) to those with a push target.
type Notification struct {
	Preview  *PushPreview
	Title    string
	Body     string // a summary only, e.g. "3 approvals waiting"
	BodyZh   string // Body in Chinese, for devices set to Chinese ("" is Body)
	Badge    int
	Collapse string       // push collapse key, e.g. "approvals"
	Need     pairing.Perm // only devices with at least this permission
	// Kind is what it is about: approvals, done, errors, quota or
	// mentions. Devices use it to open the right tab when it is tapped.
	Kind string
	// KeepBadge leaves the app icon's badge as it is (it counts approvals,
	// which only an approvals push may change).
	KeepBadge bool
}

// Notify delivers n. It returns how many devices were reached.
func (s *Server) Notify(ctx context.Context, n Notification) (int, error) {
	if n.Need == "" {
		n.Need = pairing.PermView
	}
	reached := 0
	connected := map[string]bool{}
	for _, si := range s.Sessions() {
		if si.Device.Perm.Allows(n.Need) {
			body := n.Body
			if n.BodyZh != "" && si.Device.Push != nil && si.Device.Push.Language == "zh" {
				body = n.BodyZh
			}
			if watching, here := s.watches(si.session); watching {
				// It hears of the change itself (watch.go), and shows its
				// own notices from it: the message would only cost one.
				// One that let its relay link go (a phone in the
				// background) is pushed to instead.
				if here {
					connected[si.Device.ID] = true
					reached++
				}
				continue
			}
			if si.session.SendMessage(mustJSON(Message{T: "notify", Title: n.Title, Body: body, Badge: n.Badge, Kind: n.Kind})) == nil {
				connected[si.Device.ID] = true
				reached++
			}
		}
	}
	s.mu.Lock()
	link := s.link
	s.mu.Unlock()
	if link == nil {
		return reached, nil
	}
	list, err := s.opts.Registry.Devices()
	if err != nil {
		return reached, err
	}
	var to []relay.PushTarget
	var ids []string
	for _, d := range list {
		if d.Revoked || d.Push == nil || !d.Perm.Allows(n.Need) {
			continue
		}
		preview := sealPreview(s.opts.Hub.ID(), d.Push, n.Preview)
		// A mobile socket can stay open after the OS backgrounds the app.
		// Rich pushes still reach the notification center during that interval.
		if connected[d.ID] && preview == "" {
			continue
		}
		to = append(to, relay.PushTarget{Platform: d.Push.Platform, Token: d.Push.Token, Topic: d.Push.Topic, Sandbox: d.Push.Sandbox, Preview: preview, Language: d.Push.Language})
		ids = append(ids, d.ID)
	}
	if len(to) == 0 {
		return reached, nil
	}
	p := relay.Push{To: to, Title: n.Title, Body: n.Body, Collapse: n.Collapse, Kind: n.Kind}
	if !n.KeepBadge {
		badge := n.Badge
		p.Badge = &badge
	}
	res, err := link.Push(ctx, p)
	for i, r := range res {
		if i < len(ids) {
			if r.OK {
				if !connected[ids[i]] {
					reached++
				}
			} else if r.Unregistered {
				_ = s.opts.Registry.SetPush(ids[i], nil)
			}
		}
	}
	return reached, err
}

// trimName shortens a display string.
func trimName(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}
