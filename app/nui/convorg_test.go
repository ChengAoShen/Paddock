package nui_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// sideTexts are the sidebar's texts, from its places to its machines.
func sideTexts(tt *ui.Tester) []string {
	ts := tt.Texts()
	i := slices.Index(ts, "Main navigation")
	if i < 0 {
		return nil
	}
	ts = ts[i:]
	if j := slices.Index(ts, "Machines"); j >= 0 {
		ts = ts[:j]
	}
	return ts
}

// paletteTexts are the texts of ⌘K's panel (drawn last).
func paletteTexts(tt *ui.Tester) []string {
	ts := tt.Texts()
	i := slices.Index(ts, "⌘K")
	return ts[i+1:]
}

func has(ts []string, s string) bool { return slices.Contains(ts, s) }

// The tree's filter narrows it to the rows that hold what is typed (a
// name, a program, a state word), with the rows above them open; Escape
// clears it and the tree is as before.
func TestTreeFilter(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := tester(t, a.View, 1440, 1400)
	for range 3 {
		tt.Frame()
	}
	if s := sideTexts(tt); !has(s, "Research") || has(s, "Pricing C") {
		t.Fatalf("the tree before: %q", s)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Frame()
	tt.Type("kimi")
	for range 2 {
		tt.Frame()
	}
	s := sideTexts(tt)
	if !has(s, "Pricing C") || !has(s, "Pricing page: three variants, pick the best") {
		t.Fatalf("the match or its team is not shown: %q", s)
	}
	for _, x := range []string{"Research", "Backend", "Passkey sign-in for the web app", "Pricing B"} {
		if has(s, x) {
			t.Errorf("%q kept by the filter kimi: %q", x, s)
		}
	}
	tt.Key(0, ui.KeyEscape)
	for range 2 {
		tt.Frame()
	}
	if s := sideTexts(tt); !has(s, "Research") || has(s, "Pricing C") {
		t.Fatalf("Escape did not clear the filter: %q", s)
	}

	// A state word: the agents waiting for the person, and their team.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Frame()
	tt.Type("waiting")
	for range 2 {
		tt.Frame()
	}
	s = sideTexts(tt)
	if !has(s, "Sign-in page") || !has(s, "Backend") || has(s, "Research") || has(s, "Security review") {
		t.Fatalf("the state word did not filter: %q", s)
	}
	tt.Type("zzz")
	tt.Frame()
	if s := sideTexts(tt); !has(s, "Nothing matches “waitingzzz”") {
		t.Fatalf("no word for nothing found: %q", s)
	}
}

// movedOn is the sample, later: every agent's time moved, the projects
// listed in another order.
type movedOn struct {
	*sample.Mock
	moved bool
}

func (m *movedOn) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := m.Mock.Workspace(ctx)
	if w == nil || !m.moved {
		return w, err
	}
	c := *w
	c.Agents, c.Projects = slices.Clone(w.Agents), slices.Clone(w.Projects)
	for i := range c.Agents {
		c.Agents[i].Updated = c.Agents[i].Updated.Add(-time.Duration(i) * time.Hour)
	}
	slices.Reverse(c.Projects)
	return &c, err
}

// The teams in a project: the one needing the person first; time moving
// on, and the Hub listing the projects in another order, move nothing.
func TestTreeOrderIsStable(t *testing.T) {
	nui.SetLang("en")
	src := &movedOn{Mock: sample.New(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true})
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := tester(t, a.View, 1440, 1400)
	order := func() []string {
		var out []string
		for _, s := range sideTexts(tt) {
			switch s {
			case "Paddock", "Research", "Platform",
				"Passkey sign-in for the web app", "Pricing page: three variants, pick the best",
				"Fix the flaky quota polling test", "Document the pool's quota windows":
				if !slices.Contains(out, s) {
					out = append(out, s)
				}
			}
		}
		return out
	}
	before := order()
	if len(before) < 6 || before[0] != "Paddock" ||
		slices.Index(before, "Passkey sign-in for the web app") > slices.Index(before, "Pricing page: three variants, pick the best") {
		t.Fatalf("the order at first: %q", before)
	}
	src.moved = true
	a.Refresh()
	frames(tt, 2)
	if got := order(); !slices.Equal(got, before) {
		t.Fatalf("the order moved with time alone:\n%q\n%q", before, got)
	}
}

// The path's parts list who is around: the project its teams, the task its
// team as a tree, the agent the ones beside and under it; a row opens its
// conversation.
func TestCrumbLists(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/session/a-backend")
	tt := tester(t, a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	open := func(label string) []string {
		t.Helper()
		before := len(tt.Texts())
		if err := tt.Click("Show who is around " + label); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			tt.Frame()
		}
		return tt.Texts()[before:]
	}
	if got := open("Paddock"); !has(got, "Teams") || !has(got, "Show on the team board") || !has(got, "Passkey sign-in for the web app") {
		t.Fatalf("the project's list: %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := open("Passkey sign-in for the web app"); !has(got, "Security review") || !has(got, "Explore") || !has(got, "Coordinator") {
		t.Fatalf("the team's list: %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	got := open("Backend")
	if !has(got, "Beside it") || !has(got, "Sign-in page") || !has(got, "Add an agent under it…") {
		t.Fatalf("the agent's list: %q", got)
	}
	if err := tt.Click("Sign-in page"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if got := a.Router.Path(); got != "/session/a-frontend" {
		t.Fatalf("went to %q", got)
	}
}

// ⌘K's scopes: "#" lists only projects, "@" only agents (sub-agents too),
// ">" only actions; plain search is as before.
func TestPaletteScopes(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("#")
	tt.Frame()
	if p := paletteTexts(tt); !has(p, "Research") || has(p, "Actions") || has(p, "Conversations") || has(p, "Recent") {
		t.Fatalf("# lists more than projects: %q", p)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Type("@expl")
	tt.Frame()
	if p := paletteTexts(tt); !has(p, "Sub-agents") || has(p, "Projects") || has(p, "Actions") {
		t.Fatalf("@ is not the agents: %q", p)
	}
	for range len("@expl") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type(">new")
	tt.Frame()
	if p := paletteTexts(tt); !has(p, "New…") || has(p, "Go to") || has(p, "Conversations") {
		t.Fatalf("> is not the actions: %q", p)
	}
	for range len(">new") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Type("Research")
	tt.Frame()
	if p := paletteTexts(tt); !has(p, "Projects") || !has(p, "Go to") && !has(p, "Tasks") {
		t.Fatalf("plain search changed: %q", p)
	}
}

// What needs the person is one number: a project's row counts its own as
// the board's badge counts them all, the folded Projects head says the
// same as the badge. The tree's last row opens every conversation.
func TestSidebarCountsOneWay(t *testing.T) {
	a, _, _ := handedOffApp(t, "/settings")
	tt := tester(t, a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	w := a.Workspace()
	all, sum, s := client.NeedsYouOf(w), 0, sideTexts(tt)
	for _, p := range w.Projects {
		var scope []client.Agent
		for _, ag := range w.Agents {
			if nui.ProjectOf(w, ag) == p.ID {
				scope = append(scope, ag)
			}
		}
		n := client.NeedsYouIn(w, scope)
		sum += n
		if i := slices.Index(s, p.Name); n > 0 && (i < 0 || !slices.Contains(s[i:min(i+4, len(s))], strconv.Itoa(n))) {
			t.Errorf("%s does not say %d: %q", p.Name, n, s)
		}
	}
	if sum == 0 || sum > all {
		t.Errorf("the projects count %d, the board %d", sum, all)
	}
	if slices.Contains(s, "Conversations") || !slices.Contains(s, "All conversations") {
		t.Fatalf("the sidebar has a Conversations entry, or no way to all of them: %q", s)
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s = sideTexts(tt)
	if i := slices.Index(s, "Projects"); i < 0 || !slices.Contains(s[i:], strconv.Itoa(all)) {
		t.Fatalf("the folded projects do not say %d: %q", all, s)
	}
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("All conversations"); err != nil {
		t.Fatal(err)
	}
	if p := a.Router.Path(); p != "/sessions" {
		t.Errorf("All conversations opened %s", p)
	}
}
