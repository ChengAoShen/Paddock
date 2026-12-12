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

// The editor: the rule as one sentence, "当 [触发] 时，让 [谁] [做什么]".
// The trigger is two pickers, its kind (time, code, an agent, outside)
// and the trigger of that kind; who is an agent that is there or a new
// team each time; what is a task, a goal, a hand-off or a review. Under
// the sentence are the few fields the chosen ones need, then the task in
// a large box. What is missing is said beside Save.

// The trigger kinds.
const (
	kindTime     = "time"
	kindCode     = "code"
	kindAgent    = "agent"
	kindExternal = "external"
)

// triggerGroup is a kind of trigger and its triggers (the editor's
// trigger values: a schedule's mode, or an event).
type triggerGroup struct {
	kind, label string
	triggers    []nui.Option
}

// triggerGroups are the triggers by kind, in English.
func triggerGroups() []triggerGroup {
	return []triggerGroup{
		{kindTime, "At a time", nui.Opts("daily", "Every day", "weekdays", "Weekdays", "weekly", "Weekly", "hours", "Every N hours",
			"raw", "Custom (cron)", "deadline", "Before a deadline")},
		{kindCode, "In the code", nui.Opts("git", "New commits", "pr_opened", "A pull request is opened", "ci_failed", "CI fails",
			"files", "Files change", "watch_deploy", "A deploy check fails")},
		{kindAgent, "From an agent", nui.Opts("done", "An agent finishes", "idle_quota", "Quota is about to expire")},
		{kindExternal, "From outside", nui.Opts("webhook", "A webhook is called")},
	}
}

// kindOf is a trigger's kind ("" for one the editor does not know).
func kindOf(trig string) string {
	for _, g := range triggerGroups() {
		for _, o := range g.triggers {
			if o.Value == trig {
				return g.kind
			}
		}
	}
	return ""
}

// scheduleModes are the triggers that are a schedule's builder modes.
func scheduleMode(trig string) bool {
	switch trig {
	case "daily", "weekdays", "weekly", "hours", "raw":
		return true
	}
	return false
}

// trigger is the trigger chosen: a schedule's mode, else the event.
func (e *editor) trigger() string {
	if e.event == "schedule" {
		return e.mode
	}
	return e.event
}

// setTrigger chooses a trigger.
func (e *editor) setTrigger(t string) {
	if !scheduleMode(t) {
		e.event = t
		return
	}
	if t == "raw" && !(e.event == "schedule" && e.mode == "raw") {
		e.raw = e.cron() // the expression of what was chosen, to edit
	}
	e.event, e.mode = "schedule", t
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
	branch, patterns, pr, command string
	// follow: a PR or CI is followed until it is merged or passes (a
	// watch rule).
	follow bool
	// A deadline's: the schedule event it belongs to, the time typed
	// (dateTime) and the minutes before it to start; a quota rule's
	// provider ("" any).
	eventID, deadline, buffer, provider string
	where                               string // new | place
	lead                                string // the new team's agent program
	perm                                string // its permission mode (client.Modes)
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
	tomorrow := now.AddDate(0, 0, 1)
	e := &editor{r: r, mode: "daily", at: time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.Local), hours: "6", raw: "0 9 * * *", day: "1", where: "new",
		deadline: time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 18, 0, 0, 0, time.Local).Format(dateTime), buffer: "60"}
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
		// A watch is its code trigger followed to the end; a deploy's
		// check is a trigger of its own.
		switch x.Source {
		case "pr":
			e.event, e.follow, e.pr = "pr_opened", true, prRef(x)
		case "ci":
			e.event, e.follow, e.branch = "ci_failed", true, x.Ref
		case "deploy":
			e.event, e.command = "watch_deploy", x.Command
		default:
			e.event = "other"
		}
	case client.WhenDeadline:
		e.event, e.eventID = "deadline", x.EventID
		if !x.Deadline.IsZero() {
			e.deadline = x.Deadline.Local().Format(dateTime)
		}
		if x.BufferMinutes > 0 {
			e.buffer = strconv.Itoa(x.BufferMinutes)
		}
	case client.WhenIdleQuota:
		e.event, e.provider = "idle_quota", x.Provider
	case client.WhenGit, client.WhenFiles, client.WhenWebhook, client.WhenDone:
		e.event, e.branch, e.patterns = x.Kind, x.Branch, strings.Join(x.Patterns, " ")
	default:
		e.event = "other" // a newer Hub's: kept as it is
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

// dateTime is how a deadline is typed.
const dateTime = "2006-01-02 15:04"

// days are the week's days as cron counts them, Monday first.
func days() []nui.Option {
	return []nui.Option{{Value: "1", Label: "Monday"}, {Value: "2", Label: "Tuesday"}, {Value: "3", Label: "Wednesday"},
		{Value: "4", Label: "Thursday"}, {Value: "5", Label: "Friday"}, {Value: "6", Label: "Saturday"}, {Value: "0", Label: "Sunday"}}
}

func dayName(d string) string {
	for _, o := range days() {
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
	// The rule's WHEN as read, kept whole while its kind stays (what the
	// editor does not show: a time zone, intervals, overlap…).
	orig := e.r.When
	base := func(kind string) client.AutoWhen {
		if orig.Kind == kind {
			return orig
		}
		return client.AutoWhen{Kind: kind, Overlap: orig.Overlap, Cooldown: orig.Cooldown}
	}
	watch := func(source string) client.AutoWhen {
		w := base(client.WhenWatch)
		if w.Source != source {
			w = client.AutoWhen{Kind: client.WhenWatch, Overlap: orig.Overlap, Cooldown: orig.Cooldown}
		}
		w.Source = source
		return w
	}
	var w client.AutoWhen
	switch e.event {
	case "schedule":
		w = base(client.WhenSchedule)
		w.Cron, w.TZ = e.cron(), cmp.Or(w.TZ, localZone())
		if msg := cronErr(w.Cron); msg != "" {
			fail("when", msg)
		}
	case "deadline":
		w = base(client.WhenDeadline)
		w.EventID = e.eventID
		t, err := time.ParseInLocation(dateTime, strings.TrimSpace(e.deadline), time.Local)
		if err != nil {
			fail("when", nui.T("Give the deadline as a date and time: {0}.", "2026-12-20 18:00"))
		}
		w.Deadline = t
		if n, err := strconv.Atoi(strings.TrimSpace(e.buffer)); err == nil && n > 0 {
			w.BufferMinutes = n
		}
	case "git":
		w = base(client.WhenGit)
		w.Branch = strings.TrimSpace(e.branch)
	case "pr_opened":
		if e.follow {
			w = watch("pr")
			w.Repo, w.PR = readPR(e.pr)
			if w.PR == 0 {
				fail("when", nui.T("Give the pull request: its URL or number."))
			}
		} else {
			w = base(client.WhenGitHub)
			w.Events = []string{"pr_opened"}
		}
	case "ci_failed":
		if e.follow {
			w = watch("ci")
			w.Ref = strings.TrimSpace(e.branch)
			if w.Ref == "" {
				fail("when", nui.T("Give the branch whose CI to follow."))
			}
		} else {
			w = base(client.WhenGitHub)
			w.Events, w.Branch = []string{"ci_failed"}, strings.TrimSpace(e.branch)
		}
	case "files":
		w = base(client.WhenFiles)
		w.Patterns = strings.Fields(e.patterns)
	case "webhook":
		w = base(client.WhenWebhook)
	case "watch_deploy":
		w = watch("deploy")
		w.Command = strings.TrimSpace(e.command)
		if w.Command == "" {
			fail("when", nui.T("Give the command that checks the deploy."))
		}
	case "done":
		w = base(client.WhenDone)
		w.Place = orig.Place
		if w.Place == "" {
			fail("when", nui.T("Choose the agent whose finished work starts the rule."))
		}
	case "idle_quota":
		w = base(client.WhenIdleQuota)
		w.Provider = strings.TrimSpace(e.provider)
	default:
		w = orig // a kind the editor does not know: as it was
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

func editorView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	e := st.edit
	pageStateOf(p.App).lastEditor = e
	if e.where == "new" && (e.r.What.Do == client.DoHandoff || e.r.What.Do == client.DoReview) {
		e.r.What.Do = client.DoTask // only an agent that is there can be handed or reviewed
	}
	_, missing := e.rule()
	nui.Card(c.Key("editor")).Padding(14, 16).Gap(10).Children(func() {
		title := nui.T("New rule")
		if e.r.ID != "" {
			title = nui.T("Edit rule")
		}
		ui.Text(c, title).FontSize(nui.FS).Bold().TextColor(k.Text)
		sentenceRow(c, w, e)
		whenFields(c, w, e)
		if e.where == "new" {
			newTeamFields(c, w, e)
		}
		if e.r.What.Do == client.DoReview {
			reviewFields(c, p, w, e)
		}
		ph := nui.T("What should the agent do each time?")
		switch e.r.What.Do {
		case client.DoGoal:
			ph = nui.T("What should be true when it is done?")
		case client.DoHandoff:
			ph = nui.T("A note to go with the result (optional)")
		case client.DoReview:
			ph = nui.T("What the reviewer should look at (optional)")
		}
		nui.TextAreaBox(c, &e.r.What.Text, ph).Lines(5, 14).FontSize(nui.FS)
		nui.FieldRow(c, nui.T("Name"), func() {
			nui.TextBox(c, &e.r.Name, nui.T("Optional")).Grow(1).MinWidth(0).MaxWidth(420)
		})
		ui.Row(c).Gap(6).PaddingTop(4).Children(func() {
			switch {
			case e.err != "":
				ui.Text(c, e.err).FontSize(nui.FSSm).TextColor(k.RedFG).Grow(1).MinWidth(0)
			case e.tried && missing.msg != "":
				ui.Text(c, missing.msg).FontSize(nui.FSSm).TextColor(k.RedFG).Grow(1).MinWidth(0)
			default:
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

// sentenceRow is "当 [kind][trigger] 时，让 [who] [what]": the pickers
// read as one sentence, wrapping where the card is narrow.
func sentenceRow(c *ui.Context, w *client.Workspace, e *editor) {
	k := nui.Tok(c)
	word := func(s string) {
		ui.Text(c, s).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).Shrink(0)
	}
	ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		word(nui.T("Whenever"))
		// the kind, then the trigger of that kind
		groups := triggerGroups()
		kind := kindOf(e.trigger())
		var kinds []nui.Option
		for _, g := range groups {
			kinds = append(kinds, nui.Option{Value: g.kind, Label: nui.T(g.label)})
		}
		if kind == "" {
			// a kind of WHEN this editor does not know: shown, kept
			nui.Dropdown(c.Key("trigger"), new(string), []nui.Option{{Value: "other", Label: WhenText(w, e.r.When)}}, nui.DropdownOpts{Placeholder: WhenText(w, e.r.When)}).Label(nui.T("Trigger"))
		} else {
			chosen := kind
			nui.Dropdown(c.Key("kind"), &chosen, kinds, nui.DropdownOpts{}).Label(nui.T("Kind of trigger"))
			if chosen != kind {
				for _, g := range groups {
					if g.kind == chosen {
						e.setTrigger(g.triggers[0].Value)
						e.follow = false
					}
				}
				kind = chosen
			}
			trig := e.trigger()
			for _, g := range groups {
				if g.kind == kind {
					nui.Dropdown(c.Key("trigger"), &trig, translated(g.triggers), nui.DropdownOpts{}).Label(nui.T("Trigger"))
				}
			}
			if trig != e.trigger() {
				e.setTrigger(trig)
				e.follow = false
			}
		}
		word(nui.T(", have"))
		who := e.r.Where.Place
		if e.where == "new" {
			who = "new"
		}
		opts := agentOptions(w, "")
		opts = append(opts, nui.Option{Value: "new", Label: nui.T("A new team each time"), Icon: "plus"})
		nui.Dropdown(c.Key("who"), &who, opts, nui.DropdownOpts{Placeholder: nui.T("Choose an agent")}).Label(nui.T("Who"))
		if who == "new" {
			e.where = "new"
		} else if who != "" {
			e.where, e.r.Where.Place = "place", who
		}
		dos := nui.Opts(client.DoTask, nui.T("Start a task"), client.DoGoal, nui.T("Set the goal"))
		if e.where == "place" {
			dos = append(dos, nui.Opts(client.DoHandoff, nui.T("Hand over the result"), client.DoReview, nui.T("Review"))...)
		}
		nui.Dropdown(c.Key("do"), &e.r.What.Do, dos, nui.DropdownOpts{}).Label(nui.T("What it does"))
	})
}

// newTeamFields are a new team's: its folder, shape, agent and
// permissions, in one row where they fit.
func newTeamFields(c *ui.Context, w *client.Workspace, e *editor) {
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
		opts = nui.Opts(client.WorkflowSingle, nui.T("Single agent"), client.WorkflowLeadWorkers, nui.T("Lead + workers"), client.WorkflowVersions, nui.T("Best of versions"))
		switch e.r.Where.Shape {
		case client.WorkflowSingle, client.WorkflowLeadWorkers, client.WorkflowVersions:
		default:
			opts = append(opts, nui.Option{Value: e.r.Where.Shape, Label: shapeName(e.r.Where.Shape)})
		}
		nui.Dropdown(c, &e.r.Where.Shape, opts, nui.DropdownOpts{}).Label(nui.T("Shape"))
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
		ui.Row(c).Width(220).Children(func() {
			nui.ModePicker(c.Key("rule-mode"), w, e.lead, &e.perm, nui.ModePickOpts{})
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

// check is a checkbox with its words beside it, both flipping it.
func check(c *ui.Context, on *bool, label string) {
	k := nui.Tok(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.CheckBox(c, on, label)
		t := ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text).Cursor(ui.CursorPointer)
		if t.Clicked() {
			*on = !*on
		}
	})
}

// whenFields are the chosen trigger's fields.
func whenFields(c *ui.Context, w *client.Workspace, e *editor) {
	k := nui.Tok(c)
	switch e.event {
	case "schedule":
		at := nui.T("At")
		if e.mode == "raw" {
			at = nui.T("Cron expression")
		}
		nui.FieldRow(c, at, func() {
			switch e.mode {
			case "weekly":
				nui.Dropdown(c, &e.day, translated(days()), nui.DropdownOpts{})
				nui.TimeBox(c, &e.at, nui.T("At"))
			case "daily", "weekdays":
				nui.TimeBox(c, &e.at, nui.T("At"))
			case "hours":
				nui.TextBox(c, &e.hours, "6").Width(64)
				ui.Text(c, nui.T("hours")).FontSize(nui.FSSm).TextColor(k.Text)
			case "raw":
				nui.TextBox(c, &e.raw, "0 9 * * 1-5").Font(nui.Mono).Width(200).Tooltip(nui.T("minute hour day month weekday"))
			}
			if msg := cronErr(e.cron()); msg != "" {
				ui.Text(c, msg).FontSize(nui.FSXs).TextColor(k.RedFG)
			} else if cr, err := client.ParseCron(e.cron()); err == nil {
				if t := cr.Next(time.Now()); !t.IsZero() {
					nui.Faint(c, nui.T("Next {0}", nui.RunTime(t, true)))
				}
			}
		})
	case "deadline":
		nui.FieldRow(c, nui.T("Schedule event"), func() {
			opts := []nui.Option{{Value: "", Label: nui.T("None")}}
			found := e.eventID == ""
			for _, ev := range w.Events {
				if ev.DeadlineAt.IsZero() {
					continue
				}
				opts = append(opts, nui.Option{Value: ev.ID, Label: ev.Title, Hint: nui.FullTime(ev.DeadlineAt)})
				found = found || ev.ID == e.eventID
			}
			id := e.eventID
			nui.Dropdown(c, &id, opts, nui.DropdownOpts{Placeholder: nui.T("A deleted event")})
			if id != e.eventID {
				e.eventID = id
				for _, ev := range w.Events {
					if ev.ID == id {
						e.deadline = ev.DeadlineAt.Local().Format(dateTime)
						if ev.BufferMinutes > 0 {
							e.buffer = strconv.Itoa(ev.BufferMinutes)
						}
					}
				}
			}
			if !found {
				ui.Text(c, nui.T("Its schedule event was deleted")).FontSize(nui.FSXs).TextColor(k.RedFG)
			}
		})
		nui.FieldRow(c, nui.T("Deadline"), func() {
			nui.TextBox(c, &e.deadline, "2026-12-20 18:00").Font(nui.Mono).Width(160)
			nui.TextBox(c, &e.buffer, "60").Width(56)
			ui.Text(c, nui.T("minutes before, start")).FontSize(nui.FSSm).TextColor(k.Text)
		})
	case "git":
		nui.FieldRow(c, nui.T("Branch"), func() {
			nui.TextBox(c, &e.branch, nui.T("The current branch")).Font(nui.Mono).Width(240)
		})
	case "pr_opened":
		nui.FieldRow(c, "", func() { check(c, &e.follow, nui.T("Keep at it until it is merged")) })
		if e.follow {
			nui.FieldRow(c, nui.T("Pull request"), func() {
				nui.TextBox(c, &e.pr, "https://github.com/org/repo/pull/123").Font(nui.Mono).Grow(1).MinWidth(0)
			})
		}
	case "ci_failed":
		nui.FieldRow(c, nui.T("Branch"), func() {
			ph := nui.T("Any branch")
			if e.follow {
				ph = "main"
			}
			nui.TextBox(c, &e.branch, ph).Font(nui.Mono).Width(240)
			check(c, &e.follow, nui.T("Keep at it until it passes"))
		})
	case "files":
		nui.FieldRow(c, nui.T("Paths"), func() {
			nui.TextBox(c, &e.patterns, "src/**/*.go docs/*.md").Font(nui.Mono).Grow(1).MinWidth(0).Tooltip(nui.T("Globs, separated by spaces; ** spans folders. Empty: any file."))
		})
	case "watch_deploy":
		nui.FieldRow(c, nui.T("Check"), func() {
			nui.TextBox(c, &e.command, "curl -fsS https://example.com/health").Font(nui.Mono).Grow(1).MinWidth(0).
				Tooltip(nui.T("A command run in the folder; the deploy is done when it exits 0."))
		})
	case "webhook":
		if e.r.ID != "" && e.r.When.Token != "" {
			nui.FieldRow(c, nui.T("Address"), func() {
				ui.Text(c, "POST /v1/hooks/"+e.r.ID+"?token="+e.r.When.Token).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2)
			})
		}
	case "done":
		nui.FieldRow(c, nui.T("Agent"), func() {
			agentPicker(c, w, &e.r.When.Place).Tooltip(nui.T("Counts when a turn a person or a rule started ends, or the agent reports; work that goes round the same rules 3 times stops."))
		})
	case "idle_quota":
		nui.FieldRow(c, nui.T("Subscription"), func() {
			nui.TextBox(c, &e.provider, nui.T("Any")).Width(200).Tooltip(nui.T("When a subscription resets within a few hours with much of its quota unused"))
		})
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
		nui.Dropdown(c, &e.rvWho, opts, nui.DropdownOpts{}).Tooltip(nui.T("Another agent's findings come back as a review card in the conversation, with Send back."))
	})
	if e.rvWho == whoNew {
		nui.FieldRow(c, "", func() {
			if ch := nui.SeatPicker(c.Key("rvseat"), p, nui.Seat{Agent: e.rvSeat, Step: true}, nui.SeatOpts{}); ch.Action == nui.SeatWrite {
				e.rvSeat = client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle}
			}
		})
	}
}

// agentOptions are the agents that are there (not sub-agents), but skip.
func agentOptions(w *client.Workspace, skip string) []nui.Option {
	var opts []nui.Option
	for _, a := range w.Agents {
		if a.Role == client.RoleSubagent || a.ID == skip {
			continue
		}
		opts = append(opts, nui.Option{Value: a.ID, Label: agentLabel(w, a), Logo: a.Icon, Hint: a.ProgramName})
	}
	return opts
}

// agentPicker chooses an agent that is there (not a sub-agent).
func agentPicker(c *ui.Context, w *client.Workspace, v *string) ui.Element {
	return nui.Dropdown(c, v, agentOptions(w, ""), nui.DropdownOpts{Placeholder: nui.T("Choose an agent")})
}
