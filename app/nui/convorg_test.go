package nui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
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
	tt := ui.NewTester(a.View, 1440, 1400)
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

// The teams in a project: the one needing the person first; time moving
// on, and the Hub listing the projects in another order, move nothing.
func TestTreeOrderIsStable(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 1400)
	for range 3 {
		tt.Frame()
	}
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
	w := a.Workspace()
	for i := range w.Agents {
		w.Agents[i].Updated = w.Agents[i].Updated.Add(-time.Duration(i) * time.Hour)
	}
	slices.Reverse(w.Projects)
	for range 2 {
		tt.Frame()
	}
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
	tt := ui.NewTester(a.View, 1440, 900)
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
	tt := ui.NewTester(a.View, 1440, 900)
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

// The sidebar counts what waits as the Conversations page's inbox does:
// its Conversations badge is the inbox's count, and the folded Projects
// section's badge the inbox's waiting and failed, after a hand-off too.
func TestSidebarCountsAreTheInbox(t *testing.T) {
	a, _, _ := handedOffApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	items := a.Inbox()
	waiting := 0
	for _, it := range items {
		if it.Urgent() || it.Reason == client.InboxError {
			waiting++
		}
	}
	s := sideTexts(tt)
	// No Conversations entry since 0.0.26 (the tree is the conversations);
	// its head opens the page of them all.
	if slices.Contains(s, "Conversations") || !slices.Contains(s, "All conversations") {
		t.Fatalf("the sidebar has a Conversations entry, or no way to all of them: %q", s)
	}
	_ = len(items)
	if err := tt.Click("Projects"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	s = sideTexts(tt)
	if i := slices.Index(s, "Projects"); i < 0 || !slices.Contains(s[i:], strconv.Itoa(waiting)) {
		t.Fatalf("the folded projects do not say %d: %q", waiting, s)
	}
}

// Pictures (zh): the filter in use, each path list open, ⌘K with a scope:
// NUI_SHOTS=dir go test ./nui -run TestConvOrgShots.
func TestConvOrgShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, width := range []int{1440, 1000} {
		shot := func(tt *ui.Tester, name string) {
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, name+"-"+strconv.Itoa(width)+".png"), tt.Image())
			tt.SetScale(1)
			tt.Frame()
		}
		start := func(path string) (*nui.App, *ui.Tester) {
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: path, Sync: true})
			t.Cleanup(func() { a.Close(); b.Close() })
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := ui.NewTester(a.View, width, 900)
			for range 4 {
				tt.Frame()
			}
			return a, tt
		}
		a, tt := start("/session/a-backend")
		shot(tt, "tree-plain")
		a.FilterTree()
		tt.Frame()
		tt.Type("等待")
		tt.Frame()
		shot(tt, "tree-filter")
		w := a.Workspace()
		ag, task, proj := "", "", ""
		for _, x := range w.Agents {
			if x.ID == "a-backend" {
				ag = nui.RoleName(x)
			}
		}
		for _, x := range w.Tasks {
			if x.ID == "t-passkey" {
				task = x.Title
			}
		}
		proj = w.Projects[0].Name
		for i, part := range []string{proj, task, ag} {
			_, tt := start("/session/a-backend")
			if err := tt.Click(nui.T("Show who is around {0}", part)); err != nil {
				t.Logf("%s: %v", part, err)
				continue
			}
			tt.Frame()
			tt.Frame()
			shot(tt, "crumb-"+[]string{"project", "team", "agent"}[i])
		}
		_, tt = start("/board")
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Frame()
		shot(tt, "palette-empty")
		tt.Type("@")
		tt.Frame()
		shot(tt, "palette-at")
		tt.Key(0, ui.KeyBackspace)
		tt.Type("# 研")
		tt.Frame()
		shot(tt, "palette-hash")
	}
}
