// Package link is the borrowing machine's side of a pool shared on the
// local network (internal/lanshare): joining a Hub with the code it shows,
// and the encrypted, authenticated link requests go over. It is apart from
// lanshare so that the gateway, which uses lanshare, does not depend on the
// remote-access client (and through it on the agent service); the process
// that runs the gateway hands it a Link.
package link

import (
	"context"
	"errors"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	"paddock/internal/lanshare"
	"paddock/internal/pairing"
	"paddock/internal/relay"
	"paddock/internal/remote"
)

// Link joins and reaches lending Hubs as this machine (the device
// identity under Home).
type Link struct {
	Home string
}

// routes: the local network and private networks only. A pool is shared
// on the local network; the relay is never used for it.
var routes = []relay.Route{relay.RouteLAN, relay.RoutePrivate, relay.RouteDirect}

func (l Link) device() (*pairing.Device, error) {
	d, err := pairing.LoadOrCreateDevice(l.Home)
	if err != nil {
		return nil, err
	}
	if d.Name == "" {
		d.Name, _ = os.Hostname()
	}
	return d, nil
}

// Join pairs with the Hub whose code this is (shown in its Settings ›
// Privacy) and returns it as a source.
func (l Link) Join(ctx context.Context, code string) (lanshare.Source, error) {
	d, err := l.device()
	if err != nil {
		return lanshare.Source{}, err
	}
	rec, err := remote.Pair(ctx, remote.PairOptions{Device: d, Offer: code, Name: d.Name, Platform: platform(), Only: routes})
	if err != nil {
		return lanshare.Source{}, err
	}
	if rec.Perm != pairing.PermPool {
		return lanshare.Source{}, errors.New("this code is for pairing a device with that Hub, not for its pool")
	}
	return lanshare.Source{HubID: rec.ID, Name: rec.Name, HubKey: rec.Key, Addrs: rec.Addrs, DeviceID: rec.DeviceID, PairedAt: rec.PairedAt}, nil
}

// Transport reaches src's pool: connected when first used, again after
// the link drops (remote.Client reconnects by itself).
func (l Link) Transport(src lanshare.Source) http.RoundTripper {
	return &transport{l: l, src: src}
}

type transport struct {
	l   Link
	src lanshare.Source

	mu sync.Mutex
	c  *remote.Client
}

func (t *transport) client(ctx context.Context) (*remote.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.c != nil {
		return t.c, nil
	}
	d, err := t.l.device()
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := remote.Connect(cctx, remote.ClientOptions{Device: d, Hub: t.src.Hub(), Only: routes, HandshakeTimeout: 10 * time.Second})
	if err != nil {
		return nil, err
	}
	t.c = c
	return c, nil
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	c, err := t.client(r.Context())
	if err != nil {
		return nil, err
	}
	return c.HTTPClient().Transport.RoundTrip(r)
}

// Close ends the link.
func (t *transport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.c == nil {
		return nil
	}
	err := t.c.Close()
	t.c = nil
	return err
}

// platform names this machine's system as pairing does.
func platform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	}
	return runtime.GOOS
}
