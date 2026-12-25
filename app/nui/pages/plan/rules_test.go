package plan

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// open is the page at path on a computer, over src.
func open(t *testing.T, src client.Source, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, "en", path)
	return a, nuitest.Window(t, a.View, 1440, 1800)
}

func onPhone(t *testing.T, src client.Source, path string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, "en", path, nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	return a, nuitest.Window(t, a.PhoneView(path), 402, 2000)
}

func rule(t *testing.T, m *sample.Mock, id string) client.AutoRule {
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

// menu chooses item in a rule's ⋯.
func menu(t *testing.T, tt *ui.Tester, rule, item string) {
	t.Helper()
	nuitest.Click(t, tt, "More: "+rule, item)
}

// into types text in the field named or holding what.
func into(t *testing.T, tt *ui.Tester, what, text string) {
	t.Helper()
	nuitest.Click(t, tt, what)
	tt.Command("selectAll")
	tt.Type(text)
	nuitest.Settle(tt)
}

// The page makes no element that follows nothing it should, and a read
// with nothing new makes nothing.
func TestPlanKept(t *testing.T) {
	for _, path := range []string{"/plan", "/plan?tab=rules"} {
		a, tt := open(t, sample.New(false), path)
		if u := tt.Untracked(); len(u) != 0 {
			t.Errorf("%s: %v", path, u)
		}
		was := tt.Stats().Made
		a.Refresh()
		nuitest.Settle(tt)
		if n := tt.Stats().Made - was; n != 0 {
			t.Errorf("%s: a read with nothing new made %d elements", path, n)
		}
	}
}

// The list is a card a rule: its sentence and status; Edit shows its
// recent runs, which open their conversation.
func TestRulesList(t *testing.T) {
	a, tt := open(t, sample.New(false), "/plan?tab=rules")
	nuitest.Want(t, tt, "Rules", "Nightly dependency update", "When every day at 03:00, have a new single agent in Paddock start a task",
		"When CI fails on main, have", "When PR #218 changes, until it is merged, have", "When Backend finishes its work, have Security review take over the result",
		"Security review was busy with another turn", "Running", "Next Off", "Ran 3 times")
	nuitest.Gone(t, tt, "Open conversation")
	nuitest.Click(t, tt, "Edit: Follow PR #218 to merge", "Open conversation")
	if p := a.Router.Path(); p != "/session/a-watch-pr" {
		t.Fatalf("went to %s", p)
	}
	nuitest.Gone(t, tt, "Edit rule")
}

// The switch turns a rule off; Run now asks, then records a run; Duplicate
// opens a copy that starts off; Delete asks, then removes it.
func TestRulesActions(t *testing.T) {
	m := sample.New(false)
	_, tt := open(t, m, "/plan?tab=rules")
	nuitest.Click(t, tt, "On: Nightly dependency update")
	if !rule(t, m, "ru-deps").Disabled {
		t.Fatal("the first rule is still on")
	}
	menu(t, tt, "Fix CI when main fails", "Run now")
	nuitest.Want(t, tt, "Run “Fix CI when main fails” now?", "When CI fails on main, have a new single agent in Platform start a task: CI failed on main.")
	if r := rule(t, m, "ru-ci"); r.Runs != 2 {
		t.Fatalf("CI rule ran before the yes: %d", r.Runs)
	}
	nuitest.Click(t, tt, "Run: Fix CI when main fails")
	if r := rule(t, m, "ru-ci"); r.Runs != 3 {
		t.Fatalf("CI rule ran %d times", r.Runs)
	}
	menu(t, tt, "Fix CI when main fails", "Duplicate")
	nuitest.Want(t, tt, "New rule")
	nuitest.Click(t, tt, "Save")
	list, _ := m.AutoRules(context.Background())
	if c := list[len(list)-1]; len(list) != 6 || !c.Disabled || c.Name != "Fix CI when main fails (copy)" || c.When.Kind != client.WhenGitHub || c.When.Branch != "main" {
		t.Fatalf("duplicate %+v of %d", c, len(list))
	}
	// Edit is the row's button, not said again in the menu.
	nuitest.Click(t, tt, "More: Keep main green")
	if got := tt.Menu(); slices.Contains(got, "Edit") {
		t.Errorf("the menu says Edit again: %q", got)
	}
	nuitest.Click(t, tt, "Delete…")
	nuitest.Want(t, tt, "Delete “Keep main green”?")
	if n := count(m); n != 6 {
		t.Fatalf("deleted before the yes: %d rules", n)
	}
	nuitest.Click(t, tt, "Delete")
	if n := count(m); n != 5 {
		t.Fatalf("after delete: %d rules", n)
	}
	nuitest.Gone(t, tt, "Keep main green")
}

func count(m *sample.Mock) int { l, _ := m.AutoRules(context.Background()); return len(l) }

// A webhook rule's copy gets its own token from the Hub.
func TestDuplicateWebhook(t *testing.T) {
	r := client.AutoRule{ID: "x", Name: "Hook", When: client.AutoWhen{Kind: client.WhenWebhook, Token: "tok"}, Runs: 4}
	d := duplicate(r)
	if d.When.Token != "" || d.ID != "" || !d.Disabled || d.Runs != 0 || r.When.Token != "tok" {
		t.Fatalf("a webhook's copy %+v (from %+v)", d, r)
	}
}

// A rule's switch stays where it was put when an old read of the rules
// arrives just after the save.
func TestRuleSwitchKeepsAgainstOldRead(t *testing.T) {
	a, tt := open(t, sample.New(false), "/plan?tab=rules")
	checked := func() bool {
		t.Helper()
		info, ok := tt.AccessNamed("On: Nightly dependency update")
		if !ok {
			t.Fatal("no switch")
		}
		return info.Checked
	}
	if !checked() {
		t.Fatal("the rule's switch starts off")
	}
	// The person turned it off and the save has not answered: the source
	// still says on.
	done := nui.Choose(a, "rule-on:ru-deps", true, false)
	nuitest.Settle(tt)
	if checked() {
		t.Fatal("an old read turned the switch back on while its save ran")
	}
	// The save failed: the switch says what the source says again.
	done(errors.New("offline"))
	nuitest.Settle(tt)
	if !checked() {
		t.Fatal("a failed save left the switch on the value that was not saved")
	}
}

// A new plan asks each thing once: what it is, what starts it, who does it;
// the sentence under them only says it. What is missing is said after Save.
func TestNewPlan(t *testing.T) {
	m := sample.New(false)
	_, tt := open(t, m, "/plan?tab=rules")
	nuitest.Click(t, tt, "New plan…")
	nuitest.Want(t, tt, "At a time", "When something happens", "Trigger", "What it does")
	n := 0
	for _, e := range tt.AccessAll() {
		if strings.Contains(e.Name, "Every day") && e.Role == ui.RoleButton {
			n++
		}
	}
	if n > 1 {
		t.Errorf("when it starts is asked %d times", n)
	}
	nuitest.Gone(t, tt, "Say what to do: the task or the goal.")
	nuitest.Click(t, tt, "Save")
	nuitest.Want(t, tt, "Say what to do: the task or the goal.")
	into(t, tt, "For example: finish the sign-in page by Friday, with the tests passing", "Tidy the docs")
	nuitest.Gone(t, tt, "Say what to do: the task or the goal.")
	// The sentence given stays as the choice becomes an event, and back.
	nuitest.Click(t, tt, "One deadline")
	nuitest.Want(t, tt, "Tidy the docs", "Buffer minutes")
	nuitest.Click(t, tt, "When something happens")
	nuitest.Want(t, tt, "Tidy the docs", "New commits", "When new commits on the current branch, have")
	nuitest.Click(t, tt, "Save")
	list, _ := m.AutoRules(context.Background())
	if got := list[len(list)-1]; got.When.Kind != client.WhenGit || got.What.Text != "Tidy the docs" {
		t.Fatalf("saved %+v", got)
	}
}

// Editing a rule reads it back and keeps it.
func TestEditRule(t *testing.T) {
	m := sample.New(false)
	_, tt := open(t, m, "/plan?tab=rules")
	nuitest.Click(t, tt, "Edit: Nightly dependency update")
	nuitest.Want(t, tt, "Every day", "Next ")
	into(t, tt, "At", "04:30")
	nuitest.Want(t, tt, "When every day at 04:30, have")
	nuitest.Click(t, tt, "Save")
	if r := rule(t, m, "ru-deps"); r.When.Cron != "30 4 * * *" {
		t.Fatalf("saved %+v", r.When)
	}
}

// clear deletes the mock's rules (and, all, its events): a first-time page.
func clear(t *testing.T, m *sample.Mock, all bool) {
	t.Helper()
	ctx := context.Background()
	list, _ := m.AutoRules(ctx)
	for _, r := range list {
		if err := m.DeleteAutoRule(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	evs, _ := m.Deadlines(ctx, "")
	for _, e := range evs {
		if all {
			if err := m.DeleteDeadline(ctx, e.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// With no plan the page offers the three templates, on a computer and on a
// phone; each opens the drawer filled in and saves as it says.
func TestTemplates(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for label, kind := range map[string]string{"Every morning, a summary": client.WhenSchedule, "Go on when quota resets": client.WhenIdleQuota, "Deliver by Friday": ""} {
			m := sample.New(false)
			clear(t, m, true)
			start := open
			if phone {
				start = onPhone
			}
			_, tt := start(t, m, "/plan")
			nuitest.Want(t, tt, "Nothing planned yet")
			nuitest.Click(t, tt, label, "Save")
			ctx := context.Background()
			rules, _ := m.AutoRules(ctx)
			evs, _ := m.Deadlines(ctx, "")
			switch {
			case kind == "" && len(evs) != 1, kind != "" && (len(rules) != 1 || rules[0].When.Kind != kind || rules[0].What.Text == ""):
				t.Errorf("%s (phone %v): %d events, rules %+v; %q", label, phone, len(evs), rules, tt.Texts())
			}
		}
	}
	m := sample.New(false)
	clear(t, m, false)
	_, tt := open(t, m, "/plan?tab=rules")
	nuitest.Want(t, tt, "No rules yet", "Go on when quota resets")
}

// form is a rule's fields alone in a window.
func form(t *testing.T, r client.AutoRule) (*ruleForm, *ui.Tester) {
	t.Helper()
	var f *ruleForm
	nui.Register(nui.PageDef{Head: "ruleform", Title: "Form", View: func(np *nui.Page) {
		p := &page{Page: np, rules: nui.Load(np.App, rulesKey, loadRules), err: ui.NewSignal("")}
		f = p.ruleForm(newEditor(p.now(), r), ui.NewSignal(r.What.Text))
		ui.Column().Children(f.fields)
	}})
	a, _ := nuitest.App(t, sample.New(false), "en", "/plan")
	tt := nuitest.Window(t, a.View, 1000, 1200)
	a.Go("/ruleform")
	nuitest.Settle(tt)
	if f == nil {
		t.Fatal("no form")
	}
	return f, tt
}

// Each trigger shows its own fields and hides the others'.
func TestRuleFields(t *testing.T) {
	f, tt := form(t, client.AutoRule{})
	all := []string{"Cron expression", "Deadline", "Branch", "Paths", "Pull request", "Check", "Subscription", "Keep at it until"}
	for _, x := range []struct {
		trig   string
		follow bool
		want   []string
	}{
		{"daily", false, nil},
		{"raw", false, []string{"Cron expression"}},
		{"deadline", false, []string{"Deadline"}},
		{"git", false, []string{"Branch"}},
		{"pr_opened", false, []string{"Keep at it until"}},
		{"pr_opened", true, []string{"Keep at it until", "Pull request"}},
		{"ci_failed", false, []string{"Branch", "Keep at it until"}},
		{"ci_failed", true, []string{"Branch", "Keep at it until"}},
		{"files", false, []string{"Paths"}},
		{"watch_deploy", false, []string{"Check"}},
		{"webhook", false, nil},
		{"idle_quota", false, []string{"Subscription"}},
	} {
		f.d.edit(func(e *editor) { e.setTrigger(x.trig); e.follow = x.follow })
		nuitest.Settle(tt)
		for _, s := range all {
			has := slices.ContainsFunc(tt.Texts(), func(x string) bool { return strings.HasPrefix(x, s) })
			if wanted := slices.Contains(x.want, s); has != wanted {
				t.Errorf("%s (follow %v): %q shown %v", x.trig, x.follow, s, has)
			}
		}
	}
	// Every trigger is in one of the four kinds.
	for _, g := range triggerGroups() {
		for _, o := range g.triggers {
			if kindOf(o.Value) != g.kind {
				t.Errorf("%s is in %s", o.Value, kindOf(o.Value))
			}
		}
	}
	// WHERE: a new team has a folder and shape, an agent that is there
	// neither; hand-over and review only for an agent that is there.
	f.d.edit(func(e *editor) { e.setTrigger("daily") })
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Folder", "Shape")
	nuitest.Gone(t, tt, "Uncommitted changes")
	f.d.edit(func(e *editor) { e.setWho(who{target{to: toExisting}, "a-backend"}); e.r.What.Do = client.DoReview })
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Folder", "Shape")
	nuitest.Want(t, tt, "Uncommitted changes", "Itself")
	nuitest.Click(t, tt, "Uncommitted changes", "Against a branch")
	nuitest.Want(t, tt, "Base branch")
	f.d.edit(func(e *editor) { e.setWho(who{target: target{to: toNew}}) })
	if do := f.d.Peek().r.What.Do; do != client.DoTask {
		t.Errorf("a new team kept a review: %s", do)
	}
}

// The schedule: weekly in words; Custom keeps the expression.
func TestSchedule(t *testing.T) {
	e := editor{event: "schedule", mode: "weekly", day: "1", at: time.Date(2026, 1, 1, 3, 0, 0, 0, time.Local)}
	nuitest.SetLang(t, "en")
	if e.cron() != "0 3 * * 1" || cronText(e.cron()) != "Every Monday at 03:00" {
		t.Errorf("weekly: %s, %s", e.cron(), cronText(e.cron()))
	}
	e.setTrigger("raw")
	if e.mode != "raw" || e.raw != "0 3 * * 1" {
		t.Errorf("custom: %s %q", e.mode, e.raw)
	}
}

// What is missing, thing after thing, and that a hand-off cannot go back to
// the agent it is from.
func TestMissing(t *testing.T) {
	nuitest.SetLang(t, "en")
	w, _ := sample.New(false).Workspace(t.Context())
	e := newEditor(w, client.AutoRule{})
	want := func(msg string) client.AutoRule {
		t.Helper()
		r, missing := e.rule()
		if missing.msg != msg {
			t.Errorf("missing %q, want %q", missing.msg, msg)
		}
		return r
	}
	e.setTrigger("pr_opened")
	e.follow = true
	want("Give the pull request: its URL or number.")
	e.pr = "you/paddock#12"
	if r := want("Say what to do: the task or the goal."); r.When.Kind != client.WhenWatch || r.When.Source != "pr" || r.When.Repo != "you/paddock" || r.When.PR != 12 {
		t.Errorf("followed PR: %+v", r.When)
	}
	e.r.What.Text = "Answer the comments."
	e.setWho(who{target: target{to: toExisting}})
	want("Choose the agent the work goes to.")
	e.setTrigger("done")
	e.setWho(who{target{to: toExisting}, "a-backend"})
	e.r.When.Place, e.r.What.Do = "a-backend", client.DoHandoff
	want("An agent's finished work cannot go back to itself.")
	e.setWho(who{target{to: toExisting}, "a-review"})
	want("")
}

// "A PR is opened → the branch reviewed by another agent" saves with its
// WHAT and WHO, reads back, and running it puts a review card in the
// agent's conversation.
func TestReviewRule(t *testing.T) {
	nuitest.SetLang(t, "en")
	m := sample.New(false)
	w, _ := m.Workspace(t.Context())
	e := newEditor(w, client.AutoRule{Name: "Review new PRs"})
	e.setTrigger("pr_opened")
	e.setWho(who{target{to: toExisting}, "a-backend"})
	e.r.What.Do, e.rvWhat, e.rvWho = client.DoReview, client.ReviewBranch, "a-review"
	r, missing := e.rule()
	if missing.msg != "" {
		t.Fatal(missing.msg)
	}
	got, err := m.SaveAutoRule(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	if rv := got.What.Review; rv == nil || rv.What != client.ReviewBranch || rv.Base != "main" || rv.By.Session != "a-review" {
		t.Fatalf("saved %+v", got.What)
	}
	if b := newEditor(w, *got); b.rvWhat != client.ReviewBranch || b.rvWho != "a-review" {
		t.Fatalf("read back %q %q", b.rvWhat, b.rvWho)
	}
	items := func() []client.Item {
		d, err := m.Session(t.Context(), "a-backend")
		if err != nil {
			t.Fatal(err)
		}
		return d.Items
	}
	before := len(items())
	if err := m.RunAutoRule(t.Context(), got.ID); err != nil {
		t.Fatal(err)
	}
	if l := items(); len(l) != before+1 || l[len(l)-1].Kind != "review" {
		t.Fatalf("no review card after running the rule: %d → %d", before, len(l))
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
	m := sample.New(false)
	if _, err := m.SaveAutoRule(context.Background(), client.AutoRule{Name: "Old hand-off", When: client.AutoWhen{Kind: client.WhenDone, Place: "a-backend"},
		Where: client.AutoWhere{Place: "a-deleted"}, What: client.AutoWhat{Do: client.DoHandoff}}); err != nil {
		t.Fatal(err)
	}
	_, tt := open(t, m, "/plan?tab=rules")
	nuitest.Want(t, tt, "Cannot run: the agent it gives work to is gone.", "Security review was busy with another turn", "Off", "Next ")
}

// On a phone the rules read, switch and run as on a computer, and are
// edited from ⋯; with less than full use of the Hub they are only read.
func TestRulesPhone(t *testing.T) {
	m := sample.New(false)
	_, tt := onPhone(t, m, "/plan?tab=rules")
	nuitest.Want(t, tt, "Nightly dependency update", "When every day at 03:00")
	nuitest.Click(t, tt, "More: Nightly dependency update")
	nuitest.Want(t, tt, "Run now", "Edit", "Duplicate", "Delete…")
	nuitest.Click(t, tt, "Edit")
	nuitest.Want(t, tt, "Edit rule", "Trigger", "Save")

	_, tt = onPhone(t, limited{m}, "/plan?tab=rules")
	nuitest.Gone(t, tt, "New plan")
	nuitest.Click(t, tt, "More: Nightly dependency update")
	nuitest.Want(t, tt, "Run now", "Details")
	nuitest.Gone(t, tt, "Edit", "Delete…")
	nuitest.Click(t, tt, "Details")
	nuitest.Want(t, tt, "Close")
	nuitest.Gone(t, tt, "Save", "Trigger")
}

// limited is a Hub this device may only read and approve on.
type limited struct{ *sample.Mock }

func (s limited) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Hub.Perm = "approve"
		w = &cp
	}
	return w, err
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

// The drawer belongs to its page: it does not stay open over another.
func TestDrawerGoesWithItsPage(t *testing.T) {
	for _, replace := range []bool{false, true} {
		a, tt := open(t, sample.New(false), "/plan?tab=rules")
		nuitest.Click(t, tt, "New plan…")
		nuitest.Want(t, tt, "What starts it")
		if replace {
			a.Router.Replace("/elsewhere")
		} else {
			a.Go("/elsewhere")
		}
		nuitest.Settle(tt)
		nuitest.Gone(t, tt, "What starts it")
	}
}
