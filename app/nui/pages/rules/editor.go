package rules

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The editor: one plain form in three numbered steps, each with a line
// saying what it means. WHEN is one choice of event (a flat list of what
// the Hub can wait for) with its few fields; WHERE a new team (its shape,
// folder, agent) or an agent that is there; WHAT a task, a goal, a
// hand-off or a review, and its text. Only the chosen kind's fields
// show; what is missing is said under its step, and the rule in one
// sentence (the list's words) is at the foot.

// events are WHEN's choices: each a rule's When kind with its settings.
var events = []nui.Option{
	{Value: "schedule", Label: "On a schedule"},
	{Value: "done", Label: "When an agent finishes its work"},
	{Value: "git", Label: "New commits on a branch"},
	{Value: "pr_opened", Label: "A pull request is opened"},
	{Value: "ci_failed", Label: "CI fails"},
	{Value: "files", Label: "Files change"},
	{Value: "webhook", Label: "A webhook is called"},
	{Value: "watch_pr", Label: "Follow a pull request until it is merged"},
	{Value: "watch_ci", Label: "Follow a branch's CI until it passes"},
	{Value: "watch_deploy", Label: "Follow a deploy until its check passes"},
}

type editor struct {
	r     client.AutoRule
	event string
	// The schedule: every day / weekdays / one day a week at a time,
	// every N hours, or a cron expression (behind Advanced).
	mode            string
	at              time.Time
	hours, raw, day string
	// The event's fields, as typed.
	branch, patterns, pr, ref, command string
	where                              string // new | place
	lead                               string // the new team's agent program
	perm                               string // its permission mode (client.Modes)
	// A review's WHAT (uncommitted, branch, commit) and WHO (self, new or
	// an agent's id), as in the review sheet.
	rvWhat, rvBase, rvCommit, rvWho string
	rvSeat                          client.Agent
	busy                            bool
	// tried: Save was pressed, so what is missing shows (and goes away
	// as it is filled in); err is the Hub's answer.
	tried bool
	err   string
}

// problem is what the form is missing and the step it is in (when,
// where, what).
type problem struct{ at, msg string }

func newEditor(w *client.Workspace, r client.AutoRule) *editor {
	now := time.Now()
	e := &editor{r: r, mode: "daily", at: time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.Local), hours: "6", raw: "0 9 * * *", day: "1", where: "new"}
	x := r.When
	switch x.Kind {
	case "", client.WhenSchedule:
		e.event = "schedule"
		e.readCron(x.Cron)
	case client.WhenGitHub:
		e.event, e.branch = "ci_failed", x.Branch
		if len(x.Events) == 1 && x.Events[0] == "pr_opened" {
			e.event = "pr_opened"
		}
	case client.WhenWatch:
		e.event = "watch_" + x.Source
		e.pr, e.ref, e.command = prRef(x), x.Ref, x.Command
	default:
		e.event, e.branch, e.patterns = x.Kind, x.Branch, strings.Join(x.Patterns, " ")
	}
	if e.r.What.Do == "" {
		e.r.What.Do = client.DoTask
	}
	if r.Where.Place != "" || r.What.Do == client.DoHandoff || r.What.Do == client.DoReview {
		e.where = "place"
	}
	e.readReview(w, r.What.Review)
	if e.r.Where.Dir == "" && len(w.Projects) > 0 {
		e.r.Where.Dir = w.Projects[0].Path
	}
	if e.r.Where.Shape == "" {
		e.r.Where.Shape = client.WorkflowSingle
	}
	if len(e.r.Where.Members) > 0 {
		e.lead = e.r.Where.Members[0].Program
	} else if progs := installed(w); len(progs) > 0 {
		e.lead = progs[0].ID
	}
	// Each agent's own mode; a rule saved with one for the whole team
	// (Permission) gives it to the agents with none. A new rule's agent
	// edits by itself, as before.
	old := client.PermMode(cmp.Or(e.r.Where.Permission, "auto-edit"))
	ms := append([]client.Member(nil), e.r.Where.Members...)
	for i := range ms {
		ms[i].Mode = cmp.Or(client.PermMode(ms[i].Mode), old)
	}
	e.r.Where.Members, e.r.Where.Permission = ms, ""
	e.perm = old
	if len(ms) > 0 {
		e.perm = ms[0].Mode
	}
	return e
}

// Who reviews, besides an agent's id.
const (
	whoSelf = "self"
	whoNew  = "new"
)

// readReview sets the review's choices from a rule's (nil: the
// uncommitted changes, by the agent itself).
func (e *editor) readReview(w *client.Workspace, in *client.ReviewInput) {
	e.rvWhat, e.rvBase, e.rvWho = client.ReviewUncommitted, "main", whoSelf
	if progs := installed(w); len(progs) > 0 {
		e.rvSeat = client.Agent{Program: progs[0].ID, Model: progs[0].Model, Icon: progs[0].Icon, ProgramName: progs[0].Name, Status: client.StatusIdle}
	}
	if in == nil {
		return
	}
	e.rvWhat, e.rvBase, e.rvCommit = cmp.Or(in.What, client.ReviewUncommitted), cmp.Or(in.Base, "main"), in.Commit
	switch b := in.By; {
	case b.Session != "":
		e.rvWho = b.Session
	case b.Program != "":
		e.rvWho = whoNew
		e.rvSeat = client.Agent{Program: b.Program, Model: b.Model, Status: client.StatusIdle}
	}
}

// review is the review the form asks for.
func (e *editor) review() *client.ReviewInput {
	in := &client.ReviewInput{What: e.rvWhat}
	switch in.What {
	case client.ReviewBranch:
		in.Base = strings.TrimSpace(e.rvBase)
	case client.ReviewCommit:
		in.Commit = strings.TrimSpace(e.rvCommit)
	}
	switch e.rvWho {
	case whoSelf, "":
		in.By = client.ReviewBy{Self: true}
	case whoNew:
		in.By = client.ReviewBy{Program: e.rvSeat.Program, Model: e.rvSeat.Model}
	default:
		in.By = client.ReviewBy{Session: e.rvWho}
	}
	return in
}

func prRef(x client.AutoWhen) string {
	if x.PR == 0 {
		return ""
	}
	if x.Repo != "" {
		return x.Repo + "#" + strconv.Itoa(x.PR)
	}
	return strconv.Itoa(x.PR)
}

// installed is the installed programs, Claude Code and Codex first (as
// New task offers them): the first is a new rule's agent, not whichever
// the Hub happens to list first (it was Antigravity CLI).
func installed(w *client.Workspace) []client.Program {
	var out []client.Program
	for _, p := range w.Programs {
		if p.Installed {
			out = append(out, p)
		}
	}
	rank := func(id string) int {
		switch id {
		case "claude":
			return 0
		case "codex":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b client.Program) int { return rank(a.ID) - rank(b.ID) })
	return out
}

// ── The schedule ────────────────────────────────────────────

// readCron sets the builder from an expression it can show.
func (e *editor) readCron(expr string) {
	if expr == "" {
		return
	}
	e.mode, e.raw = "raw", expr
	f := strings.Fields(expr)
	if len(f) != 5 || f[2] != "*" || f[3] != "*" {
		return
	}
	m, err1 := strconv.Atoi(f[0])
	h, err2 := strconv.Atoi(f[1])
	switch {
	case err1 == nil && err2 == nil && f[4] == "*":
		e.mode = "daily"
	case err1 == nil && err2 == nil && f[4] == "1-5":
		e.mode = "weekdays"
	case err1 == nil && err2 == nil && len(f[4]) == 1 && f[4] >= "0" && f[4] <= "6":
		e.mode, e.day = "weekly", f[4]
	case f[0] == "0" && strings.HasPrefix(f[1], "*/") && f[4] == "*":
		e.mode, e.hours = "hours", strings.TrimPrefix(f[1], "*/")
		return
	default:
		return
	}
	now := time.Now()
	e.at = time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, time.Local)
}

// cron is the builder's expression.
func (e *editor) cron() string {
	h, m := e.at.Hour(), e.at.Minute()
	switch e.mode {
	case "daily":
		return fmt.Sprintf("%d %d * * *", m, h)
	case "weekdays":
		return fmt.Sprintf("%d %d * * 1-5", m, h)
	case "weekly":
		return fmt.Sprintf("%d %d * * %s", m, h, cmp.Or(e.day, "1"))
	case "hours":
		n, _ := strconv.Atoi(strings.TrimSpace(e.hours))
		return fmt.Sprintf("0 */%d * * *", min(23, max(1, n)))
	}
	return strings.TrimSpace(e.raw)
}

func cronErr(expr string) string {
	if strings.HasPrefix(expr, "@") {
		return ""
	}
	if len(strings.Fields(expr)) != 5 {
		return nui.T("A cron expression has 5 fields: minute hour day month weekday.")
	}
	if _, err := client.ParseCron(expr); err != nil {
		return err.Error()
	}
	return ""
}

// cronText says a schedule in words where it can: "every day at 03:00".
func cronText(expr string) string {
	var e editor
	e.readCron(expr)
	switch e.mode {
	case "daily":
		return nui.T("Every day at {0}", e.at.Format("15:04"))
	case "weekdays":
		return nui.T("Weekdays at {0}", e.at.Format("15:04"))
	case "weekly":
		return nui.T("Every {0} at {1}", dayName(e.day), e.at.Format("15:04"))
	case "hours":
		return nui.T("Every {0} hours", e.hours)
	}
	return nui.T("On the schedule {0}", expr)
}

// days are the week's days as cron counts them, Monday first.
var days = []nui.Option{{Value: "1", Label: "Monday"}, {Value: "2", Label: "Tuesday"}, {Value: "3", Label: "Wednesday"},
	{Value: "4", Label: "Thursday"}, {Value: "5", Label: "Friday"}, {Value: "6", Label: "Saturday"}, {Value: "0", Label: "Sunday"}}

func dayName(d string) string {
	for _, o := range days {
		if o.Value == d {
			return nui.T(o.Label)
		}
	}
	return d
}

// localZone is the machine's time zone by its IANA name.
func localZone() string {
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") {
		return tz
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(l, "zoneinfo/"); i >= 0 {
			return l[i+len("zoneinfo/"):]
		}
	}
	return ""
}

// ── From the form to the rule ───────────────────────────────

// rule is the form's rule (whole, even when something is missing, for the
// sentence at the foot) and the first thing missing, if any.
func (e *editor) rule() (client.AutoRule, problem) {
	r := e.r
	var p problem
	fail := func(at, msg string) {
		if p.msg == "" {
			p = problem{at, msg}
		}
	}
	w := client.AutoWhen{}
	switch e.event {
	case "schedule":
		w = client.AutoWhen{Kind: client.WhenSchedule, Cron: e.cron(), TZ: cmp.Or(r.When.TZ, localZone()), Missed: r.When.Missed}
		if msg := cronErr(w.Cron); msg != "" {
			fail("when", msg)
		}
	case "git":
		w = client.AutoWhen{Kind: client.WhenGit, Branch: strings.TrimSpace(e.branch)}
	case "pr_opened":
		w = client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"pr_opened"}}
	case "ci_failed":
		w = client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"ci_failed"}, Branch: strings.TrimSpace(e.branch)}
	case "files":
		w = client.AutoWhen{Kind: client.WhenFiles, Patterns: strings.Fields(e.patterns)}
	case "webhook":
		w = client.AutoWhen{Kind: client.WhenWebhook, Token: r.When.Token}
	case "watch_pr":
		w = client.AutoWhen{Kind: client.WhenWatch, Source: "pr"}
		w.Repo, w.PR = readPR(e.pr)
		if w.PR == 0 {
			fail("when", nui.T("Give the pull request: its URL or number."))
		}
	case "watch_ci":
		w = client.AutoWhen{Kind: client.WhenWatch, Source: "ci", Ref: strings.TrimSpace(e.ref)}
		if w.Ref == "" {
			fail("when", nui.T("Give the branch whose CI to follow."))
		}
	case "watch_deploy":
		w = client.AutoWhen{Kind: client.WhenWatch, Source: "deploy", Command: strings.TrimSpace(e.command)}
		if w.Command == "" {
			fail("when", nui.T("Give the command that checks the deploy."))
		}
	case "done":
		w = client.AutoWhen{Kind: client.WhenDone, Place: r.When.Place}
		if w.Place == "" {
			fail("when", nui.T("Choose the agent whose finished work starts the rule."))
		}
	}
	r.When = w
	if e.where == "place" {
		r.Where = client.AutoWhere{Place: r.Where.Place}
		if r.Where.Place == "" {
			fail("where", nui.T("Choose the agent the work goes to."))
		}
		r.What.Review = nil
		if r.What.Do == client.DoReview {
			r.What.Review = e.review()
			if r.What.Review.What == client.ReviewCommit && r.What.Review.Commit == "" {
				fail("what", nui.T("Which commit?"))
			}
		}
		if w.Kind == client.WhenDone && w.Place != "" && w.Place == r.Where.Place && !(r.What.Review != nil && !r.What.Review.By.Self) {
			fail("where", nui.T("An agent's finished work cannot go back to itself."))
		}
	} else {
		r.Where.Place = ""
		if strings.TrimSpace(r.Where.Dir) == "" {
			fail("where", nui.T("Choose a folder."))
		}
		if len(r.Where.Members) == 0 || r.Where.Members[0].Program != e.lead {
			r.Where.Members = []client.Member{{Role: client.RoleLead, Program: e.lead}}
		}
		r.Where.Members = append([]client.Member(nil), r.Where.Members...)
		r.Where.Members[0].Mode = e.perm
		if r.What.Do == client.DoHandoff || r.What.Do == client.DoReview {
			fail("what", nui.T("Handing over and reviewing go to an agent that is there."))
		}
	}
	if strings.TrimSpace(r.What.Text) == "" && (r.What.Do == client.DoTask || r.What.Do == client.DoGoal) {
		fail("what", nui.T("Say what to do: the task or the goal."))
	}
	return r, p
}

// readPR reads "https://github.com/o/r/pull/12", "o/r#12" or "12".
func readPR(s string) (repo string, n int) {
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "https://"), "github.com/"), "/")
	if i := strings.Index(s, "/pull/"); i >= 0 {
		repo, s = s[:i], s[i+6:]
	} else if i := strings.LastIndex(s, "#"); i >= 0 {
		repo, s = s[:i], s[i+1:]
	}
	n, _ = strconv.Atoi(s)
	return repo, n
}

// ── The form ────────────────────────────────────────────────

// lastEditor is the editor last drawn (for the tests).
var lastEditor *editor

func editorView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	e := st.edit
	lastEditor = e
	// A step: its number and name, and one line saying what it means.
	part := func(n, label, hint string) {
		ui.Column(c).Gap(2).PaddingTop(10).Children(func() {
			ui.Text(c, n+"  "+label).FontSize(nui.FSSm).Bold().TextColor(k.Text)
			nui.Faint(c, hint)
		})
	}
	if e.where == "new" && (e.r.What.Do == client.DoHandoff || e.r.What.Do == client.DoReview) {
		e.r.What.Do = client.DoTask // only an agent that is there can be handed or reviewed
	}
	r, missing := e.rule()
	// missingAt says what the step is missing, under its fields, once
	// Save was pressed.
	missingAt := func(at string) {
		// (A schedule's bad expression is said beside it already.)
		if e.tried && missing.at == at && !(at == "when" && e.event == "schedule") {
			// Under the fields, on their left edge (a field row's label is 88 wide, its gap 10).
			ui.Text(c, missing.msg).FontSize(nui.FSXs).TextColor(k.RedFG).Padding(0, 0, 0, 98)
		}
	}
	nui.Card(c.Key("editor")).Padding(14, 16).Gap(8).Children(func() {
		title := nui.T("New rule")
		if e.r.ID != "" {
			title = nui.T("Edit rule")
		}
		ui.Text(c, title).FontSize(nui.FS).Bold().TextColor(k.Text)
		nui.FieldRow(c, nui.T("Name"), func() {
			nui.TextBox(c, &e.r.Name, nui.T("Optional")).Grow(1).MinWidth(0)
		})

		part("1", nui.T("When it starts"), nui.T("What starts the rule: a time, an event, or an agent finishing."))
		nui.FieldRow(c, nui.T("Event"), func() {
			nui.Dropdown(c, &e.event, translated(events), nui.DropdownOpts{})
		})
		whenFields(c, w, e)
		missingAt("when")

		part("2", nui.T("Where it works"), nui.T("Who does the work: an agent that is there, or a new one in a folder each time."))
		nui.FieldRow(c, nui.T("Work in"), func() {
			nui.Seg(c, &e.where, nui.Opts("new", nui.T("A new team each time"), "place", nui.T("An agent that is there")))
		})
		if e.where == "place" {
			nui.FieldRow(c, nui.T("Agent"), func() { agentPicker(c, w, &e.r.Where.Place) })
		} else {
			nui.FieldRow(c, nui.T("Shape"), func() {
				opts := nui.Opts(client.WorkflowSingle, nui.T("Single agent"), client.WorkflowLeadWorkers, nui.T("Lead + workers"), client.WorkflowVersions, nui.T("Best of versions"))
				switch e.r.Where.Shape {
				case client.WorkflowSingle, client.WorkflowLeadWorkers, client.WorkflowVersions:
				default:
					opts = append(opts, nui.Option{Value: e.r.Where.Shape, Label: shapeName(e.r.Where.Shape)})
				}
				nui.Dropdown(c, &e.r.Where.Shape, opts, nui.DropdownOpts{})
			})
			nui.FieldRow(c, nui.T("Folder"), func() {
				var opts []nui.Option
				known := false
				for _, pr := range w.Projects {
					opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
					known = known || pr.Path == e.r.Where.Dir
				}
				if !known && e.r.Where.Dir != "" {
					opts = append(opts, nui.Option{Value: e.r.Where.Dir, Label: e.r.Where.Dir})
				}
				nui.Dropdown(c, &e.r.Where.Dir, opts, nui.DropdownOpts{Placeholder: nui.T("Choose a folder")})
			})
			nui.FieldRow(c, nui.T("Agent"), func() {
				var opts []nui.Option
				for _, pr := range installed(w) {
					opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
				}
				nui.Dropdown(c, &e.lead, opts, nui.DropdownOpts{})
				if n := len(e.r.Where.Members); n > 1 && e.r.Where.Members[0].Program == e.lead {
					nui.Faint(c, nui.T("and {0} more", n-1))
				}
			})
			// The agent's permission: the picker every new agent has.
			nui.FieldRow(c, nui.T("Permissions"), func() {
				ui.Row(c).Width(220).Children(func() {
					nui.ModePicker(c.Key("rule-mode"), w, e.lead, &e.perm, nui.ModePickOpts{})
				})
			})
		}
		missingAt("where")

		part("3", nui.T("What it does"), nui.T("What that agent is asked to do each time."))
		nui.FieldRow(c, nui.T("Do"), func() {
			opts := nui.Opts(client.DoTask, nui.T("Start a task"), client.DoGoal, nui.T("Set the goal"))
			if e.where == "place" {
				opts = append(opts, nui.Opts(client.DoHandoff, nui.T("Hand over the result"), client.DoReview, nui.T("Review"))...)
			}
			nui.Seg(c, &e.r.What.Do, opts)
		})
		ph := nui.T("What should the agent do each time?")
		switch e.r.What.Do {
		case client.DoGoal:
			ph = nui.T("What should be true when it is done?")
		case client.DoHandoff:
			ph = nui.T("A note to go with the result (optional)")
		case client.DoReview:
			ph = nui.T("What the reviewer should look at (optional)")
		}
		if e.r.What.Do == client.DoReview {
			reviewFields(c, p, w, e)
		}
		nui.TextAreaBox(c, &e.r.What.Text, ph).Lines(3, 10).FontSize(nui.FSSm)
		missingAt("what")

		// The rule in one sentence, in the list's words.
		ui.Row(c).Gap(10).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).AlignItems(ui.Start).Children(func() {
			nui.SectLabel(c, nui.T("This rule")).Width(88).Shrink(0)
			ui.Text(c, Sentence(w, r)+detail(r.What)).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
		})

		ui.Row(c).Gap(6).PaddingTop(4).Children(func() {
			if e.err != "" {
				ui.Text(c, e.err).FontSize(nui.FSSm).TextColor(k.RedFG).Grow(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.edit = nil
			}
			if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Clicked() && !e.busy {
				save(p, st, e)
			}
		})
	})
}

func save(p *nui.Page, st *state, e *editor) {
	r, missing := e.rule()
	e.tried, e.err = true, ""
	if missing.msg != "" {
		return
	}
	e.busy = true
	var err error
	p.App.Do(func(ctx context.Context, s client.Source) error {
		x, er := source(s)
		if er == nil {
			_, er = x.SaveAutoRule(ctx, r)
		}
		err = er
		return nil
	}, func() {
		e.busy = false
		if err != nil {
			e.err = nui.ErrText(err)
			return
		}
		st.edit = nil
		p.App.Reload(rulesKey)
		p.App.Reload(runsKey)
	})
}

func translated(opts []nui.Option) []nui.Option {
	out := make([]nui.Option, len(opts))
	for i, o := range opts {
		o.Label = nui.T(o.Label)
		out[i] = o
	}
	return out
}

// whenFields are the chosen event's fields.
func whenFields(c *ui.Context, w *client.Workspace, e *editor) {
	k := nui.Tok(c)
	switch e.event {
	case "schedule":
		// Plain choices; the cron expression is behind Advanced (and
		// back: to the plain choice it reads as, if any).
		nui.FieldRow(c, nui.T("Repeat"), func() {
			if e.mode == "raw" {
				if nui.Btn(c, nui.T("Simple"), "", nui.BtnGhost, nui.BtnXs).Tooltip(nui.T("Back to every day, weekdays or weekly")).Clicked() {
					raw := e.raw
					e.readCron(raw)
					if e.mode == "raw" {
						e.mode = "daily"
					}
					e.raw = raw
				}
				return
			}
			nui.Seg(c, &e.mode, nui.Opts("daily", nui.T("Every day"), "weekdays", nui.T("Weekdays"), "weekly", nui.T("Weekly"), "hours", nui.T("Every N hours")))
			if nui.Btn(c, nui.T("Advanced"), "", nui.BtnGhost, nui.BtnXs).Tooltip(nui.T("Write a cron expression")).Clicked() {
				e.raw, e.mode = e.cron(), "raw"
			}
		})
		at := nui.T("At")
		if e.mode == "raw" {
			at = nui.T("Cron expression")
		}
		nui.FieldRow(c, at, func() {
			switch e.mode {
			case "weekly":
				nui.Dropdown(c, &e.day, translated(days), nui.DropdownOpts{})
				nui.TimeBox(c, &e.at, nui.T("At"))
			case "daily", "weekdays":
				nui.TimeBox(c, &e.at, nui.T("At"))
			case "hours":
				nui.TextBox(c, &e.hours, "6").Width(64)
				ui.Text(c, nui.T("hours")).FontSize(nui.FSSm).TextColor(k.Text)
			case "raw":
				nui.TextBox(c, &e.raw, "0 9 * * 1-5").Font(nui.Mono).Width(200)
			}
			if msg := cronErr(e.cron()); msg != "" {
				ui.Text(c, msg).FontSize(nui.FSXs).TextColor(k.RedFG)
			} else if cr, err := client.ParseCron(e.cron()); err == nil {
				if t := cr.Next(time.Now()); !t.IsZero() {
					nui.Faint(c, nui.T("Next {0}", nui.RunTime(t, true)))
				}
			}
		})
	case "git":
		nui.FieldRow(c, nui.T("Branch"), func() {
			nui.TextBox(c, &e.branch, nui.T("The current branch")).Font(nui.Mono).Width(240)
		})
	case "ci_failed":
		nui.FieldRow(c, nui.T("Branch"), func() {
			nui.TextBox(c, &e.branch, nui.T("Any branch")).Font(nui.Mono).Width(240)
		})
	case "files":
		nui.FieldRow(c, nui.T("Paths"), func() {
			nui.TextBox(c, &e.patterns, "src/**/*.go docs/*.md").Font(nui.Mono).Grow(1).MinWidth(0).Tooltip(nui.T("Globs, separated by spaces; ** spans folders. Empty: any file."))
		})
	case "webhook":
		nui.FieldRow(c, "", func() {
			if e.r.ID != "" && e.r.When.Token != "" {
				ui.Text(c, "POST /v1/hooks/"+e.r.ID+"?token="+e.r.When.Token).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2)
			} else {
				nui.Faint(c, nui.T("Its address and token show here once it is saved."))
			}
		})
	case "watch_pr":
		nui.FieldRow(c, nui.T("Pull request"), func() {
			nui.TextBox(c, &e.pr, "https://github.com/org/repo/pull/123").Font(nui.Mono).Grow(1).MinWidth(0)
		})
	case "watch_ci":
		nui.FieldRow(c, nui.T("Branch"), func() {
			nui.TextBox(c, &e.ref, "main").Font(nui.Mono).Width(240)
		})
	case "watch_deploy":
		nui.FieldRow(c, nui.T("Check"), func() {
			nui.TextBox(c, &e.command, "curl -fsS https://example.com/health").Font(nui.Mono).Grow(1).MinWidth(0).
				Tooltip(nui.T("A command run in the folder; the deploy is done when it exits 0."))
		})
	case "done":
		nui.FieldRow(c, nui.T("Agent"), func() { agentPicker(c, w, &e.r.When.Place) })
		nui.Faint(c, nui.T("Counts when a turn a person or a rule started ends, or the agent reports; work that goes round the same rules 3 times stops."))
	}
}

// reviewFields are a review's WHAT and WHO, the review sheet's choices:
// the agent itself (its program's own review command where it has one),
// another agent, or a new reviewer of a program and model.
func reviewFields(c *ui.Context, p *nui.Page, w *client.Workspace, e *editor) {
	nui.FieldRow(c, nui.T("What"), func() {
		nui.Seg(c, &e.rvWhat, nui.Opts(client.ReviewUncommitted, nui.T("Uncommitted changes"), client.ReviewBranch, nui.T("Against a branch"), client.ReviewCommit, nui.T("A commit")))
	})
	switch e.rvWhat {
	case client.ReviewBranch:
		nui.FieldRow(c, nui.T("Base branch"), func() { nui.TextBox(c, &e.rvBase, "main").Font(nui.Mono).Width(240) })
	case client.ReviewCommit:
		nui.FieldRow(c, nui.T("Commit"), func() { nui.TextBox(c, &e.rvCommit, nui.T("Commit")).Font(nui.Mono).Width(240) })
	}
	nui.FieldRow(c, nui.T("Who"), func() {
		opts := []nui.Option{{Value: whoSelf, Label: nui.T("Itself"), Hint: nui.T("Its own review command, else Paddock's brief")}}
		for _, a := range w.Agents {
			if a.Role == client.RoleSubagent || a.ID == e.r.Where.Place {
				continue
			}
			opts = append(opts, nui.Option{Value: a.ID, Label: agentLabel(w, a), Logo: a.Icon, Hint: a.ProgramName})
		}
		opts = append(opts, nui.Option{Value: whoNew, Label: nui.T("A new reviewer agent…"), Icon: "plus"})
		nui.Dropdown(c, &e.rvWho, opts, nui.DropdownOpts{})
	})
	if e.rvWho == whoNew {
		nui.FieldRow(c, "", func() {
			if ch := nui.SeatPicker(c.Key("rvseat"), p, nui.Seat{Agent: e.rvSeat, Step: true}, nui.SeatOpts{}); ch.Action == nui.SeatWrite {
				e.rvSeat = client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle}
			}
		})
	}
	nui.Faint(c, nui.T("Another agent's findings come back as a review card in the conversation, with Send back."))
}

// agentPicker chooses an agent that is there (not a sub-agent).
func agentPicker(c *ui.Context, w *client.Workspace, v *string) {
	var opts []nui.Option
	for _, a := range w.Agents {
		if a.Role == client.RoleSubagent {
			continue
		}
		opts = append(opts, nui.Option{Value: a.ID, Label: agentLabel(w, a), Hint: a.ProgramName})
	}
	nui.Dropdown(c, v, opts, nui.DropdownOpts{Placeholder: nui.T("Choose an agent")})
}
