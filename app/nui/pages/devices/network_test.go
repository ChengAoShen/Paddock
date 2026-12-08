package devices

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// netBackend is nodeBackend that pairs with and switches to the Hubs the
// Set as Hub sheet sets up, and records the sources chosen.
type netBackend struct {
	nodeBackend
	joinErr  error
	joined   []string
	switched []string
	sources  []string
}

func (b *netBackend) JoinHub(offer string) (string, string, error) {
	if b.joinErr != nil {
		return "", "", b.joinErr
	}
	b.joined = append(b.joined, offer)
	return "hub-1", "gpu-box", nil
}

func (b *netBackend) SwitchToHub(id string, runAgents bool) error {
	b.switched = append(b.switched, id+map[bool]string{true: "+agents", false: ""}[runAgents])
	return nil
}

func (b *netBackend) SetSource(kind string) error {
	b.sources = append(b.sources, kind)
	return nil
}

func netApp(t *testing.T, src client.Source, offered bool) (*nui.App, *netBackend, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	thisSwitch = nodeSwitch{}
	b := &netBackend{nodeBackend: nodeBackend{SourceBackend: nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"}), offered: offered}}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1400)
	tt.Frame()
	tt.Frame()
	return a, b, tt
}

func frames(tt *ui.Tester) {
	for range 6 {
		tt.Frame()
	}
}

// One list of computers, this one first, and one Hub badge.
func TestComputersHubBadge(t *testing.T) {
	_, _, tt := netApp(t, client.NewMock(false), false)
	texts := tt.Texts()
	hubs, first := 0, -1
	for i, s := range texts {
		if s == "Hub" {
			hubs++
		}
		if s == "This machine" && first < 0 {
			first = i
		}
	}
	if !tt.HasText("Machines") || hubs != 1 || first < 0 {
		t.Fatalf("Computers %v, %d Hub badges, This computer at %d: %q", tt.HasText("Machines"), hubs, first, texts)
	}
	if tt.HasText("Computers that run agents") || tt.HasText("SSH node") {
		t.Fatalf("old words: %q", texts)
	}
	// this computer (the Hub) comes before the others
	if i := strings.Index(strings.Join(texts, "\n"), "build-server"); i < strings.Index(strings.Join(texts, "\n"), "This machine") {
		t.Fatalf("not first: %q", texts)
	}
}

// Set as Hub… from a computer's menu: the steps, the pairing, and
// the switch only once asked, this computer then running agents for it.
func TestMakeThisTheHub(t *testing.T) {
	a, b, tt := netApp(t, client.NewMock(false), false)
	if err := tt.RightClick("build-server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Set as Hub…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	frames(tt)
	for _, s := range []string{"Set build.tail1234.ts.net as the Hub", "What is on the current Hub stays there.", "How it works"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	// The explanations fold away; the warning stays.
	if tt.HasText("To switch back") || tt.HasText("becomes the Hub, where") {
		t.Fatalf("explanations not folded: %q", tt.Texts())
	}
	if err := tt.Click("How it works"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	for _, s := range []string{"build.tail1234.ts.net becomes the Hub, where new agents, conversations and subscriptions live.",
		"To switch back: Settings › Data › Source › This machine."} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Set it up"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if len(b.joined) != 1 || !strings.HasPrefix(b.joined[0], "paddock://pair?o=") {
		t.Fatalf("joined %v", b.joined)
	}
	if !tt.HasText("This machine is paired with gpu-box. Nothing has switched yet.") || len(b.switched) != 0 {
		t.Fatalf("switched before asked (%v): %q", b.switched, tt.Texts())
	}
	if err := tt.Click("Switch to it now"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if len(b.switched) != 1 || b.switched[0] != "hub-1+agents" {
		t.Fatalf("switched %v", b.switched)
	}
	_ = a
}

// A failure at any step says where and switches nothing.
func TestMakeThisTheHubFails(t *testing.T) {
	for _, step := range []string{"upload", "start", "pair", "join"} {
		t.Run(step, func(t *testing.T) {
			a, b, tt := netApp(t, client.NewMock(false), false)
			host := "fail-" + step
			if step == "join" {
				host = "box"
				b.joinErr = errors.New("the pairing code expired")
			}
			a.Router.Push("/devices?add=ssh")
			frames(tt)
			tt.Type(host)
			frames(tt)
			if err := tt.Click("Set as Hub…"); err != nil {
				t.Fatalf("%v: %q", err, tt.Texts())
			}
			frames(tt)
			if err := tt.Click("Set it up"); err != nil {
				t.Fatalf("%v: %q", err, tt.Texts())
			}
			frames(tt)
			if !tt.HasText("Failed") || !tt.HasText("Try again") {
				t.Fatalf("no failure: %q", tt.Texts())
			}
			if len(b.switched) != 0 || len(b.sources) != 0 || tt.HasText("Switch to it now") {
				t.Fatalf("switched %v %v", b.switched, b.sources)
			}
			if step != "join" && len(b.joined) != 0 {
				t.Fatalf("paired after a failed %s: %v", step, b.joined)
			}
		})
	}
}

// Joined to another computer's Hub: this computer's own row says what it
// does there, and Set as Hub makes it the Hub, leaving that network
// first.
func TestThisComputerRow(t *testing.T) {
	src := &hubSample{Mock: client.NewMock(false)}
	_, b, tt := netApp(t, src, true)
	if !tt.HasText("my-desk") || !tt.HasText("Connected only") || tt.HasText("Set as Hub…") {
		t.Fatalf("row: %q", tt.Texts())
	}
	if err := tt.Click("Run agents here"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !tt.HasText("Runs agents for Studio Mac") {
		t.Fatalf("row when on: %q", tt.Texts())
	}
	if err := tt.Click("Set as Hub"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !tt.HasText("This machine leaves Studio Mac's network. Conversations and subscriptions on Studio Mac stay there.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if err := tt.Click("Use this machine"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if len(b.calls) != 2 || b.calls[1] || len(b.sources) != 1 || b.sources[0] != "live" {
		t.Fatalf("calls %v, sources %v", b.calls, b.sources)
	}
}
