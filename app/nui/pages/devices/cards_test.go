package devices

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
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

func cardsApp(t *testing.T) (*[]string, *ui.Tester) {
	t.Helper()
	asked := &[]string{}
	a, _ := nuitest.App(t, reconnects{everyState{sample.New(false)}, asked}, "en", "/devices?area=machines")
	return asked, nuitest.Window(t, a.View, 1440, 1100)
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

// The cards line up (the owner, 0.0.27): what a card says has one left
// edge, its name's; and the words of a card with Reconnect are no lower
// than those of the cards beside it.
func TestMachineCardsLineUp(t *testing.T) {
	_, tt := cardsApp(t)
	at := func(what string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(what)
		if !ok {
			t.Fatalf("no %q: %q", what, tt.Texts())
		}
		return r
	}
	name, offline := at("gpu-workstation"), at("Last seen 3h ago")
	if d := name.X - offline.X; d > .5 || d < -.5 {
		t.Errorf("the name starts at %v, when it was last seen at %v", name.X, offline.X)
	}
	running := at("2 conversations running") // build-server's, beside it
	if d := running.Y - offline.Y; d > .5 || d < -.5 {
		t.Errorf("words at %v beside words at %v", running.Y, offline.Y)
	}
	img := tt.Image() // its icon is beside the name, not halfway down the card
	dark := 0
	for y := name.Y; y < name.Y+18; y++ {
		for x := name.X - 28; x < name.X-8; x++ {
			if img.RGBAAt(int(x), int(y)).G < 128 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Error("no icon beside the name")
	}
	server := at("build-server")
	if d := server.X - running.X; d > .5 || d < -.5 {
		t.Errorf("the name starts at %v, what runs at %v", server.X, running.X)
	}
}

// The cards of a row are as tall as its tallest: the offline machine's,
// which says less, ends where the one beside it does.
func TestMachineCardsEqualHeight(t *testing.T) {
	a, _ := nuitest.App(t, everyState{sample.New(false)}, "en", "/devices")
	tt := nuitest.Window(t, a.View, 1440, 1100, ui.TesterOptions{Dark: true}) // the card stands apart from the page
	tall, ok := onCard(t, tt, "build-server", "Show details")
	short, ok2 := onCard(t, tt, "gpu-workstation", "Reconnect")
	if !ok || !ok2 || short.Y+short.H+10 > tall.Y+tall.H {
		t.Fatalf("not a taller card beside a shorter: %v %v", tall, short)
	}
	// Down a column of each card with nothing drawn in it, the color
	// changes at the card's bottom edge.
	img := tt.Image()
	edge := func(x, from float32) int {
		bg := img.RGBAAt(int(x), int(from))
		for y := int(from); y < int(from)+80; y++ {
			c := img.RGBAAt(int(x), y)
			if d := int(c.G) - int(bg.G); d > 6 || d < -6 {
				return y
			}
		}
		return -1
	}
	y := tall.Y + tall.H + 3
	if x, z := edge(tall.X+60, y), edge(short.X-60, y); x < 0 || x != z {
		t.Errorf("the cards end at %d and %d", x, z)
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
	nuitest.Click(t, tt, "12 in all")
	nuitest.Settle(tt)
	for _, s := range []string{"Factory Droid", "Codewhale", "2.0.41", "Paddock 0.0.5", "Background service 0.3.0", "Address studio"} {
		if !tt.HasText(s) {
			t.Fatalf("unfolded: no %q: %q", s, tt.Texts())
		}
	}
	nuitest.Click(t, tt, "12 in all")
	nuitest.Settle(tt)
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
	nuitest.Click(t, tt, "12 in all")
	nuitest.Settle(tt)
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
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	nuitest.Settle(tt)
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
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	nuitest.Settle(tt)
	if !slices.Equal(*asked, []string{"render"}) {
		t.Fatalf("reconnected %q", *asked)
	}
}

// menuItems are the items of the menu open.
func menuItems(tt *ui.Tester) []string {
	var out []string
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleMenuItem {
			out = append(out, x.Name)
		}
	}
	return out
}

// The "⋯" at a card's top right gives the same menu as a right click on
// the card.
func TestMachineMenuSameAsRightClick(t *testing.T) {
	_, tt := cardsApp(t)
	for _, mach := range []string{"build-server", "gpu-workstation", "render"} {
		if err := tt.RightClick(mach); err != nil {
			t.Fatal(err)
		}
		nuitest.Settle(tt)
		right := menuItems(tt)
		tt.Key(0, ui.KeyEscape)
		nuitest.Settle(tt)
		r, ok := onCard(t, tt, mach, "More")
		if !ok {
			t.Fatalf("no ⋯ on %s", mach)
		}
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		nuitest.Settle(tt)
		more := menuItems(tt)
		tt.Key(0, ui.KeyEscape)
		nuitest.Settle(tt)
		if len(right) == 0 || !slices.Equal(right, more) {
			t.Fatalf("%s: right click %q, ⋯ %q", mach, right, more)
		}
		if !slices.Contains(more, "Rename…") {
			t.Fatalf("%s: menu %q", mach, more)
		}
	}
}

// A card stays as it is while its machine's numbers move: a read with
// nothing new makes nothing.
func TestMachineCardsKept(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/devices")
	tt := nuitest.Window(t, a.View, 1440, 1100)
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
}
