package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mux"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/secure"
)

// Client reaches a Hub's services. Use Connect for a paired Hub (any
// route) or Local on the Hub machine itself; either way the app calls the
// same methods.
type Client struct {
	dial func(ctx context.Context, svc string) (net.Conn, error)
	http *http.Client

	local      bool
	agentdAddr string   // local only: the Hub's agentd, for tunnels to its nodes
	fw         forwards // forwarded ports (forward.go)

	// remote only
	opts ClientOptions
	// mu guards the fields below; it is never held while the Hub is
	// reached, so that Route and Perm answer at once while the Hub does
	// not (an app's pages ask them as they draw).
	mu     sync.Mutex
	sess   *mux.Session
	route  relay.Route
	via    string // the relay the session goes through, on the relay
	perm   pairing.Perm
	closed bool
	// dialing lets one (re)connection try at a time; failed is when the
	// last one failed, and why, for the calls that waited for it.
	dialing  sync.Mutex
	failedAt time.Time
	failErr  error
	saves    sync.WaitGroup
	saveMu   sync.Mutex
	toSave   []func(h *pairing.HubRecord) // waiting to be saved, the first being saved
	// probing: probe is running; reprobe wakes it.
	probing bool
	reprobe chan struct{}
	// relayConns are the relay links of the sessions on the relay (Away);
	// park is the pending Park, away whether the app is away.
	relayConns sync.Map // *mux.Session → *relay.DeviceConn
	park       *time.Timer
	away       bool
}

// ConnectTimeout bounds one try to reach the Hub (every route, each
// handshake), whatever the caller's context allows.
const ConnectTimeout = 30 * time.Second

// ClientOptions configure a remote client.
type ClientOptions struct {
	Device *pairing.Device
	Hub    pairing.HubRecord
	// Store, if set, receives refreshed relay tokens and addresses.
	Store *pairing.Hubs
	// Only restricts routes (e.g. relay.RouteRelay to test the relay).
	Only []relay.Route
	// OnMessage receives Hub messages (notifications); must not block.
	OnMessage func(Message)
	// HandshakeTimeout bounds each attempt; default 10s.
	HandshakeTimeout time.Duration
}

// Connect connects to a paired Hub: LAN (mDNS) first, then its known
// addresses, then the relay. Later calls reconnect on their own if the
// session drops.
func Connect(ctx context.Context, o ClientOptions) (*Client, error) {
	if o.Device == nil {
		return nil, errors.New("remote: no device identity")
	}
	if o.HandshakeTimeout <= 0 {
		o.HandshakeTimeout = 10 * time.Second
	}
	c := &Client{opts: o, reprobe: make(chan struct{}, 1)}
	c.dial = c.dialRemote
	c.http = newHTTPClient(c.dial)
	// compressed on every route (compress.go): a remote client is never this machine
	c.http.Transport = gzipTransport{next: c.http.Transport, compress: func() bool { return true }}
	if _, err := c.session(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

// LocalOptions are the service addresses on the Hub machine.
type LocalOptions struct {
	Agentd  string // default agentd.DefaultListen
	Gateway string // default 127.0.0.1:3535
}

// Local is a client on the Hub machine: services are dialled directly on
// loopback, with no encryption layer or permission checks (the local user
// owns the Hub).
func Local(o LocalOptions) *Client {
	if o.Agentd == "" {
		o.Agentd = agentd.DefaultListen
	}
	if o.Gateway == "" {
		o.Gateway = "127.0.0.1:3535"
	}
	addrs := map[string]string{ServiceAgentd: o.Agentd, ServiceGateway: o.Gateway}
	c := &Client{local: true, agentdAddr: o.Agentd, route: "local", perm: pairing.PermFull}
	c.dial = func(ctx context.Context, svc string) (net.Conn, error) {
		a, ok := addrs[svc]
		if !ok {
			return nil, fmt.Errorf("remote: service %q is not available locally", svc)
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp", a)
	}
	c.http = newHTTPClient(c.dial)
	// Local services only answer requests addressed to loopback.
	c.http.Transport = hostRewriter{next: c.http.Transport, addrs: addrs}
	return c
}

type hostRewriter struct {
	next  http.RoundTripper
	addrs map[string]string
}

func (h hostRewriter) RoundTrip(r *http.Request) (*http.Response, error) {
	if a, ok := h.addrs[r.URL.Hostname()]; ok {
		r = r.Clone(r.Context())
		r.Host = a
	}
	return h.next.RoundTrip(r)
}

func (h hostRewriter) CloseIdleConnections() {
	if ci, ok := h.next.(interface{ CloseIdleConnections() }); ok {
		ci.CloseIdleConnections()
	}
}

func newHTTPClient(dial func(ctx context.Context, svc string) (net.Conn, error)) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				host = addr
			}
			return dial(ctx, host)
		},
		// An idle request stream costs nothing, and closing one is a
		// relayed message each way: keep enough for a whole workspace
		// read, as long as the session lasts (its streams end with it).
		MaxIdleConnsPerHost: 16,
		DisableCompression:  true,
	}}
}

// ParkAfter is how long after the app left the front its relay link is
// let go (Away).
var ParkAfter = 30 * time.Second

// Away says the app left the front (away) or came back. ParkAfter after
// it left, the link to the relay is let go (relay.DeviceConn.Park): the
// relay tells the Hub, which then tells this device nothing (watch.go),
// so nothing crosses the relay while the app is away, pushes aside. Back
// in front the link is made again and the session goes on where it was.
// Saying so costs no relay message. Off the relay (LAN, direct) nothing
// tells the Hub, so the device says it (BundleRequest.Away): the Hub then
// tells it nothing and pushes to it instead; its next bundle says it is
// back.
func (c *Client) Away(away bool) {
	c.mu.Lock()
	if c.away == away {
		c.mu.Unlock()
		return
	}
	c.away = away
	ms := c.sess
	if c.park != nil {
		c.park.Stop()
		c.park = nil
	}
	tell := away && ms != nil && !c.local && c.route != relay.RouteRelay
	if away && ms != nil {
		c.park = time.AfterFunc(ParkAfter, func() {
			if dc, ok := c.relayConns.Load(ms); ok {
				dc.(*relay.DeviceConn).Park()
			}
		})
	}
	c.mu.Unlock()
	if tell {
		go c.tellAway(ms)
	}
	if away {
		return
	}
	c.relayConns.Range(func(_, v any) bool {
		v.(*relay.DeviceConn).Unpark()
		return true
	})
}

// tellAway tells the Hub over ms that the app left the front (Away), if
// ms is still the session: it makes no new one for it.
func (c *Client) tellAway(ms *mux.Session) {
	if c.live() != ms {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+ServiceHub+"/v1/bundle", strings.NewReader(`{"get":[],"away":true}`))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := c.http.Do(req); err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// live is the session while it is up.
func (c *Client) live() *mux.Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess != nil {
		select {
		case <-c.sess.Done():
			c.sess = nil
		default:
			// A quiet relay session this device sent nothing on for a long
			// while (a phone back from the background): the Hub may have
			// ended it (RelayIdle), so a new one is made rather than a
			// request lost on it.
			if c.route == relay.RouteRelay && c.sess.SinceSent() > relayStale {
				old := c.sess
				c.sess = nil
				go func() {
					old.Close()
					c.http.CloseIdleConnections() // its streams, closed with it: not reused
				}()
			}
		}
	}
	return c.sess
}

func (c *Client) session(ctx context.Context) (*mux.Session, error) {
	if ms := c.live(); ms != nil {
		return ms, nil
	}
	asked := time.Now()
	c.dialing.Lock()
	defer c.dialing.Unlock()
	if ms := c.live(); ms != nil {
		return ms, nil // another call connected while this one waited
	}
	if c.failedAt.After(asked) {
		return nil, c.failErr // another call tried while this one waited
	}
	hub, closed := c.hubNow()
	if closed {
		return nil, errClosed
	}
	ctx, cancel := context.WithTimeout(ctx, ConnectTimeout)
	defer cancel()
	ms, route, perm, err := c.handshake(ctx, hub, c.opts.Only)
	if err != nil {
		err = unreachable(hub.Name, hub.Relay, err)
		c.failedAt, c.failErr = time.Now(), err
		return nil, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		ms.Close()
		return nil, errClosed
	}
	c.sess, c.route, c.perm, c.via = ms, route, perm, viaOf(route, hub)
	c.mu.Unlock()
	if route == relay.RouteRelay {
		c.startProbe()
	}
	return ms, nil
}

// handshake reaches the Hub by the routes allowed and opens a session.
func (c *Client) handshake(ctx context.Context, hub pairing.HubRecord, only []relay.Route) (*mux.Session, relay.Route, pairing.Perm, error) {
	var ms *mux.Session
	var w welcome
	// Reconnecting after the relay was the way (a phone back from the
	// background, away from home): it is dialled alongside the direct
	// routes, not after they all failed; a direct one that answers is
	// still taken.
	c.mu.Lock()
	wasRelay := c.route == relay.RouteRelay
	c.mu.Unlock()
	route, err := relay.Connect(ctx, relay.Target{
		HubID: hub.ID, Addrs: hub.Addrs, Relay: hub.Relay, Only: only, RaceRelay: wasRelay,
		Token: func() string { c.mu.Lock(); defer c.mu.Unlock(); return c.opts.Hub.RelayToken },
	}, func(ctx context.Context, conn secure.MsgConn, route relay.Route) error {
		hctx, cancel := context.WithTimeout(ctx, c.opts.HandshakeTimeout)
		defer cancel()
		s, err := secure.Client(hctx, conn, secure.ClientConfig{
			Static: secure.Key(c.opts.Device.Noise), PeerStatic: hub.KeyBytes(),
			Prologue: Prologue(hub.ID), Payload: mustJSON(hello{V: 1, Quiet: true}),
		})
		if err != nil {
			return err
		}
		if err := json.Unmarshal(s.Reply(), &w); err != nil {
			s.Close()
			return fmt.Errorf("bad welcome: %w", err)
		}
		// Through the relay every frame is a billed message: no keepalive
		// pings (a Hub from before 0.0.22 still sends its own, which are
		// answered). A session that went quiet too long is replaced when
		// next used (live).
		cfg := mux.Config{Client: true, OnMessage: c.onMessage}
		if route == relay.RouteRelay {
			cfg.Quiet = true
		}
		ms = mux.New(sessionTransport{s}, cfg)
		if dc, ok := conn.(*relay.DeviceConn); ok {
			c.relayConns.Store(ms, dc)
			go func(ms *mux.Session) { <-ms.Done(); c.relayConns.Delete(ms) }(ms)
		}
		return nil
	})
	if err != nil {
		return nil, "", "", err
	}
	return ms, route, w.Perm, nil
}

// Every message through the relay is a billed request of its Durable
// Object (shared by every Paddock user), so a device on the relay keeps
// looking for a direct route to its Hub (the LAN, a private network) and
// moves to it as soon as there is one: every probeMin at first, backing
// off to probeMax while there is none.
var (
	probeMin = 30 * time.Second
	probeMax = 5 * time.Minute
	// probeDrain is how long the relay session is kept for what is under
	// way on it once a direct one replaced it (streams then reconnect).
	probeDrain = 10 * time.Second
)

// directRoutes are the routes a probe tries: all but the relay, within
// what the client was restricted to.
func (c *Client) directRoutes() []relay.Route {
	all := []relay.Route{relay.RouteLAN, relay.RoutePrivate, relay.RouteDirect}
	if len(c.opts.Only) == 0 {
		return all
	}
	var out []relay.Route
	for _, r := range c.opts.Only {
		if r != relay.RouteRelay {
			out = append(out, r)
		}
	}
	return out
}

// startProbe runs probe once per client.
func (c *Client) startProbe() {
	if c.local || len(c.directRoutes()) == 0 {
		return
	}
	c.mu.Lock()
	running := c.probing
	c.probing = true
	c.mu.Unlock()
	if !running {
		go c.probe()
	}
}

// probe tries the direct routes while the session goes through the relay.
func (c *Client) probe() {
	defer func() { c.mu.Lock(); c.probing = false; c.mu.Unlock() }()
	wait := probeMin
	for {
		select {
		case <-time.After(wait):
		case <-c.reprobe:
			wait = probeMin
		}
		c.mu.Lock()
		closed, sess, route := c.closed, c.sess, c.route
		c.mu.Unlock()
		if closed {
			return
		}
		if sess == nil || route != relay.RouteRelay {
			if sess != nil {
				return // direct already
			}
			continue // reconnecting: session() starts us again on the relay
		}
		if c.tryDirect() {
			return
		}
		wait = min(wait*2, probeMax)
	}
}

// Reprobe asks a client on the relay to look for a direct route now (the
// network changed, the Hub sent new addresses).
func (c *Client) Reprobe() {
	select {
	case c.reprobe <- struct{}{}:
	default:
	}
}

// hubNow is the Hub as last told (the store's record, once what the Hub
// sent is saved), and whether the client is closed.
func (c *Client) hubNow() (pairing.HubRecord, bool) {
	c.saves.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.opts.Store != nil {
		if h, err := c.opts.Store.Get(c.opts.Hub.ID); err == nil {
			c.opts.Hub = *h
		}
	}
	return c.opts.Hub, c.closed
}

// viaOf is the relay a session by route goes through.
func viaOf(route relay.Route, hub pairing.HubRecord) string {
	if route == relay.RouteRelay {
		return hub.Relay
	}
	return ""
}

// tryDirect connects by a direct route and, if it can, makes that the
// session; the relay session ends once what is under way on it is done.
func (c *Client) tryDirect() bool { return c.switchTo(c.directRoutes()) }

// switchTo connects by the routes given and, if it can, makes that the
// session; the one before ends once what is under way on it is done.
func (c *Client) switchTo(routes []relay.Route) bool {
	if !c.dialing.TryLock() {
		return false // a reconnection is under way
	}
	defer c.dialing.Unlock()
	hub, closed := c.hubNow()
	if closed {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ms, route, perm, err := c.handshake(ctx, hub, routes)
	if err != nil {
		return false
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		ms.Close()
		return true
	}
	old := c.sess
	c.sess, c.route, c.perm, c.via = ms, route, perm, viaOf(route, hub)
	c.mu.Unlock()
	if old != nil {
		// kept-alive requests are streams on the old session: let them go,
		// so new requests take the new one and the old one can drain
		c.http.CloseIdleConnections()
		go drain(old, probeDrain)
	}
	return true
}

// moveRelay moves a session on a relay the Hub left: to a direct route,
// or the Hub's relay now. Should that fail, the session goes on where it
// is while it lasts, and reconnecting dials the new relay.
func (c *Client) moveRelay() {
	for i := 0; i < 3; i++ {
		if c.switchTo(c.opts.Only) {
			return
		}
		select {
		case <-time.After(time.Duration(i+1) * time.Second):
		case <-c.closedCh():
			return
		}
	}
}

// closedCh is closed once the session is gone; nil when there is none.
func (c *Client) closedCh() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess == nil {
		return nil
	}
	return c.sess.Done()
}

// Via is the relay the session goes through ("" when not on the relay).
func (c *Client) Via() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.via
}

// drain closes a session once it has no streams, or after d.
func drain(ms *mux.Session, d time.Duration) {
	end := time.Now().Add(d)
	for ms.NumStreams() > 0 && time.Now().Before(end) {
		select {
		case <-ms.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	ms.Close()
}

var errClosed = errors.New("remote: the connection to the Hub was closed")

func (c *Client) onMessage(p []byte) {
	var m Message
	if json.Unmarshal(p, &m) != nil {
		return
	}
	switch m.T {
	case "token":
		c.save(func(h *pairing.HubRecord) { h.RelayToken = m.Token })
	case "addrs":
		to := m.Relay
		if to == RelayOff {
			to = ""
		}
		c.save(func(h *pairing.HubRecord) {
			if len(m.Addrs) > 0 {
				h.Addrs = m.Addrs
			}
			if m.Relay != "" {
				h.Relay = to
			}
		})
		c.mu.Lock()
		onRelay, via := c.route == relay.RouteRelay && c.sess != nil, c.via
		c.mu.Unlock()
		switch {
		case onRelay && m.Relay != "" && to != via:
			// the Hub moved to another relay (or left it): this session
			// moves too, before the old relay is let go
			go c.moveRelay()
		case onRelay && len(m.Addrs) > 0:
			c.Reprobe()
		}
	}
	if c.opts.OnMessage != nil {
		c.opts.OnMessage(m)
	}
}

// save has fn applied to the Hub's record, off the connection's reader, in
// the order the Hub's messages came: of two on its relay, the later one
// stands. (A goroutine each, the older was at times written last, and the
// device went on remembering a relay the Hub had left.)
func (c *Client) save(fn func(h *pairing.HubRecord)) {
	c.saves.Add(1)
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.toSave = append(c.toSave, fn)
	if len(c.toSave) > 1 {
		return // the one saving takes it next
	}
	go func() {
		for {
			c.saveMu.Lock()
			fn := c.toSave[0]
			c.saveMu.Unlock()
			c.saveHub(fn)
			c.saveMu.Lock()
			c.toSave = c.toSave[1:]
			more := len(c.toSave) > 0
			c.saveMu.Unlock()
			if !more {
				return
			}
		}
	}()
}

func (c *Client) saveHub(fn func(h *pairing.HubRecord)) {
	defer c.saves.Done()
	c.mu.Lock()
	fn(&c.opts.Hub)
	id := c.opts.Hub.ID // session() replaces opts.Hub under mu
	c.mu.Unlock()
	if c.opts.Store != nil {
		_ = c.opts.Store.Update(id, fn)
	}
}

func (c *Client) dialRemote(ctx context.Context, svc string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		ms, err := c.session(ctx)
		if err != nil {
			return nil, err
		}
		st, err := ms.Open(ctx, svc, nil)
		if err == nil {
			return st, nil
		}
		if attempt > 0 {
			return nil, err
		}
	}
}

// Dial opens a raw stream to a Hub service (see Server.HandleStream), or
// on a Local client a TCP connection to it.
func (c *Client) Dial(ctx context.Context, svc string) (net.Conn, error) { return c.dial(ctx, svc) }

// HTTPClient makes HTTP requests to Hub services by name:
// http://agentd/v1/sessions, http://gateway/paddock/status,
// http://hub/v1/whoami. Server-sent event streams work as usual.
func (c *Client) HTTPClient() *http.Client { return c.http }

// Agentd is an agentd API client that goes through this connection.
func (c *Client) Agentd() *agentd.Remote {
	return &agentd.Remote{Base: "http://" + ServiceAgentd, HTTP: c.http}
}

// Route is how the Hub is reached now ("local", "lan", "private",
// "direct", "relay"), or "" while disconnected.
func (c *Client) Route() relay.Route {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.local {
		return c.route
	}
	if c.sess == nil {
		return ""
	}
	select {
	case <-c.sess.Done():
		return ""
	default:
	}
	return c.route
}

// Perm is this device's permission on the Hub.
func (c *Client) Perm() pairing.Perm {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.perm
}

// Ping measures the round trip to the Hub.
func (c *Client) Ping(ctx context.Context) (time.Duration, error) {
	if c.local {
		return 0, nil
	}
	ms, err := c.session(ctx)
	if err != nil {
		return 0, err
	}
	return ms.Ping(ctx)
}

// Get fetches a Hub URL (e.g. "http://agentd/v1/sessions") and decodes JSON.
func (c *Client) Get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

// Send makes a request with a JSON body and decodes a JSON answer.
func (c *Client) Send(ctx context.Context, method, url string, body, out any) error {
	var rd io.Reader
	if body != nil {
		rd = strings.NewReader(string(mustJSON(body)))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

// StatusError is a non-2xx answer.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("remote: %d %s", e.Code, strings.TrimSpace(e.Body))
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &StatusError{Code: resp.StatusCode, Body: string(b)}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// RegisterPush tells the Hub where to send this device's notifications.
func (c *Client) RegisterPush(ctx context.Context, t pairing.PushTarget) error {
	return c.Send(ctx, http.MethodPut, "http://hub/v1/push", t, nil)
}

// ErrHubTooOld: the Hub does not know a request of its device API (it
// answered 404 or 405 from its router): its Paddock predates it.
var ErrHubTooOld = errors.New("this Hub's Paddock is too old to pair from here; pair on the Hub itself or update it")

// manage makes a request of the Hub's device API, which a Hub too old
// for it answers from its router: ErrHubTooOld.
func (c *Client) manage(ctx context.Context, method, url string, body, out any) error {
	err := c.Send(ctx, method, url, body, out)
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusMethodNotAllowed ||
		(se.Code == http.StatusNotFound && strings.Contains(se.Body, "404 page not found"))) {
		return ErrHubTooOld
	}
	return err
}

// CreateOffer asks the Hub for a pairing offer for another device, giving
// perm (at most this device's own; the Hub refuses unless it is full).
// The offer carries the Hub's own routes and records this device as the
// one that made it.
func (c *Client) CreateOffer(ctx context.Context, perm pairing.Perm, name string) (*OfferReply, error) {
	var out OfferReply
	if err := c.manage(ctx, http.MethodPost, "http://hub/v1/offers", OfferRequest{Perm: perm, Name: name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Devices lists the Hub's paired devices (full permission).
func (c *Client) Devices(ctx context.Context) ([]pairing.PairedDevice, error) {
	var out []pairing.PairedDevice
	return out, c.Get(ctx, "http://hub/v1/devices", &out)
}

// SetDevicePerm changes another device's permission on the Hub (full
// permission; not above this device's own, and not this device's).
func (c *Client) SetDevicePerm(ctx context.Context, id string, perm pairing.Perm) error {
	return c.manage(ctx, http.MethodPut, "http://hub/v1/devices/"+url.PathEscape(id)+"/perm", PermRequest{Perm: perm}, nil)
}

// RevokeDevice revokes another device on the Hub (full permission; not
// this device: it forgets the Hub instead).
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	return c.manage(ctx, http.MethodPost, "http://hub/v1/devices/"+url.PathEscape(id)+"/revoke", nil, nil)
}

// Close ends the session and waits for anything the Hub sent to be saved.
func (c *Client) Close() error {
	c.closeForwards()
	c.mu.Lock()
	c.closed = true
	if c.sess != nil && !c.local {
		c.sess.Close()
		c.sess = nil
	}
	c.mu.Unlock()
	c.http.CloseIdleConnections()
	c.saves.Wait()
	return nil
}

// PairOptions describe a device pairing with a Hub from a scanned offer.
type PairOptions struct {
	Device   *pairing.Device
	Offer    string // the QR code's URL: the long offer or a short code
	Name     string // this device's display name
	Platform string // ios | android | macos | windows | linux
	Store    *pairing.Hubs
	Only     []relay.Route
}

// Pair completes a pairing offer and records the Hub. A short code
// (pairing.ShortVersion) names the Hub by a pin of its key: the Hub's keys
// are asked for on the connection and kept only if they match the pin.
func Pair(ctx context.Context, o PairOptions) (*pairing.HubRecord, error) {
	var off *pairing.Offer
	var target relay.Target
	var psk []byte
	if pairing.IsShortOffer(o.Offer) {
		so, err := pairing.ParseShortOffer(o.Offer)
		if err != nil {
			return nil, err
		}
		off = &pairing.Offer{ID: so.OfferID(), Relay: relay.URL(so.Relay)}
		if so.Addr != "" {
			off.Addrs = []string{so.Addr}
		}
		target = relay.Target{Pin: so.Pin, PairOffer: off.ID, Addrs: off.Addrs, Relay: off.Relay}
		psk = so.PSK()
	} else {
		var err error
		if off, err = pairing.ParseOffer(o.Offer); err != nil {
			return nil, err
		}
		target = relay.Target{HubID: off.HubID, Addrs: off.Addrs, Relay: off.Relay,
			Token: func() string { return off.RelayToken }}
		psk = off.SecretBytes()
	}
	target.Only = o.Only
	var res pairResult
	var hubID, hubKey string // the Hub that paired (set by the winning route)
	route, err := relay.Connect(ctx, target, func(ctx context.Context, conn secure.MsgConn, route relay.Route) error {
		hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		id, key := off.HubID, off.HubKeyBytes()
		if target.Pin != nil {
			b, err := secure.FetchKeys(hctx, conn)
			if err != nil {
				return err
			}
			if id, key, err = pairing.VerifyHubKeys(b, target.Pin); err != nil {
				return err
			}
		}
		s, err := secure.Client(hctx, conn, secure.ClientConfig{
			Static: secure.Key(o.Device.Noise), PeerStatic: key, PSK: psk,
			Prologue: Prologue(id), Payload: mustJSON(hello{V: 1, Offer: off.ID}),
		})
		if err != nil {
			return err
		}
		defer s.Close()
		name := trimName(o.Name, 64)
		if name == "" {
			name = o.Device.Name
		}
		if err := s.Send(mustJSON(pairRequest{T: "pair", Name: name, Platform: o.Platform})); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() {
			p, err := s.Recv()
			if err == nil {
				err = json.Unmarshal(p, &res)
			}
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				hubID, hubKey = id, pairing.EncodeKey(key)
			}
			return err
		case <-hctx.Done():
			return hctx.Err()
		}
	})
	if err != nil {
		return nil, err
	}
	if res.T != "paired" {
		return nil, fmt.Errorf("remote: pairing refused: %s", res.Error)
	}
	rec := pairing.HubRecord{
		ID: hubID, Name: res.HubName, Key: hubKey, Addrs: res.Addrs, Relay: res.Relay,
		RelayToken: res.RelayToken, DeviceID: res.Device, Perm: res.Perm, PairedAt: time.Now().UTC(),
	}
	if len(rec.Addrs) == 0 {
		rec.Addrs = off.Addrs
	}
	if rec.Relay == "" {
		rec.Relay = off.Relay
	}
	_ = route
	if o.Store != nil {
		if err := o.Store.Put(rec); err != nil {
			return &rec, err
		}
	}
	return &rec, nil
}
