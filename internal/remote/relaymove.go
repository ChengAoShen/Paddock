package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// The Hub's relay can change (Settings › Phones & remote, remote.json, a
// relay of one's own). Devices follow it:
//
//   - Connected devices are told at once (SetRelay: an "addrs" message);
//     one on the old relay moves its session to the new one.
//   - Every device is told the Hub's relay each time it connects, by any
//     route; a device that reconnects after a drop dials what it was told
//     last.
//   - A device away while the Hub moved (a phone off, or out of reach)
//     still knows only the old relay. The Hub keeps serving the relay it
//     left for OldRelayKeep (OldRelays, ServeOldRelay): the device reaches
//     it there, is told the new relay and moves to it.
//   - Past that, the Hub on the LAN (mDNS) or at an address the device
//     knows tells it the same; failing every route, the device's error
//     says what to do (UnreachableError.Hint): wait for the Hub, come
//     home to its network, or pair again.

// RelayOff is an "addrs" message's relay when the Hub uses none.
const RelayOff = "off"

// OldRelayKeep is how long a Hub keeps serving a relay it left.
const OldRelayKeep = 14 * 24 * time.Hour

// MovesFile records the relays a Hub left, under its home.
const MovesFile = "relay-moves.json"

func (s *Server) relayURL() string {
	s.relayMu.Lock()
	defer s.relayMu.Unlock()
	return s.relay
}

// addrsMessage tells a device where the Hub is: its addresses and relay.
func (s *Server) addrsMessage() []byte {
	r := s.relayURL()
	if r == "" {
		r = RelayOff
	}
	return mustJSON(Message{T: "addrs", Addrs: s.addrs(), Relay: r})
}

// SetRelay changes the relay devices are told (a resolved URL, "" for
// none), and tells the connected devices at once. The caller moves the
// Hub's own link (and keeps serving the old one: ServeOldRelay).
func (s *Server) SetRelay(url string) {
	s.relayMu.Lock()
	same := s.relay == url
	s.relay = url
	s.relayMu.Unlock()
	if !same {
		s.log.Info("relay changed; telling connected devices", "relay", url)
		s.Announce()
	}
}

// Announce tells every connected device the Hub's addresses and relay
// again (they changed).
func (s *Server) Announce() {
	s.mu.Lock()
	var to []*liveSession
	for ls := range s.sessions {
		if ls.dev.Perm == pairing.PermPool {
			continue // a pool machine keeps the sharing listener's address
		}
		to = append(to, ls)
	}
	s.mu.Unlock()
	msg := s.addrsMessage()
	for _, ls := range to {
		_ = ls.session.SendMessage(msg)
	}
}

// ServeOldRelay accepts device sessions through a link to a relay the Hub
// left, until ctx ends: each is told the relay the Hub uses now and moves
// to it. Unlike ServeRelay it leaves the Hub's link (pushes, offers) as it
// is.
func (s *Server) ServeOldRelay(ctx context.Context, link *relay.HubLink) error {
	for {
		pc, err := link.Accept(ctx)
		if err != nil {
			return err
		}
		go s.ServeConn(ctx, pc, relay.RouteRelay, pc.Peer)
	}
}

// OldRelay is a relay a Hub left, served until Until.
type OldRelay struct {
	URL   string    `json:"relay"`
	Until time.Time `json:"until"`
}

type movesFile struct {
	Current string     `json:"current"`
	Left    []OldRelay `json:"left,omitempty"`
}

// OldRelays records that the Hub under home now uses current, and returns
// the relays it left that it is to keep serving (OldRelayKeep): none when
// it uses no relay now (turned off, the relay is left at once).
func OldRelays(home, current string, now time.Time) ([]OldRelay, error) {
	path := filepath.Join(home, MovesFile)
	var f movesFile
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &f)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	changed := f.Current != current
	if changed && f.Current != "" {
		f.Left = append(f.Left, OldRelay{URL: f.Current, Until: now.Add(OldRelayKeep)})
	}
	f.Current = current
	var keep []OldRelay
	for _, o := range f.Left {
		if o.URL != current && now.Before(o.Until) {
			keep = append(keep, o)
		}
	}
	if changed || len(keep) != len(f.Left) {
		f.Left = keep
		b, _ := json.MarshalIndent(f, "", "  ")
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, path); err != nil {
			return nil, err
		}
	}
	if current == "" {
		return nil, nil
	}
	return keep, nil
}

// What a device that cannot reach its Hub is to do (UnreachableError.Hint).
const (
	// HintOffline: nothing answered, not even the relay; the device may
	// be offline. It keeps trying.
	HintOffline = "offline"
	// HintHubAway: the relay answered, the Hub did not: it is off or
	// asleep, or moved to another relay while this device was away and
	// no longer serves the old one. On the Hub's network the device finds
	// it and learns the new relay; else pair again.
	HintHubAway = "hub-away"
	// HintRepair: the relay turned the device away for good (revoked, or
	// its token is not the Hub's), or it knows no way to the Hub at all:
	// pair again.
	HintRepair = "repair"
)

// UnreachableError is a client failing to reach its Hub by any route.
// Its message is the routes' own (relay.ConnectError).
type UnreachableError struct {
	Hub   string // the Hub's name
	Relay string // the relay the device tried, "" for none
	Hint  string
	Err   error
}

func (e *UnreachableError) Error() string { return e.Err.Error() }
func (e *UnreachableError) Unwrap() error { return e.Err }

// RelayHint is Hint, for callers matching the error by interface.
func (e *UnreachableError) RelayHint() string { return e.Hint }

// unreachable wraps a failure to connect, with what to do about it.
func unreachable(name, relayURL string, err error) error {
	var ce *relay.ConnectError
	if !errors.As(err, &ce) {
		return err
	}
	hint := HintOffline
	switch {
	case ce.RelayRefused, ce.NoRoute:
		hint = HintRepair
	case ce.RelayNoHub:
		hint = HintHubAway
	}
	return &UnreachableError{Hub: name, Relay: relayURL, Hint: hint, Err: err}
}
