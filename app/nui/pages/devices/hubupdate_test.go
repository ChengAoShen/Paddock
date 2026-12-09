package devices

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// versionedHub is the sample as another computer's Hub, its machines
// reporting their releases.
type versionedHub struct {
	*client.Mock
	perm, hubRel string
}

func (h versionedHub) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Here, cp.Hub.Perm, cp.Hub.Release = "hub", "my-desk.local", h.perm, h.hubRel
	cp.Devices = append([]client.Device(nil), w.Devices...)
	for i := range cp.Devices {
		switch cp.Devices[i].Kind {
		case "hub":
			cp.Devices[i].Release = h.hubRel
		case "ssh":
			cp.Devices[i].Release = "0.0.6"
		}
	}
	return &cp, err
}

// updBackend is the sample's backend with the joined Hub's update.
type updBackend struct {
	*nui.SourceBackend
	info    nui.HubUpdateInfo
	updated int
	result  string
	err     error
}

func (b *updBackend) HubUpdateInfo() (nui.HubUpdateInfo, error) { return b.info, nil }
func (b *updBackend) UpdateHub(step func(nui.HubUpdateStep)) (string, error) {
	b.updated++
	step(nui.HubUpdateStep{Step: "downloading", Percent: 40})
	return b.result, b.err
}

func updApp(t *testing.T, src client.Source, info nui.HubUpdateInfo, this string) (*updBackend, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	b := &updBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test", Release: this}), info: info, result: "0.0.6"}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices?area=machines", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1400)
	tt.Frame()
	tt.Frame()
	return b, tt
}

// Each machine's version is a small fact on its card; the Hub's says how
// it compares with this machine's.
func TestMachinesShowVersions(t *testing.T) {
	_, tt := updApp(t, versionedHub{Mock: client.NewMock(false), perm: "view", hubRel: "0.0.5"}, nui.HubUpdateInfo{}, "0.0.6")
	if !tt.HasText("Older than this machine") {
		t.Fatalf("no relation: %q", tt.Texts())
	}
	// The versions are in the unfolded cards.
	for _, fold := range []string{"12 in all", "3 in all"} {
		if err := tt.Click(fold); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	for _, s := range []string{"Paddock 0.0.5", "Paddock 0.0.6"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	// A machine that does not say its release shows no build on its card.
	if tt.HasText("agentd") {
		t.Fatalf("an internal build on a card: %q", tt.Texts())
	}
	// A view device sees the versions, never the update.
	if tt.HasText("Update Studio Mac") {
		t.Fatal("a view device is offered to update the Hub")
	}

	_, tt = updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "0.0.7"}, nui.HubUpdateInfo{Current: "0.0.7", Latest: "0.0.7"}, "0.0.6")
	if !tt.HasText("Newer than this machine") || tt.HasText("Update Studio Mac") {
		t.Fatalf("newer Hub: %q", tt.Texts())
	}

	// A development build is shown as one and never compared.
	_, tt = updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "dev"}, nui.HubUpdateInfo{}, "0.0.6")
	if err := tt.Click("12 in all"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Development build") || tt.HasText("Older than this machine") || tt.HasText("Newer than this machine") {
		t.Fatalf("dev Hub: %q", tt.Texts())
	}
	_, tt = updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "0.0.5"}, nui.HubUpdateInfo{}, "dev")
	if tt.HasText("Older than this machine") {
		t.Fatalf("compared with a development build here: %q", tt.Texts())
	}
}

// With full permission: the button, the confirmation naming the version
// and the agents it stops, then the Hub's update followed to its end.
func TestUpdateTheHub(t *testing.T) {
	info := nui.HubUpdateInfo{Current: "0.0.5", Latest: "0.0.6", Available: true, CanUpdate: true, Running: 3}
	b, tt := updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "0.0.5"}, info, "0.0.6")
	if !tt.HasText("0.0.6 is available") {
		t.Fatalf("no offer: %q", tt.Texts())
	}
	if err := tt.Click("Update Studio Mac"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if b.updated != 0 {
		t.Fatal("updated without asking")
	}
	want := "Studio Mac goes to 0.0.6 and restarts. 3 agents running on Studio Mac will be stopped; conversations can be resumed."
	if !tt.HasText(want) {
		t.Fatalf("no confirmation %q: %q", want, tt.Texts())
	}
	if err := tt.Click("Update"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if b.updated != 1 || !tt.HasText("Studio Mac now runs 0.0.6") {
		t.Fatalf("updated %d: %q", b.updated, tt.Texts())
	}
}

// The Hub stayed on its version: the reason shows.
func TestUpdateTheHubFails(t *testing.T) {
	info := nui.HubUpdateInfo{Current: "0.0.5", Latest: "0.0.6", Available: true, CanUpdate: true}
	b, tt := updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "0.0.5"}, info, "0.0.6")
	b.result, b.err = "", &nui.HubStayed{From: "0.0.5", Reason: "the release's SHA256SUMS is not signed"}
	tt.Click("Update Studio Mac")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Studio Mac goes to 0.0.6 and restarts.") || tt.HasText("will be stopped") {
		t.Fatalf("confirmation without agents: %q", tt.Texts())
	}
	tt.Click("Update")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Studio Mac stayed on 0.0.5: the release's SHA256SUMS is not signed") {
		t.Fatalf("no reason: %q", tt.Texts())
	}
}

// What the Hub cannot do by itself, it says; a Hub before 0.0.6 cannot be
// updated from here at all.
func TestUpdateTheHubManual(t *testing.T) {
	info := nui.HubUpdateInfo{Current: "0.0.5", Latest: "0.0.6", Available: true, Manual: "Someone at the Hub updates Paddock with the package manager that installed it."}
	_, tt := updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: "0.0.5"}, info, "0.0.6")
	if !tt.HasText("package manager") || tt.HasText("Update Studio Mac") {
		t.Fatalf("manual: %q", tt.Texts())
	}
	_, tt = updApp(t, versionedHub{Mock: client.NewMock(false), perm: "full", hubRel: ""}, info, "0.0.6")
	if !tt.HasText("Studio Mac is too old to update from here") || !tt.HasText("Older than this machine") || tt.HasText("Update Studio Mac") {
		t.Fatalf("pre-0.0.6 Hub: %q", tt.Texts())
	}
}
