package rules

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func newApp(t *testing.T, start string, phone bool) (*nui.App, *client.Mock) {
	t.Helper()
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	pending = nil
	src := client.NewMock(false)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, src
}

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

func rule(t *testing.T, m *client.Mock, id string) client.AutoRule {
	t.Helper()
	list, _ := m.AutoRules(context.Background())
	for _, r := range list {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no rule %s", id)
	return client.AutoRule{}
}

// The list says each rule's when · where · what, its last and next run;
// the recent runs open their conversation.
func TestRulesList(t *testing.T) {
	a, _ := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1400)
	frames(tt, 3)
	for _, s := range []string{"Rules", "Nightly dependency update", "Every day at 03:00  →  A new single agent in Paddock  →  Start a task",
		"CI fails on main", "PR #218 changes, until it is merged", "Backend finishes its work  →  Security review  →  Hand over the result",
		"Security review was busy with another turn", "Recent runs", "Open conversation", "Run now", "Edit", "Delete"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Open conversation"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if p := a.Router.Path(); p != "/session/a-watch-pr" {
		t.Fatalf("went to %s", p)
	}
}

// The switch turns a rule off and on; Run now records a run; Delete
// removes it.
func TestRulesActions(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1400)
	frames(tt, 3)
	if err := tt.Click("On: Nightly dependency update"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if r := rule(t, m, "ru-deps"); !r.Disabled {
		t.Fatal("the first rule is still on")
	}
	if err := tt.Click("Run now: Fix CI when main fails"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if r := rule(t, m, "ru-ci"); r.Runs != 3 {
		t.Fatalf("CI rule ran %d times", r.Runs)
	}
	if err := tt.Click("Delete: Keep main green"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if list, _ := m.AutoRules(context.Background()); len(list) != 4 || tt.HasText("Keep main green") {
		t.Fatalf("after delete: %d rules", len(list))
	}
}

// The editor makes a rule from its three parts and says what is missing.
func TestRulesEditor(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1600)
	frames(tt, 3)
	if err := tt.Click("＋ New rule"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Say what to do: the task or the goal.") {
		t.Fatalf("an empty rule does not say what is missing: %q", tt.Texts())
	}
	// Fill it in through the editor's state: a hand-off from Backend to
	// the security review when Backend finishes.
	e := editing(t)
	e.event, e.where = "done", "place"
	e.r.When.Place, e.r.Where.Place = "a-backend", "a-backend"
	e.r.What.Do = client.DoHandoff
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("An agent's finished work cannot go back to itself.") {
		t.Fatalf("a hand-off to itself was not refused: %q", tt.Texts())
	}
	e.r.Where.Place = "a-review"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	list, _ := m.AutoRules(context.Background())
	got := list[len(list)-1]
	if got.When.Kind != client.WhenDone || got.When.Place != "a-backend" || got.Where.Place != "a-review" || got.What.Do != client.DoHandoff {
		t.Fatalf("saved %+v", got)
	}
	// Editing a schedule shows it in words and keeps it.
	if err := tt.Click("Edit: Nightly dependency update"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if e := editing(t); e.mode != "daily" || e.at.Hour() != 3 || e.cron() != "0 3 * * *" {
		t.Fatalf("schedule read as %s %v → %s", e.mode, e.at, e.cron())
	}
}

// WHAT review offers the review sheet's WHAT and WHO; "a PR is opened →
// the branch reviewed by another agent" is saved with them, and running
// it puts a review card in the agent's conversation.
func TestRulesEditorReview(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 3)
	if err := tt.Click("＋ New rule"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	e := editing(t)
	e.event, e.where = "pr_opened", "place"
	e.r.Where.Place, e.r.What.Do = "a-backend", client.DoReview
	frames(tt, 2)
	for _, s := range []string{"Uncommitted changes", "Against a branch", "A commit", "Who"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the review rule's form", s)
		}
	}
	e.rvWhat, e.rvWho = client.ReviewBranch, "a-review"
	frames(tt, 2)
	if !tt.HasText("Base branch") {
		t.Error("no base branch for a review against a branch")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	list, _ := m.AutoRules(context.Background())
	got := list[len(list)-1]
	if rv := got.What.Review; got.What.Do != client.DoReview || rv == nil || rv.What != client.ReviewBranch || rv.Base != "main" || rv.By.Session != "a-review" {
		t.Fatalf("saved %+v %+v", got.What, got.What.Review)
	}
	before := len(sessionItems(t, m, "a-backend"))
	if err := m.RunAutoRule(context.Background(), got.ID); err != nil {
		t.Fatal(err)
	}
	items := sessionItems(t, m, "a-backend")
	if len(items) != before+1 || items[len(items)-1].Kind != "review" {
		t.Fatalf("no review card after running the rule: %d → %d", before, len(items))
	}
	// Read back into the editor as it was saved.
	if err := tt.Click("Edit: " + got.Name); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if e := editing(t); e.rvWhat != client.ReviewBranch || e.rvWho != "a-review" {
		t.Fatalf("read back %q %q", e.rvWhat, e.rvWho)
	}
}

func sessionItems(t *testing.T, m *client.Mock, id string) []client.Item {
	t.Helper()
	d, err := m.Session(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Items
}

// editing is the editor the page has open.
func editing(t *testing.T) *editor {
	t.Helper()
	if lastEditor == nil {
		t.Fatal("no editor open")
	}
	return lastEditor
}

// On a phone the list is one column: read, switch, run now; no editor.
func TestRulesPhone(t *testing.T) {
	a, _ := newApp(t, "/rules", true)
	tt := ui.NewTester(a.PhoneView("/rules"), 393, 2000)
	frames(tt, 4)
	for _, s := range []string{"Nightly dependency update", "Run now", "Recent runs"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the phone: %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"＋ New rule", "Edit", "Delete"} {
		if tt.HasText(s) {
			t.Errorf("%q on the phone", s)
		}
	}
}

// reviewRule is "a PR is opened → Backend's branch reviewed by a new Codex".
var reviewRule = client.AutoRule{When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"pr_opened"}}, Where: client.AutoWhere{Place: "a-backend"},
	What: client.AutoWhat{Do: client.DoReview, Text: "Look at the API changes first.",
		Review: &client.ReviewInput{What: client.ReviewBranch, Base: "main", By: client.ReviewBy{Program: "codex", Model: "gpt-5.5"}}}}

// TestShots renders the page to PNGs: RULES_SHOTS=<dir>.
func TestShots(t *testing.T) {
	dir := os.Getenv("RULES_SHOTS")
	if dir == "" {
		t.Skip("RULES_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
		edit  bool
		r     *client.AutoRule
	}{
		{"review-1440", 1440, 1500, false, true, &reviewRule},
		{"review-520", 520, 1900, false, true, &reviewRule},
		{"list-1440", 1440, 1300, false, false, nil},
		{"list-520", 520, 1700, false, false, nil},
		{"editor-1440", 1440, 1500, false, true, nil},
		{"editor-520", 520, 1900, false, true, nil},
		{"phone", 393, 1700, true, false, nil},
	} {
		t.Run(s.name, func(t *testing.T) {
			client.Language, client.EnglishRoles = "zh", false
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			pending = nil
			if s.r != nil {
				Edit(*s.r)
			} else if s.edit {
				Edit(client.AutoRule{What: client.AutoWhat{Do: client.DoTask, Text: "Update dependencies, run the tests, open a PR if they pass."}})
			}
			a := nui.New(b, nui.Options{Start: "/rules", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView("/rules")
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			frames(tt, 4)
			nuitest.SavePNG(t, filepath.Join(dir, "rules-"+s.name+".png"), tt.Image())
		})
	}
}

// A new rule's agent is Claude Code, then Codex, whichever order the Hub
// lists the programs in (it was Antigravity CLI, listed first).
func TestInstalledOrder(t *testing.T) {
	w := &client.Workspace{Programs: []client.Program{
		{ID: "antigravity", Installed: true}, {ID: "kimi"}, {ID: "codex", Installed: true}, {ID: "claude", Installed: true}, {ID: "opencode", Installed: true},
	}}
	var got []string
	for _, p := range installed(w) {
		got = append(got, p.ID)
	}
	if want := []string{"claude", "codex", "antigravity", "opencode"}; !slices.Equal(got, want) {
		t.Fatalf("installed %v, want %v", got, want)
	}
}
