package devices

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

// nodeBackend is the sample's backend with this computer's switch: it
// comes online as "my-desk" when turned on.
type nodeBackend struct {
	*nui.SourceBackend
	offered bool
	st      nui.NodeState
	calls   []bool
}

func (b *nodeBackend) ThisNodeState() nui.NodeState {
	st := b.st
	st.Offered = b.offered
	return st
}

func (b *nodeBackend) SetThisNode(on bool) error {
	b.calls = append(b.calls, on)
	if on {
		b.st = nui.NodeState{On: true, Status: "online", Name: "my-desk"}
	} else {
		b.st = nui.NodeState{}
	}
	return nil
}

// hubSample is the sample as another computer's Hub, with conversations
// running on this computer (as the Hub calls it) when busy.
type hubSample struct {
	*sample.Mock
	busy bool
	perm string
}

func (h hubSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Source, cp.Here = "hub", "my-desk.local"
		if h.perm != "" {
			cp.Hub.Perm = h.perm
		}
		if h.busy {
			cp.Agents = append([]client.Agent(nil), w.Agents...)
			cp.Agents[0].Device, cp.Agents[0].Status = "my-desk", client.StatusRunning
			cp.Agents[1].Device, cp.Agents[1].Status = "my-desk", client.StatusWaiting
		}
		w = &cp
	}
	return w, err
}

// plain is the platform the tests run on.
var plain = nui.Platform{Sample: true, ShellVersion: "test"}

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// appOn is an App on b, in English, at start, in a window.
func appOn(t *testing.T, b nui.Backend, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	nuitest.SetLang(t, "en")
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, nuitest.Window(t, a.View, 1440, 1400)
}

func nodeApp(t *testing.T, src client.Source, offered bool) (*nui.App, *nodeBackend, *ui.Tester) {
	t.Helper()
	b := &nodeBackend{SourceBackend: nui.NewSourceBackend(src, plain), offered: offered}
	a, tt := appOn(t, b, "/devices")
	return a, b, tt
}

// On, its state, and off after the conversations running here are named.
func TestThisComputerSwitch(t *testing.T) {
	src := &hubSample{Mock: sample.New(false)}
	a, b, tt := nodeApp(t, src, true)
	if !tt.HasText("Also run agents on this machine") {
		t.Fatalf("no switch: %q", tt.Texts())
	}
	// What the switch means is the title's hover tip, not a line under it
	// (SPEC §11.3).
	if tt.HasText("Studio Mac can start agents here too") {
		t.Fatalf("the explanation is still a line under the title: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Run agents here")
	nuitest.Settle(tt)
	if len(b.calls) != 1 || !b.calls[0] {
		t.Fatalf("calls %v", b.calls)
	}
	if !tt.HasText(`Online as "my-desk"`) {
		t.Fatalf("no state: %q", tt.Texts())
	}

	// Off: two conversations run here; they are named first.
	src.busy = true
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Run agents here")
	nuitest.Settle(tt)
	if len(b.calls) != 1 {
		t.Fatalf("turned off without asking: %v", b.calls)
	}
	if !tt.HasText("2 conversations running here will stop.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Stop")
	nuitest.Settle(tt)
	if len(b.calls) != 2 || b.calls[1] {
		t.Fatalf("calls %v", b.calls)
	}
	if tt.HasText(`Online as "my-desk"`) {
		t.Fatalf("still online: %q", tt.Texts())
	}
}

// Not offered (an older Hub, one that takes no machines, a device short
// of full permission): no switch.
func TestThisComputerSwitchHidden(t *testing.T) {
	_, _, tt := nodeApp(t, &hubSample{Mock: sample.New(false)}, false)
	if tt.HasText("Also run agents on this machine") {
		t.Fatalf("a switch the Hub cannot take: %q", tt.Texts())
	}
	// Nor for a device that may only approve.
	_, _, tt = nodeApp(t, &hubSample{Mock: sample.New(false), perm: "approve"}, true)
	if tt.HasText("Also run agents on this machine") {
		t.Fatalf("a switch without full permission: %q", tt.Texts())
	}
	// Nor with this computer as the source.
	_, _, tt = nodeApp(t, sample.New(false), true)
	if tt.HasText("Also run agents on this machine") {
		t.Fatalf("a switch without a remote Hub: %q", tt.Texts())
	}
}

// linkDown is the sample as another machine's Hub that this machine no
// longer reaches.
type linkDown struct{ hubSample }

func (h linkDown) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := h.hubSample.Workspace(ctx)
	if w != nil {
		w.Hub.Online, w.Hub.Link = false, "offline"
	}
	return w, err
}

// Joined, running no agents: this machine's card is its name with the
// "This machine" tag; its light is lit while it reaches the Hub, and not
// once it does not.
func TestJoinedCardLight(t *testing.T) {
	_, _, tt := nodeApp(t, &hubSample{Mock: sample.New(false)}, false)
	for _, s := range []string{"my-desk", "This machine", "Connected only", "Connected"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("my-desk.local") || tt.HasText("Not connected") {
		t.Fatalf("%q", tt.Texts())
	}
	w := &client.Workspace{Hub: client.HubInfo{Online: true, Link: "lan"}}
	if s, _ := joinedStatus(w, nui.NodeState{}); s != nui.ToneOK {
		t.Fatalf("reaching the Hub, unlit: %v", s)
	}
	_, _, tt = nodeApp(t, linkDown{hubSample{Mock: sample.New(false)}}, false)
	if !tt.HasText("Not connected") {
		t.Fatalf("link down: %q", tt.Texts())
	}
	w.Hub.Online, w.Hub.Link = false, "offline"
	if s, _ := joinedStatus(w, nui.NodeState{}); s == nui.ToneOK {
		t.Fatal("lit with the Hub out of reach")
	}
}

// This machine's card's Set as Hub asks first (the one place for it:
// Settings › Data no longer has it).
func TestSetAsHubAsks(t *testing.T) {
	_, _, tt := nodeApp(t, &hubSample{Mock: sample.New(false)}, false)
	if !tt.HasText("Set as Hub") || tt.HasText("Make this machine the Hub again") {
		t.Fatalf("%q", tt.Texts())
	}
	nuitest.Click(t, tt, "Set as Hub")
	nuitest.Settle(tt)
	if !tt.HasText("Set this machine as the Hub?") {
		t.Fatalf("not asked: %q", tt.Texts())
	}
}

// This machine as the Hub: one card, its name with both tags.
func TestHubCardBothTags(t *testing.T) {
	_, _, tt := nodeApp(t, sample.New(false), false)
	texts := tt.Texts()
	for i, s := range texts {
		if s == "Studio Mac" && i+2 < len(texts) && texts[i+1] == "Hub" && texts[i+2] == "This machine" {
			return
		}
	}
	t.Fatalf("no name, Hub, This machine: %q", texts)
}
