package relay

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paddock/internal/secure"
)

// Route says how a device reached its Hub.
type Route string

const (
	RouteLAN     Route = "lan"     // same network (mDNS or a private address)
	RoutePrivate Route = "private" // Tailscale / ZeroTier address
	RouteDirect  Route = "direct"  // some other known address
	RouteRelay   Route = "relay"   // through the relay, end-to-end encrypted
)

// Target is everything a device knows about reaching a Hub.
type Target struct {
	HubID string
	// Pin and PairOffer stand for HubID and Token for a phone holding a
	// short pairing code: mDNS by the pin, the relay's rendezvous.
	Pin       []byte
	PairOffer string
	Addrs     []string // known direct addresses
	Relay     string   // relay base URL
	Token     func() string
	// Only restricts the routes tried (testing, user choice); empty = all.
	Only []Route
	// Steps' time limits; zero means the defaults.
	BrowseTimeout time.Duration // mDNS, default 800ms
	DialTimeout   time.Duration // each direct TCP dial, default 2s
	// RaceRelay dials the relay alongside the direct routes (the device
	// last reached the Hub through it): used when none of them answers,
	// without the wait for them first.
	RaceRelay bool
}

// Handshake runs the secure handshake on a candidate connection; an error
// (wrong peer, timeout) moves on to the next candidate.
type Handshake func(ctx context.Context, conn secure.MsgConn, route Route) error

func (t Target) allows(r Route) bool {
	if len(t.Only) == 0 {
		return true
	}
	for _, o := range t.Only {
		// "direct" means any route that is not the relay.
		if o == r || (o == RouteDirect && r != RouteRelay) {
			return true
		}
	}
	return false
}

type candidate struct {
	addr  string
	route Route
}

// ConnectError is Connect failing: every route tried, and what the relay
// said, for the device to tell its person what to do.
type ConnectError struct {
	Errs []string
	// RelayRefused: the relay turned the device away for good (its token
	// unauthorized or revoked).
	RelayRefused bool
	// RelayNoHub: the relay took the device but no Hub answered in its
	// room (the Hub is off or asleep, or now uses another relay).
	RelayNoHub bool
	// NoRoute: the device knows no address and no relay.
	NoRoute bool
}

func (e *ConnectError) Error() string {
	if e.NoRoute {
		return "relay: no way to reach the hub (no address or relay)"
	}
	return "relay: could not reach the hub: " + strings.Join(e.Errs, "; ")
}

// Connect reaches the Hub by the first route whose handshake succeeds and
// returns it, or a *ConnectError. The known addresses are dialled at once
// and the Hub is looked for on the LAN by mDNS meanwhile (its addresses
// dialled as they are found): a known address that answers does not wait
// for the browse. The relay comes after them all, or, with RaceRelay, is
// dialled alongside and used when none of them answers. Handshakes run
// one at a time.
func Connect(ctx context.Context, t Target, hs Handshake) (Route, error) {
	if t.BrowseTimeout <= 0 {
		t.BrowseTimeout = 800 * time.Millisecond
	}
	if t.DialTimeout <= 0 {
		t.DialTimeout = 2 * time.Second
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var errs []string
	seen := map[string]bool{}
	type dialed struct {
		c    candidate
		conn secure.MsgConn
		err  error
	}
	results := make(chan dialed, 16)
	pending := 0 // dials and the browse still under way
	dial := func(c candidate) {
		pending++
		go func() {
			dctx, cancel := context.WithTimeout(ctx, t.DialTimeout)
			defer cancel()
			conn, err := DialDirect(dctx, c.addr)
			results <- dialed{c, conn, err}
		}()
	}
	// Whatever answers after Connect returned is closed.
	defer func() {
		go func(left int) {
			for ; left > 0; left-- {
				if r := <-results; r.conn != nil {
					r.conn.Close()
				}
			}
		}(pending)
	}()
	for _, a := range t.Addrs {
		r := RouteFor(a)
		if !seen[a] && t.allows(r) {
			seen[a] = true
			dial(candidate{a, r})
		}
	}
	var browsed chan []string
	var browseErr error
	if t.allows(RouteLAN) && (t.HubID != "" || t.Pin != nil) {
		browsed = make(chan []string, 1)
		pending++
		go func() {
			bctx, cancel := context.WithTimeout(ctx, t.BrowseTimeout)
			defer cancel()
			var found []string
			if t.HubID != "" {
				found, browseErr = Browse(bctx, t.HubID)
			} else {
				found, browseErr = BrowsePin(bctx, t.Pin)
			}
			browsed <- found
		}()
	}
	relayOK := t.Relay != "" && t.allows(RouteRelay) && (t.Token != nil || t.PairOffer != "")
	type relayDialed struct {
		conn *DeviceConn
		err  error
	}
	var relayCh chan relayDialed
	dialRelay := func() {
		relayCh = make(chan relayDialed, 1)
		go func() {
			conn, err := DialDevice(ctx, DeviceOptions{Relay: t.Relay, HubID: t.HubID, Token: t.Token, Pin: t.Pin, Offer: t.PairOffer})
			relayCh <- relayDialed{conn, err}
		}()
	}
	if relayOK && t.RaceRelay {
		dialRelay()
	}
	var relayHeld *relayDialed // the relay dialled while direct routes were still tried
	relayGot := false          // relayCh's answer was taken
	defer func() {
		if relayHeld != nil && relayHeld.conn != nil {
			relayHeld.conn.Close()
		}
		if relayCh != nil && !relayGot {
			go func(ch chan relayDialed) { // a raced dial still under way
				if r := <-ch; r.conn != nil {
					r.conn.Close()
				}
			}(relayCh)
		}
	}()
	for pending > 0 {
		var rc chan relayDialed
		if relayHeld == nil {
			rc = relayCh // nil (never ready) unless raced
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case found := <-browsed:
			pending--
			browsed = nil
			if browseErr != nil {
				errs = append(errs, "mdns: "+browseErr.Error())
			}
			for _, a := range found {
				if !seen[a] {
					seen[a] = true
					dial(candidate{a, RouteLAN})
				}
			}
		case r := <-rc:
			relayHeld, relayGot = &r, true // used once no direct route answers
		case d := <-results:
			pending--
			if d.err != nil {
				errs = append(errs, d.c.addr+": unreachable")
				continue
			}
			if err := hs(ctx, d.conn, d.c.route); err != nil {
				d.conn.Close()
				errs = append(errs, fmt.Sprintf("%s: %v", d.c.addr, err))
				continue
			}
			return d.c.route, nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	ce := &ConnectError{}
	if relayOK {
		if relayHeld == nil {
			if relayCh == nil {
				dialRelay()
			}
			select {
			case r := <-relayCh:
				relayHeld, relayGot = &r, true
			case <-ctx.Done():
				return "", ctx.Err() // the deferred drain closes what it brings
			}
		}
		r := *relayHeld
		relayHeld = nil
		if r.err != nil {
			ce.RelayRefused = permanent(r.err)
			errs = append(errs, "relay: "+r.err.Error())
		} else if err := hs(ctx, r.conn, RouteRelay); err != nil {
			r.conn.Close()
			ce.RelayNoHub = true
			errs = append(errs, "relay: "+err.Error())
		} else {
			return RouteRelay, nil
		}
	}
	ce.Errs, ce.NoRoute = errs, len(errs) == 0
	return "", ce
}
