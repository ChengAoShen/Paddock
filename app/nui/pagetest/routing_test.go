//go:build !js

package pagetest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The Routing & groups page over the sample workspace: the flow, the
// automatic groups, the group editor, export and import.

func routingApp(t *testing.T, phone bool) (*nui.App, *resSource, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	a, src := newResApp(t, "/routing", nui.Platform{Phone: phone})
	view := a.View
	w, h := 1440, 900
	if phone {
		view, w, h = a.PhoneView("/routing"), 393, 852
	}
	tt := ui.NewTester(view, float32(w), float32(h))
	tt.Frame()
	settle(tt)
	return a, src, tt
}

func routingHas(t *testing.T, tt *ui.Tester, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

func TestRoutingFlowDesktop(t *testing.T) {
	a, _, tt := routingApp(t, false)
	routingHas(t, tt, "Where requests go", "Who asks", "Asked for", "Model", "Account",
		"Backend", "group/auto", "claude-opus-5-5", "Claude Max", "Kimi Code", "Automatic")
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "requests") {
		t.Errorf("no numbers: %q", tt.Texts())
	}
	// The resting account says when it is back.
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "Used up · resets") {
		t.Errorf("no used up account: %q", tt.Texts())
	}
	// Hovering a box shows its numbers and its last decisions.
	r, ok := tt.Find("group/auto")
	if !ok {
		t.Fatal("no group/auto")
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	settle(tt)
	routingHas(t, tt, "Last decisions")
	// Clicking a conversation opens it; an account, its card.
	if err := tt.Click("Backend"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := a.Router.Path(); got != "/session/a-backend" {
		t.Errorf("clicked a conversation: %s", got)
	}
	a.Router.Push("/routing")
	settle(tt)
	tt.MoveTo(ui.Point{X: 5, Y: 5})
	settle(tt)
	kimi := countText(tt, "Kimi Code")
	if err := tt.Click("Kimi Code"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if got := a.Router.Path(); got != "/routing" {
		t.Errorf("clicked an account: %s", got)
	}
	// Its details float by its box: its name again, over the page.
	if n := countText(tt, "Kimi Code"); n < kimi+1 {
		t.Errorf("clicking an account showed no details: %d \"Kimi Code\" before, %d after", kimi, n)
	}

}

func TestRoutingFlowWindowsAndEmpty(t *testing.T) {
	_, src, tt := routingApp(t, false)
	if err := tt.Click("Today"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Backend")
	// No traffic: the flow from the setup alone, never blank.
	src.Mock.ClearFlow()
	settle(tt)
	routingHas(t, tt, "Nothing routed yet. The lines show where requests would go.", "Claude Code", "auto", "Claude Max")
}

func TestRoutingFlowPhone(t *testing.T) {
	_, _, tt := routingApp(t, true)
	routingHas(t, tt, "Routing", "Where requests go")
	if tt.HasText("Who asks") {
		t.Error("phone flow should be a summary")
	}
}

func TestRoutingAutomaticGroupsCustomiseReset(t *testing.T) {
	_, src, tt := routingApp(t, false)
	tt.Resize(1440, 2700)
	settle(tt)
	routingHas(t, tt, "auto", "best", "balanced", "fast", "Picks a model by how hard the request is",
		"Always the strongest model you have")
	if tt.HasText("Reset to automatic") || tt.HasText("Customised") {
		t.Error("nothing is customised yet")
	}
	// The row opens the drawer at the pins, automatic unless set.
	if err := tt.Click("Open auto"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Pin a tier to a model; the others stay automatic", "Customise a copy")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	// Pinned (as the pin editor saves it), then reset.
	ctx := context.Background()
	if err := src.Mock.PutGroup(ctx, client.Group{ID: "best", Models: []string{"codex/gpt-6.2-sol"}, Auto: true}, false); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Customised")
	if err := tt.Click("Open best"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Reset to automatic"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "group/best is automatic again")
	if tt.HasText("Customised") {
		t.Error("still customised after reset")
	}
}

func TestRoutingNewGroupFlow(t *testing.T) {
	_, src, tt := routingApp(t, false)
	tt.Resize(1440, 2700)
	settle(tt)
	if err := tt.Click("New group"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Name", "Kind", "Members", "By difficulty", "Which account goes first",
		"Uses the quota that renews soonest first, so none expires unused", "Spreads use so no quota runs out before it renews")
	// A taken name, then an automatic one, is refused before saving.
	if err := tt.Click("Group name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("cheap")
	settle(tt)
	routingHas(t, tt, "group/cheap already exists")
	for range 5 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("best")
	settle(tt)
	routingHas(t, tt, "best is an automatic group's name")
	for range 4 {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("docs")
	settle(tt)
	routingHas(t, tt, "Add at least one model")
	// A member, the In order strategy, saved.
	if err := tt.Click("Choose a model"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Type("claude/claude-sonnet-5-5")
	settle(tt)
	if err := tt.Click("Use claude/claude-sonnet-5-5"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("The first that works, in your order"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	w, _ := src.Mock.Workspace(context.Background())
	var made *client.Group
	for i, g := range w.Groups {
		if g.ID == "docs" {
			made = &w.Groups[i]
		}
	}
	if made == nil || made.Strategy != "order" || len(made.Models) != 1 || made.Models[0] != "claude/claude-sonnet-5-5" {
		t.Fatalf("made %+v", made)
	}
	routingHas(t, tt, "Saved group/docs", "docs")
	// Delete asks first; cheap, which long-context falls back to, is refused, then deleted anyway.
	if err := src.Mock.DeleteGroup(context.Background(), "coding", true); err != nil {
		t.Fatal(err)
	}
	if err := src.Mock.DeleteGroup(context.Background(), "docs", true); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Open cheap"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Delete group"); err != nil { // in the drawer
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Delete group/cheap?")
	if err := tt.Click("Delete group/cheap"); err != nil { // in the popover by the card's Delete
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Delete anyway")
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "group/long-context") {
		t.Error("the refusal does not say where it is used")
	}
	if err := tt.Click("Delete anyway"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Deleted group/cheap")
}

func TestRoutingImportPreview(t *testing.T) {
	_, _, tt := routingApp(t, false)
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("Import routing…"); err != nil {
		t.Fatalf("%v in %q", err, tt.Menu())
	}
	settle(tt)
	routingHas(t, tt, "Import routing", "Paste an exported routing file")
	if err := tt.Click(`{"paddock_routing": 1, …}`); err != nil {
		t.Fatal(err)
	}
	tt.Type(`{"paddock_routing":1,"failover":"quota","groups":[{"id":"docs","models":["nowhere/model-x","claude/claude-opus-5-5"]},{"id":"cheap","models":["deepseek/deepseek-v4-pro"]}]}`)
	if err := tt.Click("Preview"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Adds", "group/docs", "Replaces", "group/cheap", "Not in this pool: choose a model for each, or skip it",
		"nowhere/model-x", "Skip", "Switching accounts becomes Only when out of quota")
	if err := tt.Click("Import"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Routing imported", "Undo import")
	if err := tt.Click("Undo import"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	routingHas(t, tt, "Routing is back as it was")
}

func TestRoutingNoAccounts(t *testing.T) {
	_, src, tt := routingApp(t, false)
	for _, a := range []string{"codex", "claude", "copilot", "zhipu-coding", "minimax", "hunyuan", "kimi-code", "deepseek", "ollama"} {
		src.Mock.RemoveProvider(context.Background(), a)
	}
	// The source tells of each removal from a goroutine: on a busy machine
	// the last comes after the page has settled once.
	const none = "Add a subscription and requests are routed to it automatically."
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		settle(tt)
		if tt.HasText(none) || time.Now().After(end) {
			break
		}
	}
	routingHas(t, tt, none, "Add subscription")
	if tt.HasText("Where requests go") {
		t.Error("a flow with no accounts")
	}
}

// TestRoutingShots renders the page to PNGs: ROUTING_SHOTS=<dir>.
func TestRoutingShots(t *testing.T) {
	dir := os.Getenv("ROUTING_SHOTS")
	if dir == "" {
		t.Skip("ROUTING_SHOTS not set")
	}
	type shot struct {
		name        string
		h           int
		dark, phone bool
		lang        string
		do          func(a *nui.App, src *resSource, tt *ui.Tester)
	}
	hover := func(label string) func(a *nui.App, src *resSource, tt *ui.Tester) {
		return func(a *nui.App, src *resSource, tt *ui.Tester) {
			if r, ok := tt.Find(label); ok {
				tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			}
		}
	}
	shots := []shot{
		{name: "desktop-light"},
		{name: "desktop-full-light", h: 2700},
		{name: "desktop-full-dark", dark: true, h: 2700},
		{name: "desktop-dark", dark: true},
		{name: "desktop-zh-light", lang: "zh"},
		{name: "desktop-hover-light", do: hover("group/auto")},
		{name: "desktop-empty-dark", dark: true, do: func(a *nui.App, src *resSource, tt *ui.Tester) { src.Mock.ClearFlow() }},
		{name: "phone-light", phone: true},
		{name: "phone-dark", phone: true, dark: true},
	}
	for _, s := range shots {
		t.Run(s.name, func(t *testing.T) {
			a, src := newResApp(t, "/routing", nui.Platform{Phone: s.phone})
			lang := s.lang
			if lang == "" {
				lang = "en"
			}
			a.SaveSettings(func(st *nui.Settings) { st.Language = lang })
			view, w, h := a.View, 1440, 900
			if s.h > 0 {
				h = s.h
			}
			if s.phone {
				view, w, h = a.PhoneView("/routing"), 393, 852
			}
			tt := ui.NewTesterWith(view, float32(w), float32(h), ui.TesterOptions{Dark: s.dark})
			tt.SetScale(2)
			tt.Frame()
			settle(tt)
			if s.do != nil {
				s.do(a, src, tt)
				settle(tt)
			}
			nuitest.SavePNG(t, filepath.Join(dir, "routing-"+s.name+".png"), tt.Image())
		})
	}
}

// countText is how many texts of the last frame are s.
func countText(tt *ui.Tester, s string) int {
	n := 0
	for _, l := range tt.Texts() {
		if l == s {
			n++
		}
	}
	return n
}
