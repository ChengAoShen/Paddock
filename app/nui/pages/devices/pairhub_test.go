package devices

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// joinedSample is the sample as the Hub of another computer this one
// joined: its paired devices are that Hub's, this computer among them,
// one of them paired from this computer.
type joinedSample struct {
	hubSample
}

func (j joinedSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := j.hubSample.Workspace(ctx)
	if w != nil {
		w.Devices = append([]client.Device(nil), w.Devices...)
		for i := range w.Devices {
			switch w.Devices[i].ID {
			case "laptop":
				w.Devices[i].This = true
			case "iphone":
				w.Devices[i].PairedFrom = "MacBook Air"
			}
		}
	}
	return w, err
}

// pairBackend is the shell's pairing, through the joined Hub.
type pairBackend struct {
	*nui.SourceBackend
	offers  []string
	perms   []string
	revoked []string
	tooOld  bool
}

func (b *pairBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	if b.tooOld {
		return nil, client.OldHub(client.OldHubPairing)
	}
	b.offers = append(b.offers, perm)
	return &nui.PairingOffer{URL: "paddock://pair?o=EXAMPLE", Expires: time.Now().Add(10 * time.Minute), Perm: perm, Relay: "wss://relay.example"}, nil
}

func (b *pairBackend) SetDevicePerm(id, perm string) error {
	b.perms = append(b.perms, id+"="+perm)
	return nil
}

func (b *pairBackend) RevokeDevice(id string) error {
	b.revoked = append(b.revoked, id)
	return nil
}

func pairApp(t *testing.T, src client.Source) (*pairBackend, *ui.Tester) {
	t.Helper()
	b := &pairBackend{SourceBackend: nui.NewSourceBackend(src, plain)}
	_, tt := appOn(t, b, "/devices?area=phones")
	return b, tt
}

// waitFor runs frames until the text shows (the pairing runs in the
// background).
func waitFor(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	for i := 0; i < 100 && !tt.HasText(s); i++ {
		time.Sleep(5 * time.Millisecond)
		nuitest.Settle(tt)
	}
	if !tt.HasText(s) {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
}

// A computer that joined another computer's Hub with full permission
// pairs a phone through that Hub: the code says the phone joins that
// Hub's network; the list is the Hub's, with who paired each device and
// this computer's own record, which it cannot change from here.
func TestPairThroughJoinedHub(t *testing.T) {
	b, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	for _, s := range []string{"Scan to pair with Studio Mac", "iPhone", "MacBook Air", "This machine", "Mac · Online · local network"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Pairing a phone needs full permission on the Hub, Studio Mac") {
		t.Errorf("the line for less than full, with full: %q", tt.Texts())
	}
	// The code is there on opening, giving full permission.
	waitFor(t, tt, "Scan to pair with Studio Mac")
	if len(b.offers) != 1 || b.offers[0] != "full" {
		t.Fatalf("offers %v", b.offers)
	}
	if tt.HasText("Keep Paddock open until the device has paired.") {
		t.Errorf("the Hub completes the pairing, not this app: %q", tt.Texts())
	}
	// One Revoke button: the iPhone's; this computer (the MacBook Air)
	// has none.
	nuitest.Click(t, tt, "More")
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Revoke…")
	nuitest.Settle(tt)
	tt.Advance(time.Second)
	if !tt.HasText("Revoke iPhone? It is signed out at once and must pair again to come back.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter) // Enter cancels what loses something
	nuitest.Settle(tt)
	if len(b.revoked) != 0 {
		t.Fatalf("Enter revoked %v", b.revoked)
	}
	nuitest.Click(t, tt, "More", "Revoke…")
	if btn, ok := tt.AccessByRole(ui.RoleButton, "Revoke"); ok {
		tt.ClickAt(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
	}
	for i := 0; i < 50 && len(b.revoked) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
		nuitest.Settle(tt)
	}
	if len(b.revoked) != 1 || b.revoked[0] != "iphone" {
		t.Fatalf("revoked %v: %q", b.revoked, tt.Texts())
	}
}

// With less than full permission on the Hub: no button, and a line says
// why and what to do.
func TestPairThroughJoinedHubNeedsFull(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false), perm: "approve"}})
	if tt.HasText("How to pair") {
		t.Errorf("a pairing code without full permission: %q", tt.Texts())
	}
	if !tt.HasText("Pairing a phone needs full permission on the Hub, Studio Mac") {
		t.Errorf("no line saying why: %q", tt.Texts())
	}
	if tt.HasText("Revoke…") {
		t.Errorf("revoke without full permission: %q", tt.Texts())
	}
}

// A Hub too old to make the code says so.
func TestPairThroughJoinedHubTooOld(t *testing.T) {
	b, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	b.tooOld = true
	nuitest.Click(t, tt, "New code")
	waitFor(t, tt, "This Hub's Paddock is too old to pair from here; pair on the Hub itself or update it.")
}

// "Pair your phone" opens Devices › Phones, the code there without a
// click; Devices itself opens on Machines, a phone paired or not.
func TestDevicesOpenOnMachines(t *testing.T) {
	open := func(src client.Source) (*pairBackend, *nui.App, *ui.Tester) {
		b := &pairBackend{SourceBackend: nui.NewSourceBackend(src, plain)}
		a, tt := appOn(t, b, "/settings")
		return b, a, tt
	}
	b, a, tt := open(noPhones{sample.New(false)})
	// The top bar's phone button goes there.
	nuitest.Click(t, tt, "Pair your phone")
	nuitest.Settle(tt)
	if a.Router.Path() != "/devices" || !tt.HasText("How to pair") || len(b.offers) != 1 || b.offers[0] != "full" {
		t.Fatalf("%s %v: %q", a.Router.Path(), b.offers, tt.Texts())
	}
	a.Router.Push("/devices")
	nuitest.Settle(tt)
	if tt.HasText("How to pair") || !tt.HasText("build-server") {
		t.Fatalf("no phone paired, not on Machines: %q", tt.Texts())
	}
	_, a, tt = open(sample.New(false))
	a.Router.Push("/devices")
	nuitest.Settle(tt)
	if tt.HasText("How to pair") || !tt.HasText("build-server") {
		t.Fatalf("a phone paired, not on Machines: %q", tt.Texts())
	}
}

// noPhones is the sample with no device paired.
type noPhones struct{ *sample.Mock }

func (n noPhones) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := n.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Devices = nil
		for _, d := range w.Devices {
			if d.Perm == "" {
				cp.Devices = append(cp.Devices, d)
			}
		}
		w = &cp
	}
	return w, err
}

// alsoNode is the sample with a paired computer that runs agents too.
type alsoNode struct{ *sample.Mock }

func (a alsoNode) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := a.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Devices = append(append([]client.Device(nil), w.Devices...),
			client.Device{ID: "bs", Name: "build-server.local", Kind: "desktop", Perm: "approve", OS: "linux"})
		w = &cp
	}
	return w, err
}

// A computer that runs agents and follows along is listed once, under
// Machines, with its permission as a client there.
func TestComputerListedOnce(t *testing.T) {
	_, tt := pairApp(t, alsoNode{sample.New(false)})
	if tt.HasText("build-server.local") || tt.HasText("Linux · Offline") {
		t.Fatalf("listed under Phones too: %q", tt.Texts())
	}
}

// The top bar's phone button can be hidden once a phone is paired, and
// shown again from the same place; hiding says where it went.
func TestPhoneButtonHideAndShow(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	if !tt.HasText("Pair your phone") {
		t.Fatalf("no phone button to start with: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Hide the phone button in the top bar")
	waitFor(t, tt, "Hidden. Show it again in Devices › Phones.")
	if tt.HasText("Pair your phone") {
		t.Errorf("button still in the top bar: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Show the phone button in the top bar")
	waitFor(t, tt, "Pair your phone")
	if !tt.HasText("Hide the phone button in the top bar") {
		t.Errorf("no Hide line after showing: %q", tt.Texts())
	}
}
