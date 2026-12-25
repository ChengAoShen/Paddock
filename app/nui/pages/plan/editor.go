package plan

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The editor of a rule: when it starts (its trigger, of the clock or of
// something that happens), who does it (an agent that is there, or a new
// team each time) and what (a task, a goal, a hand-off or a review). This
// file is the form's values and how a rule is read into them; torule.go
// makes the rule again; ruleform.go draws the fields.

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

// scheduleMode: the trigger is one of a schedule's builder modes.
func scheduleMode(trig string) bool {
	switch trig {
	case "daily", "weekdays", "weekly", "hours", "raw":
		return true
	}
	return false
}

// trigger is the trigger chosen: a schedule's mode, else the event.
func (e editor) trigger() string {
	if e.event == "schedule" {
		return e.mode
	}
	return e.event
}

// setTrigger chooses a trigger.
func (e *editor) setTrigger(t string) {
	e.follow = false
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
	// zone is the rule's time zone: its own, else 我的时区 (a schedule's
	// times and a deadline are in it; never "").
	zone string
	// who is 交给谁 (target.go): a new team each time, or Where.Place.
	who  target
	lead string // the new team's agent program
	perm string // its permission mode (client.Modes)
	// A review's WHAT (uncommitted, branch, commit) and WHO (self, new or
	// an agent's id), as in the review sheet.
	rvWhat, rvBase, rvCommit, rvWho string
	rvSeat                          client.Agent
}

// whenDT is how a deadline is typed.
const whenDT = "2006-01-02 15:04"

// problem is what the form is missing and the step it is in (when,
// where, what).
type problem struct{ at, msg string }

func newEditor(w *client.Workspace, r client.AutoRule) editor {
	// New rules on every device default to 我的时区; a rule keeps its own.
	zone := client.ZoneOr(w, r.When.TZ)
	now := time.Now().In(nui.ZoneLoc(zone))
	tomorrow := now.AddDate(0, 0, 1)
	e := editor{r: r, zone: zone, mode: "daily", at: time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.Local), hours: "6", raw: "0 9 * * *", day: "1",
		deadline: time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 18, 0, 0, 0, tomorrow.Location()).Format(whenDT), buffer: "60"}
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
			e.deadline = x.Deadline.In(nui.ZoneLoc(e.zone)).Format(whenDT)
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
	e.who = newTarget(w, r.Where.Place)
	if r.What.Do == client.DoHandoff || r.What.Do == client.DoReview {
		e.who.to = toExisting // whoever it is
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

// setWho takes who does it; only an agent that is there can be handed a
// result or asked for a review.
func (e *editor) setWho(x who) {
	e.who, e.r.Where.Place = x.target, x.session
	if x.to == toNew && (e.r.What.Do == client.DoHandoff || e.r.What.Do == client.DoReview) {
		e.r.What.Do = client.DoTask
	}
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
func (e editor) review() *client.ReviewInput {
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
