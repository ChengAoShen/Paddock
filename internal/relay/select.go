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

// Connect tries, in order: the Hub found on the LAN by mDNS, the known
// addresses (dialled in parallel, tried in the order given), then the
// relay. It returns the route of the first connection whose handshake
// succeeds, or a *ConnectError.
func Connect(ctx context.Context, t Target, hs Handshake) (Route, error) {
	if t.BrowseTimeout <= 0 {
		t.BrowseTimeout = 800 * time.Millisecond
	}
	if t.DialTimeout <= 0 {
		t.DialTimeout = 2 * time.Second
	}
	var errs []string
	var cands []candidate
	seen := map[string]bool{}
	if t.allows(RouteLAN) && (t.HubID != "" || t.Pin != nil) {
		bctx, cancel := context.WithTimeout(ctx, t.BrowseTimeout)
		var found []string
		var err error
		if t.HubID != "" {
			found, err = Browse(bctx, t.HubID)
		} else {
			found, err = BrowsePin(bctx, t.Pin)
		}
		cancel()
		if err != nil {
			errs = append(errs, "mdns: "+err.Error())
		}
		for _, a := range found {
			if !seen[a] {
				seen[a] = true
				cands = append(cands, candidate{a, RouteLAN})
			}
		}
	}
	for _, a := range t.Addrs {
		r := RouteFor(a)
		if !seen[a] && t.allows(r) {
			seen[a] = true
			cands = append(cands, candidate{a, r})
		}
	}
	if len(cands) > 0 {
		// Dial every candidate at once and handshake on whichever answers
		// first: the fastest working path wins (the LAN, normally).
		type dialed struct {
			c    candidate
			conn secure.MsgConn
			err  error
		}
		results := make(chan dialed, len(cands))
		for _, c := range cands {
			go func() {
				dctx, cancel := context.WithTimeout(ctx, t.DialTimeout)
				defer cancel()
				conn, err := DialDirect(dctx, c.addr)
				results <- dialed{c, conn, err}
			}()
		}
		for received := 1; received <= len(cands); received++ {
			d := <-results
			if d.err != nil {
				errs = append(errs, d.c.addr+": unreachable")
				continue
			}
			if err := hs(ctx, d.conn, d.c.route); err != nil {
				d.conn.Close()
				errs = append(errs, fmt.Sprintf("%s: %v", d.c.addr, err))
				continue
			}
			// Do not wait for slower dials; close them as they finish.
			go func(left int) {
				for ; left > 0; left-- {
					if r := <-results; r.conn != nil {
						r.conn.Close()
					}
				}
			}(len(cands) - received)
			return d.c.route, nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	ce := &ConnectError{}
	if t.Relay != "" && t.allows(RouteRelay) && (t.Token != nil || t.PairOffer != "") {
		conn, err := DialDevice(ctx, DeviceOptions{Relay: t.Relay, HubID: t.HubID, Token: t.Token, Pin: t.Pin, Offer: t.PairOffer})
		if err != nil {
			ce.RelayRefused = permanent(err)
			errs = append(errs, "relay: "+err.Error())
		} else if err := hs(ctx, conn, RouteRelay); err != nil {
			conn.Close()
			ce.RelayNoHub = true
			errs = append(errs, "relay: "+err.Error())
		} else {
			return RouteRelay, nil
		}
	}
	ce.Errs, ce.NoRoute = errs, len(errs) == 0
	return "", ce
}
