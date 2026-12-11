package rules

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func newApp(t *testing.T, start string, phone bool) (*nui.App, *client.Mock) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })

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
	// Run now asks first, saying what it will start.
	if err := tt.Click("Run now: Fix CI when main fails"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Run “Fix CI when main fails” now?") || !tt.HasText("A new single agent in Platform  →  Start a task: CI failed on main.") {
		t.Fatalf("Run now does not say what it starts: %q", tt.Texts())
	}
	if r := rule(t, m, "ru-ci"); r.Runs != 2 {
		t.Fatalf("CI rule ran before the yes: %d", r.Runs)
	}
	if err := tt.Click("Run: Fix CI when main fails"); err != nil {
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

// A rule's switch stays where it was put when an old read of the rules
// arrives just after the save.
func TestRuleSwitchKeepsAgainstOldRead(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1400)
	frames(tt, 3)
	const label = "On: Nightly dependency update"
	checked := func() bool {
		t.Helper()
		info, ok := tt.Access(label)
		if !ok {
			t.Fatalf("no switch %q", label)
		}
		return info.Checked
	}
	if !checked() {
		t.Fatal("the rule's switch starts off")
	}
	// The person turned it off and the save has not answered: the source
	// still says on.
	done := nui.Choose(a, "rule-on:ru-deps", true, false)
	frames(tt, 3)
	if rule(t, m, "ru-deps").Disabled {
		t.Fatal("the source should still say the rule is on")
	}
	if checked() {
		t.Fatal("an old read turned the switch back on while its save ran")
	}
	// The save failed: the switch says what the source says again.
	done(errors.New("offline"))
	frames(tt, 2)
	if !checked() {
		t.Fatal("a failed save left the switch on the value that was not saved")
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
	e := editing(a, t)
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
	if e := editing(a, t); e.mode != "daily" || e.at.Hour() != 3 || e.cron() != "0 3 * * *" {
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
	e := editing(a, t)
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
	if e := editing(a, t); e.rvWhat != client.ReviewBranch || e.rvWho != "a-review" {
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
func editing(a *nui.App, t *testing.T) *editor {
	t.Helper()
	if pageStateOf(a).lastEditor == nil {
		t.Fatal("no editor open")
	}
	return pageStateOf(a).lastEditor
}

// clear deletes the mock's rules: a first-time page.
func clear(t *testing.T, m *client.Mock) {
	t.Helper()
	list, _ := m.AutoRules(context.Background())
	for _, r := range list {
		if err := m.DeleteAutoRule(context.Background(), r.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// With no rules the page offers three examples; each opens the editor
// filled in, its sentence at the foot, the person to pick the rest.
func TestRulesExamples(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	clear(t, m)
	tt := ui.NewTester(a.View, 1440, 1600)
	frames(tt, 3)
	for _, x := range []struct {
		label, sentence string
		check           func(e *editor) bool
	}{
		{"Update dependencies every night at 3 and open a PR", "Every day at 03:00  →  A new single agent in Paddock  →  Start a task: Update the dependencies",
			func(e *editor) bool {
				return e.event == "schedule" && e.cron() == "0 3 * * *" && e.where == "new" && e.r.What.Do == client.DoTask
			}},
		{"When CI fails on main, have an agent fix it", "CI fails on main  →  A new single agent in Paddock  →  Start a task: CI failed on main.",
			func(e *editor) bool { return e.event == "ci_failed" && e.branch == "main" && e.where == "new" }},
		{"When an agent finishes, hand its work to a security review", "an agent not chosen yet finishes its work  →  an agent not chosen yet  →  Hand over the result: Review the change",
			func(e *editor) bool {
				return e.event == "done" && e.where == "place" && e.r.What.Do == client.DoHandoff
			}},
	} {
		if err := tt.Click(x.label); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if e := editing(a, t); !x.check(e) {
			t.Errorf("%s: editor %+v", x.label, e)
		}
		if !tt.HasText(x.sentence) {
			t.Errorf("%s: no sentence %q in %q", x.label, x.sentence, tt.Texts())
		}
		if err := tt.Click("Cancel"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
	}
	// The example's agents picked, it saves as it says.
	if err := tt.Click("When an agent finishes, hand its work to a security review"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	e := editing(a, t)
	e.r.When.Place, e.r.Where.Place = "a-backend", "a-review"
	frames(tt, 2)
	if !tt.HasText("Backend finishes its work  →  Security review  →  Hand over the result") {
		t.Fatalf("the sentence did not follow the choices: %q", tt.Texts())
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if list, _ := m.AutoRules(context.Background()); len(list) != 1 || list[0].What.Do != client.DoHandoff || list[0].Where.Place != "a-review" {
		t.Fatalf("saved %+v", list)
	}
}

// Each kind shows its own fields and hides the others'.
func TestRulesEditorFields(t *testing.T) {
	a, m := newApp(t, "/rules", false)
	clear(t, m) // so only the editor's words are on the page
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 3)
	if err := tt.Click("＋ New rule"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	e := editing(a, t)
	whens := map[string][]string{
		"schedule":     {"Repeat", "Advanced"},
		"git":          {"Branch"},
		"ci_failed":    {"Branch"},
		"files":        {"Paths"},
		"webhook":      {"Its address and token"},
		"watch_pr":     {"Pull request"},
		"watch_ci":     {"Branch"},
		"watch_deploy": {"Check"},
		"done":         {"Counts when a turn"},
		"pr_opened":    {},
	}
	all := []string{"Repeat", "Branch", "Paths", "Its address and token", "Pull request", "Check", "Counts when a turn"}
	for ev, want := range whens {
		e.event = ev
		frames(tt, 2)
		for _, s := range all {
			if has, wanted := tt.HasText(s), slices.Contains(want, s); has != wanted {
				t.Errorf("WHEN %s: %q shown %v", ev, s, has)
			}
		}
	}
	// WHERE: a new team has a folder and shape, an agent that is there
	// neither; hand-over and review only for an agent that is there.
	e.event, e.where = "schedule", "new"
	frames(tt, 2)
	if !tt.HasText("Folder") || !tt.HasText("Shape") || tt.HasText("Review") || tt.HasText("Hand over the result") {
		t.Errorf("a new team's fields: %q", tt.Texts())
	}
	e.r.What.Do = client.DoHandoff
	frames(tt, 2)
	if e.r.What.Do != client.DoTask {
		t.Errorf("a new team kept a hand-over: %s", e.r.What.Do)
	}
	e.where = "place"
	frames(tt, 2)
	if tt.HasText("Folder") || tt.HasText("Shape") || !tt.HasText("Review") {
		t.Errorf("an agent's fields: %q", tt.Texts())
	}
	// WHAT: a review's what and who show only for a review.
	if tt.HasText("Uncommitted changes") {
		t.Error("review fields for a task")
	}
	e.r.What.Do = client.DoReview
	frames(tt, 2)
	if !tt.HasText("Uncommitted changes") {
		t.Error("no review fields for a review")
	}
	// The schedule: plain choices; the expression is behind Advanced.
	e.event, e.r.What.Do = "schedule", client.DoTask
	frames(tt, 2)
	if tt.HasText("Cron expression") {
		t.Error("the expression shows before Advanced")
	}
	e.mode, e.day = "weekly", "1"
	e.at = time.Date(2026, 1, 1, 3, 0, 0, 0, time.Local)
	frames(tt, 2)
	if e.cron() != "0 3 * * 1" || !tt.HasText("Every Monday at 03:00") {
		t.Errorf("weekly: %s, %q", e.cron(), tt.Texts())
	}
	if err := tt.Click("Advanced"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if e.mode != "raw" || e.raw != "0 3 * * 1" || !tt.HasText("Cron expression") {
		t.Errorf("advanced: %s %q", e.mode, e.raw)
	}
	if err := tt.Click("Simple"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if e.mode != "weekly" || e.day != "1" {
		t.Errorf("back to simple: %s %s", e.mode, e.day)
	}
}

// What is missing is said under its step after Save, and goes away
// once it is filled in.
func TestRulesValidation(t *testing.T) {
	a, _ := newApp(t, "/rules", false)
	tt := ui.NewTester(a.View, 1440, 1800)
	frames(tt, 3)
	if err := tt.Click("＋ New rule"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	e := editing(a, t)
	e.event = "watch_pr"
	frames(tt, 2)
	if tt.HasText("Give the pull request") {
		t.Fatal("a missing field is said before Save")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Give the pull request: its URL or number.") {
		t.Fatalf("no message for the pull request: %q", tt.Texts())
	}
	e.pr = "you/paddock#12"
	frames(tt, 2)
	if tt.HasText("Give the pull request") || !tt.HasText("Say what to do: the task or the goal.") {
		t.Fatalf("the next missing thing: %q", tt.Texts())
	}
	e.where, e.r.Where.Place = "place", ""
	e.r.What.Text = "Answer the comments."
	frames(tt, 2)
	if !tt.HasText("Choose the agent the work goes to.") {
		t.Fatalf("no message for the agent: %q", tt.Texts())
	}
}

// The list says plainly why a rule did not run, and when it never can.
func TestRulesReasons(t *testing.T) {
	for in, want := range map[string]string{
		"stopped a loop: the work went round these rules 3 times": "This rule would go round in a loop, so it stopped",
		"its last run wr-12 is still going":                       "Skipped: its last run was still going",
		"review: the place a-x is gone":                           "Its agent is gone",
		"start: chdir /x: no such file or directory":              "Its folder is missing",
		"Security review was busy with another turn":              "Security review was busy with another turn",
	} {
		if got := Reason(in); got != want {
			t.Errorf("Reason(%q) = %q", in, got)
		}
	}
	a, m := newApp(t, "/rules", false)
	if _, err := m.SaveAutoRule(context.Background(), client.AutoRule{Name: "Old hand-off", When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"},
		Where: client.AutoWhere{Place: "a-deleted"}, What: client.AutoWhat{Do: client.DoHandoff}}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 1600)
	frames(tt, 3)
	for _, s := range []string{"Cannot run: the agent it gives work to is gone.", "Security review was busy with another turn", "Off: it does not start by itself", "Next "} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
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

// shotRules are the editor's pictures: one rule for each WHEN kind and
// each WHAT kind (the Hub's names), in the page's language.
func shotRules() map[string]client.AutoRule {
	task := client.AutoWhat{Do: client.DoTask, Text: nui.T("Update the dependencies, run the tests, and open a PR if they pass.")}
	at := func(w client.AutoWhen) client.AutoRule { return client.AutoRule{When: w, What: task} }
	return map[string]client.AutoRule{
		"when-schedule":     at(client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 3 * * 1"}),
		"when-git":          at(client.AutoWhen{Kind: client.WhenGit, Branch: "main"}),
		"when-pr-opened":    at(client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"pr_opened"}}),
		"when-ci-failed":    example(1),
		"when-files":        at(client.AutoWhen{Kind: client.WhenFiles, Patterns: []string{"go.mod", "package.json"}}),
		"when-webhook":      at(client.AutoWhen{Kind: client.WhenWebhook}),
		"when-watch-pr":     at(client.AutoWhen{Kind: client.WhenWatch, Source: "pr", Repo: "you/paddock", PR: 218}),
		"when-watch-ci":     at(client.AutoWhen{Kind: client.WhenWatch, Source: "ci", Ref: "main"}),
		"when-watch-deploy": at(client.AutoWhen{Kind: client.WhenWatch, Source: "deploy", Command: "curl -fsS https://example.com/health"}),
		"when-done":         {When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"}, Where: client.AutoWhere{Place: "a-review"}, What: task},
		"what-task":         example(0),
		"what-goal": {When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * 1-5"}, Where: client.AutoWhere{Place: "a-flaky"},
			What: client.AutoWhat{Do: client.DoGoal, Text: nui.T("The quota polling test passes 200 runs in a row")}},
		"what-handoff": {When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"}, Where: client.AutoWhere{Place: "a-review"},
			What: example(2).What},
		"what-review": reviewRule,
	}
}

// TestShots renders the page to PNGs: RULES_SHOTS=<dir>.
func TestShots(t *testing.T) {
	dir := os.Getenv("RULES_SHOTS")
	if dir == "" {
		t.Skip("RULES_SHOTS not set")
	}
	type shot struct {
		name  string
		w, h  int
		phone bool
		edit  string // a shotRules key, "new" or "example"
		empty bool
		after func(e *editor) // set on the open editor before the picture
	}
	shots := []shot{
		{name: "empty-1440", w: 1440, h: 900, empty: true},
		{name: "empty-1000", w: 1000, h: 900, empty: true},
		{name: "example-1440", w: 1440, h: 1300, empty: true, edit: "example"},
		{name: "list-1440", w: 1440, h: 1400},
		{name: "list-1000", w: 1000, h: 1700},
		{name: "missing-1440", w: 1440, h: 1200, edit: "new", after: func(e *editor) { e.tried, e.event = true, "watch_pr" }},
		{name: "advanced-1000", w: 1000, h: 1300, edit: "when-schedule", after: func(e *editor) { e.raw, e.mode = e.cron(), "raw" }},
		{name: "phone", w: 393, h: 1700, phone: true},
	}
	for k := range shotRules() {
		shots = append(shots, shot{name: k + "-1440", w: 1440, h: 1250, edit: k})
	}
	shots = append(shots, shot{name: "when-schedule-1000", w: 1000, h: 1300, edit: "when-schedule"}, shot{name: "what-review-1000", w: 1000, h: 1500, edit: "what-review"})
	for _, s := range shots {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			m := client.NewMock(false)
			if s.empty {
				clear(t, m)
			} else {
				// A rule that can never start: its agent is gone.
				m.SaveAutoRule(context.Background(), client.AutoRule{Name: "旧的交接", When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"},
					Where: client.AutoWhere{Place: "a-deleted"}, What: client.AutoWhat{Do: client.DoHandoff}})
			}
			b := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })

			a := nui.New(b, nui.Options{Start: "/rules", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			switch s.edit {
			case "":
			case "new":
				Edit(a, client.AutoRule{})
			case "example":
				Edit(a, example(0))
			default:
				Edit(a, shotRules()[s.edit])
			}
			view := a.View
			if s.phone {
				view = a.PhoneView("/rules")
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			frames(tt, 4)
			if s.after != nil {
				s.after(editing(a, t))
				frames(tt, 2)
			}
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
