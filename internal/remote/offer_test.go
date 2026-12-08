package remote

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// A device with full permission pairs another one through the Hub: the
// offer carries the Hub's own routes, the new device is listed with who
// paired it, and the first can then change and revoke it, but not itself.
// View and approve devices can do none of it.
func TestPairFromADevice(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	devA, storeA, recA := e.pair(t, pairing.PermFull, relay.RouteLAN)
	a := connect(t, devA, storeA, recA, relay.RouteLAN, nil)

	rep, err := a.CreateOffer(ctx, pairing.PermApprove, "B's phone")
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.ParseOffer(rep.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Perm != pairing.PermApprove || off.HubID != e.hub.ID() || len(off.Addrs) != 1 || off.Addrs[0] != e.lan.Addr().String() ||
		off.Relay != e.rl.URL() || off.RelayToken == "" || time.Until(time.Unix(off.Expires, 0)) > OfferTTL {
		t.Fatalf("offer %+v reply %+v", off, rep)
	}

	// B pairs with it (here over the relay, as a phone away from home).
	dirB := t.TempDir()
	devB, _ := pairing.LoadOrCreateDevice(dirB)
	storeB := pairing.OpenHubs(dirB)
	recB, err := Pair(ctx, PairOptions{Device: devB, Offer: rep.URL, Name: "B", Platform: "android", Store: storeB, Only: []relay.Route{relay.RouteRelay}})
	if err != nil {
		t.Fatal(err)
	}
	if recB.Perm != pairing.PermApprove {
		t.Fatalf("B paired with %s", recB.Perm)
	}
	list, err := a.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var b *pairing.PairedDevice
	for i := range list {
		if list[i].ID == devB.ID() {
			b = &list[i]
		}
	}
	if b == nil || b.PairedBy != devA.ID() || b.Perm != pairing.PermApprove {
		t.Fatalf("B listed as %+v in %+v", b, list)
	}

	// B, with approve, may neither pair another device nor list or
	// revoke them.
	cB := connect(t, devB, storeB, recB, relay.RouteRelay, nil)
	var se *StatusError
	if _, err := cB.CreateOffer(ctx, pairing.PermView, ""); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("offer from an approve device: %v", err)
	}
	if _, err := cB.Devices(ctx); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("devices from an approve device: %v", err)
	}
	if err := cB.RevokeDevice(ctx, devA.ID()); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("revoke from an approve device: %v", err)
	}

	// A manages B, but not itself.
	if err := a.SetDevicePerm(ctx, devB.ID(), pairing.PermView); err != nil {
		t.Fatal(err)
	}
	if d, _ := e.reg.Device(devB.ID()); d.Perm != pairing.PermView {
		t.Fatalf("B's perm %s", d.Perm)
	}
	if err := a.SetDevicePerm(ctx, devA.ID(), pairing.PermView); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("A demoting itself: %v", err)
	}
	if err := a.RevokeDevice(ctx, devA.ID()); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("A revoking itself: %v", err)
	}
	if err := a.SetDevicePerm(ctx, "nosuchdevice", pairing.PermView); !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Fatalf("unknown device: %v", err)
	}
	if err := a.RevokeDevice(ctx, devB.ID()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for cB.Route() != "" {
		if time.Now().After(deadline) {
			t.Fatal("B's session still open after A revoked it")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A device demoted below full makes no more offers, even for less,
	// on the session it already has open.
	if err := e.reg.SetPerm(devA.ID(), pairing.PermApprove); err != nil {
		t.Fatal(err)
	}
	e.srv.Refresh()
	time.Sleep(200 * time.Millisecond)
	if _, err := a.CreateOffer(ctx, pairing.PermView, ""); !errors.As(err, &se) || se.Code != http.StatusForbidden {
		t.Fatalf("offer after demotion: %v", err)
	}
}

// A Hub that does not know the requests answers from its router: the
// client says the Hub is too old.
func TestPairFromADeviceOldHub(t *testing.T) {
	e := newEnv(t)
	// An old Hub's API, as before these requests.
	old := http.NewServeMux()
	old.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, []pairing.PairedDevice{}) })
	e.srv.Handle(ServiceHub, pairing.PermView, nil, old)
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.CreateOffer(ctx, pairing.PermApprove, ""); !errors.Is(err, ErrHubTooOld) {
		t.Fatalf("offer from an old Hub: %v", err)
	}
	if err := c.RevokeDevice(ctx, "ABCDEF"); !errors.Is(err, ErrHubTooOld) {
		t.Fatalf("revoke on an old Hub: %v", err)
	}
	if err := c.SetDevicePerm(ctx, "ABCDEF", pairing.PermView); !errors.Is(err, ErrHubTooOld) {
		t.Fatalf("perm on an old Hub: %v", err)
	}
}
