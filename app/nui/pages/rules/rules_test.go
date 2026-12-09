package rules

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
	}{
		{"list-1440", 1440, 1300, false, false},
		{"list-520", 520, 1700, false, false},
		{"editor-1440", 1440, 1500, false, true},
		{"editor-520", 520, 1900, false, true},
		{"phone", 393, 1700, true, false},
	} {
		t.Run(s.name, func(t *testing.T) {
			client.Language, client.EnglishRoles = "zh", false
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			pending = nil
			if s.edit {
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
			f, err := os.Create(filepath.Join(dir, "rules-"+s.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
