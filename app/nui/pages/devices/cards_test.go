package devices

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// reconnects is the sample in every state, counting the machines asked to
// reconnect.
type reconnects struct {
	everyState
	asked *[]string
}

func (r reconnects) ReconnectNode(ctx context.Context, name string) error {
	*r.asked = append(*r.asked, name)
	return nil
}

func cardsApp(t *testing.T, dark ...bool) (*[]string, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	asked := &[]string{}
	b := nui.NewSourceBackend(reconnects{everyState{sample.New(false)}, asked}, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices?area=machines", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTesterWith(a.View, 1440, 1100, ui.TesterOptions{Dark: len(dark) > 0 && dark[0]})
	for range 3 {
		tt.Frame()
	}
	return asked, tt
}

// onCard is the element named name on the card of the machine whose name
// shows at mach: in its column, below its name, above the next row's.
func onCard(t *testing.T, tt *ui.Tester, mach, name string) (ui.Rect, bool) {
	t.Helper()
	m, ok := tt.Find(mach)
	if !ok {
		t.Fatalf("no card %q: %q", mach, tt.Texts())
	}
	for _, x := range tt.AccessAll() {
		b := x.Bounds
		if x.Name == name && b.X+b.W > m.X-40 && b.X < m.X+360 && b.Y >= m.Y-12 && b.Y < m.Y+110 {
			return b, true
		}
	}
	return ui.Rect{}, false
}

// near: two colors within a few levels of each other.
func near(a, b [4]uint8) bool {
	for i := range 3 {
		if d := int(a[i]) - int(b[i]); d > 6 || d < -6 {
			return false
		}
	}
	return true
}

// Each card is as tall as what it says: the offline machine's card, beside
// a taller one, has its bottom edge just under its own last row, not at
// the bottom of its row of cards.
func TestMachineCardsOwnHeight(t *testing.T) {
	_, tt := cardsApp(t, true) // dark: the card stands apart from the page
	tall, ok := onCard(t, tt, "build-server", "Show details")
	if !ok {
		t.Fatalf("no programs row on build-server: %q", tt.Texts())
	}
	short, ok := onCard(t, tt, "gpu-workstation", "Reconnect")
	if !ok {
		t.Fatalf("no Reconnect on the offline card: %q", tt.Texts())
	}
	if short.Y+short.H+20 > tall.Y+tall.H {
		t.Fatalf("the cards' contents are about as tall: %v %v", short, tall)
	}
	img := tt.Image()
	px := func(x, y float32) [4]uint8 {
		c := img.RGBAAt(int(x), int(y))
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	// Down from the offline card's last row to its bottom edge.
	x, top := short.X-80, short.Y+short.H+2
	bg := px(x, top)
	edge := float32(-1)
	for y := top; y < tall.Y+tall.H+40; y++ {
		if !near(px(x, y), bg) {
			edge = y
			break
		}
	}
	if edge < 0 || edge-top > 24 {
		t.Fatalf("the offline card's edge is %v under its last row (at %v); the taller card's last row ends at %v", edge-top, top, tall.Y+tall.H)
	}
}

// The programs show as one row of marks, "+N" past six and how many in
// all; a click shows their names and versions with the machine's in a
// popover, and a second click closes it.
func TestMachineCardProgramsUnfold(t *testing.T) {
	_, tt := cardsApp(t)
	for _, s := range []string{"+6", "12 in all", "3 in all"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Factory Droid") || tt.HasText("Paddock 0.0.5") {
		t.Fatalf("folded card shows past the row: %q", tt.Texts())
	}
	if err := tt.Click("12 in all"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"Factory Droid", "Codewhale", "2.0.41", "Paddock 0.0.5", "Background service 0.3.0", "Address studio"} {
		if !tt.HasText(s) {
			t.Fatalf("unfolded: no %q: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("12 in all"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Factory Droid") {
		t.Fatal("does not fold again")
	}
}

// The details float by the programs row (SPEC §0.3): the cards of the
// next row stay where they were.
func TestMachineCardDetailsFloat(t *testing.T) {
	_, tt := cardsApp(t)
	before := map[string]ui.Rect{}
	for _, n := range []string{"lab-box", "old-mini", "render"} {
		r, ok := tt.Find(n)
		if !ok {
			t.Fatalf("no card %q: %q", n, tt.Texts())
		}
		before[n] = r
	}
	if err := tt.Click("12 in all"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Factory Droid") {
		t.Fatalf("details not shown: %q", tt.Texts())
	}
	for n, b := range before {
		if r, _ := tt.Find(n); r.Y != b.Y {
			t.Fatalf("%q moved from %v to %v when the details opened", n, b.Y, r.Y)
		}
	}
}

// An offline machine says when it was last seen and offers Reconnect; its
// internal build is not on the card.
func TestOfflineMachineCard(t *testing.T) {
	asked, tt := cardsApp(t)
	if !tt.HasText("Last seen 3h ago") {
		t.Fatalf("no last seen: %q", tt.Texts())
	}
	if tt.HasText("agentd") || tt.HasText("0.2.9") {
		t.Fatalf("an internal version on a card: %q", tt.Texts())
	}
	r, ok := onCard(t, tt, "gpu-workstation", "Reconnect")
	if !ok {
		t.Fatalf("no Reconnect on the offline card: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	if !slices.Contains(*asked, "gpu-workstation") {
		t.Fatalf("reconnected %q", *asked)
	}
	// Online machines have no Reconnect of their own (it is in the menu).
	if _, ok := onCard(t, tt, "build-server", "Reconnect"); ok {
		t.Fatal("Reconnect on an online card")
	}
}

// A machine older than the Hub has an Update available tag on its first
// line; a click reconnects it, which updates it.
func TestOutdatedMachineTag(t *testing.T) {
	asked, tt := cardsApp(t)
	r, ok := onCard(t, tt, "render", "Update available")
	if !ok {
		t.Fatalf("no tag on the older machine: %q", tt.Texts())
	}
	if m, _ := tt.Find("render"); r.Y > m.Y+m.H {
		t.Fatalf("the tag is not on the name's line: %v, name %v", r, m)
	}
	if _, ok := onCard(t, tt, "build-server", "Update available"); ok {
		t.Fatal("a tag on a machine as new as the Hub")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	if !slices.Equal(*asked, []string{"render"}) {
		t.Fatalf("reconnected %q", *asked)
	}
}

// The "⋯" at a card's top right gives the same menu as a right click on
// the card.
func TestMachineMenuSameAsRightClick(t *testing.T) {
	_, tt := cardsApp(t)
	for _, mach := range []string{"build-server", "gpu-workstation", "render"} {
		if err := tt.RightClick(mach); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		right := tt.Menu()
		tt.CloseMenu()
		tt.Frame()
		r, ok := onCard(t, tt, mach, "More")
		if !ok {
			t.Fatalf("no ⋯ on %s", mach)
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		more := tt.Menu()
		tt.CloseMenu()
		tt.Frame()
		if len(right) == 0 || !slices.Equal(right, more) {
			t.Fatalf("%s: right click %q, ⋯ %q", mach, right, more)
		}
		if !slices.Contains(more, "Rename…") {
			t.Fatalf("%s: menu %q", mach, more)
		}
	}
}
