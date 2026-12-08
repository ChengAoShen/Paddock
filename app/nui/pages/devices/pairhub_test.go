package devices

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
		return nil, client.ErrOldHubPairing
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
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := &pairBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1400)
	tt.Frame()
	tt.Frame()
	return b, tt
}

// waitFor runs frames until the text shows (the pairing runs in the
// background).
func waitFor(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	for i := 0; i < 100 && !tt.HasText(s); i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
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
	b, tt := pairApp(t, joinedSample{hubSample{Mock: client.NewMock(false)}})
	for _, s := range []string{"Pair a device", "iPhone", "MacBook Air", "Paired from MacBook Air", "This computer"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Pairing a phone needs full permission on this network's Hub (Studio Mac): pair it there, or ask for full permission.") {
		t.Errorf("the line for less than full, with full: %q", tt.Texts())
	}
	if err := tt.Click("Full"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Pair a device"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "The phone pairs with Studio Mac, the Hub of this network, not with this computer.")
	if len(b.offers) != 1 || b.offers[0] != "full" {
		t.Fatalf("offers %v", b.offers)
	}
	if tt.HasText("Keep Paddock open until the device has paired.") {
		t.Errorf("the Hub completes the pairing, not this app: %q", tt.Texts())
	}
	// One Revoke button: the iPhone's; this computer (the MacBook Air)
	// has none.
	if err := tt.Click("Revoke"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("Revoke iPhone? It is disconnected at once and cannot reconnect.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter) // the confirmation's Revoke (its title says it too)
	for i := 0; i < 50 && len(b.revoked) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if len(b.revoked) != 1 || b.revoked[0] != "iphone" {
		t.Fatalf("revoked %v: %q", b.revoked, tt.Texts())
	}
}

// With less than full permission on the Hub: no button, and a line says
// why and what to do.
func TestPairThroughJoinedHubNeedsFull(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: client.NewMock(false), perm: "approve"}})
	if tt.HasText("Pair a device") {
		t.Errorf("a pairing button without full permission: %q", tt.Texts())
	}
	if !tt.HasText("Pairing a phone needs full permission on this network's Hub (Studio Mac): pair it there, or ask for full permission.") {
		t.Errorf("no line saying why: %q", tt.Texts())
	}
	if tt.HasText("Revoke") {
		t.Errorf("revoke without full permission: %q", tt.Texts())
	}
}

// A Hub too old to make the code says so.
func TestPairThroughJoinedHubTooOld(t *testing.T) {
	b, tt := pairApp(t, joinedSample{hubSample{Mock: client.NewMock(false)}})
	b.tooOld = true
	if err := tt.Click("Pair a device"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "This Hub's Paddock is too old to pair from here; pair on the Hub itself or update it.")
}
