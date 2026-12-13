package plan

import (
	"cmp"
	"context"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// runList is a rule's recent runs (the newest 10), each with the
// conversation it started; named says each run's rule.
func runList(c *ui.Context, p *nui.Page, w *client.Workspace, runs []client.AutoRuleRun, named bool) {
	k := nui.Tok(c)
	ui.Column(c).Padding(0, 0, 0, 52).Gap(0).Children(func() {
		for i, r := range runs {
			if i >= 10 {
				break
			}
			ui.Row(c.Key(r.ID)).Gap(10).Padding(5, 0).AlignItems(ui.Center).Children(func() {
				nui.StatusDot(c, r.Status, 7)
				ui.Text(c, nui.RunTime(r.Started, true)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(nui.FullTime(r.Started)).Width(96).Shrink(0)
				sum := nui.T(r.Summary)
				if named {
					sum = nui.T(cmp.Or(r.RuleName, runKind(r.Kind))) + cmp.Or(map[bool]string{true: " · " + sum}[sum != ""], "")
				}
				ui.Text(c, cmp.Or(sum, statusText(r.Status))).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0).Tooltip(sum)
				if r.Session != "" && hasAgent(w, r.Session) {
					id := r.Session
					if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
						p.App.Go("/session/" + id)
					}
				}
			})
		}
	})
}

// confirmRun says what Run now will start, and starts it on a yes.
func confirmRun(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if st.run == nil {
		return
	}
	r, open := *st.run, true
	k := nui.Tok(c)
	nui.Modal(c, &open, nui.T("Run “{0}” now?", ruleLabel(r)), 460, func() {
		ui.Text(c, nui.T("This starts the work now, as if its time or event had come:")).FontSize(nui.FSSm).TextColor(k.Text2)
		ui.Text(c, Sentence(w, r)+detail(r.What)).FontSize(nui.FSSm).TextColor(k.Text)
	}, func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() || c.Shortcut(0, ui.KeyEscape) {
			open = false
		}
		if nui.Btn(c, nui.T("Run"), "", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Run") + ": " + ruleLabel(r)).Clicked() {
			open = false
			id := r.ID
			p.App.Do(func(ctx context.Context, s client.Source) error {
				x, err := source(s)
				if err != nil {
					return err
				}
				return x.RunAutoRule(ctx, id)
			}, func() {
				p.App.Reload(rulesKey)
				p.App.Reload(runsKey)
			})
		}
	})
	if !open {
		st.run = nil
	}
}

func hasAgent(w *client.Workspace, id string) bool {
	for _, a := range w.Agents {
		if a.ID == id {
			return true
		}
	}
	return false
}

func statusText(s client.Status) string {
	switch s {
	case client.StatusRunning:
		return nui.T("Running")
	case client.StatusWaiting:
		return nui.T("Waiting")
	case client.StatusError:
		return nui.T("Failed")
	case client.StatusStopped:
		return nui.T("Stopped")
	}
	return nui.T("Done")
}

func runKind(k string) string {
	if k == client.WorkflowPipeline {
		return "Pipeline"
	}
	return "Run"
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ── The rule in words ───────────────────────────────────────

// agentName is a place's name: a lead's is its team's (its task's title),
// another agent's its own.
func agentName(w *client.Workspace, id string) string {
	if id == "" {
		return nui.T("an agent not chosen yet") // the editor's, before one is chosen
	}
	for _, a := range w.Agents {
		if a.ID != id {
			continue
		}
		if a.Role == client.RoleLead {
			if t := taskTitle(w, a.TaskID); t != "" {
				return t
			}
		}
		return nui.RoleName(a)
	}
	return nui.T("An agent that is gone")
}

// agentLabel is an agent in the picker: its name and its team's.
func agentLabel(w *client.Workspace, a client.Agent) string {
	n := nui.RoleName(a) // the Hub's "lead" in the views' language
	if t := taskTitle(w, a.TaskID); t != "" && t != n {
		return n + " · " + t
	}
	return n
}

func taskTitle(w *client.Workspace, id string) string {
	for _, t := range w.Tasks {
		if t.ID == id {
			return t.Title
		}
	}
	return ""
}

// Sentence is a rule in one line, as the editor's pickers read: "When
// CI fails, have a new single agent in Paddock start a task".
func Sentence(w *client.Workspace, r client.AutoRule) string {
	when, where := WhenText(w, r.When), WhereText(w, r.Where)
	if r.When.Kind != client.WhenDone { // it starts with an agent's name
		when = midSentence(when)
	}
	if r.Where.Place == "" && r.Where.Dir != "" {
		where = midSentence(where)
	}
	return nui.T("When {0}, have {1} {2}", when, where, doText(r.What))
}

// midSentence is a phrase that starts a line, inside a sentence: in
// English its first word lower case ("Every day" → "every day"), a word
// in capitals ("CI", "PR") left as it is.
func midSentence(s string) string {
	r := []rune(s)
	if nui.Lang() != "en" || len(r) < 2 || !unicode.IsUpper(r[0]) || unicode.IsUpper(r[1]) {
		return s
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// doText is a rule's WHAT as the sentence's verb.
func doText(x client.AutoWhat) string {
	switch x.Do {
	case client.DoGoal:
		return nui.T("work towards the goal")
	case client.DoHandoff:
		return nui.T("take over the result")
	case client.DoReview:
		return nui.T("review the changes")
	}
	return nui.T("start a task")
}

// detail is ": " and the first line of the WHAT's text, or "".
func detail(x client.AutoWhat) string {
	t := strings.TrimSpace(x.Text)
	if t == "" {
		return ""
	}
	t = firstLine(t)
	if r := []rune(t); len(r) > 60 {
		t = string(r[:60]) + "…"
	}
	return nui.T("{0}: {1}", "", t)
}

// Blocked says why a rule can never start as it is (its agent is gone),
// or "".
func Blocked(w *client.Workspace, r client.AutoRule) string {
	gone := func(id string) bool { return id != "" && !hasAgent(w, id) }
	switch {
	case gone(r.Where.Place):
		return nui.T("Cannot run: the agent it gives work to is gone. Edit it to choose another.")
	case r.When.Kind == client.WhenDone && gone(r.When.Place):
		return nui.T("Cannot start: the agent it waits for is gone. Edit it to choose another.")
	}
	return ""
}

// Reason is why a rule's last firing did not run, in plain words (the
// Hub's words when there are none).
func Reason(e string) string {
	switch {
	case strings.HasPrefix(e, "stopped a loop"):
		return nui.T("This rule would go round in a loop, so it stopped")
	case strings.HasPrefix(e, "its last run") && strings.HasSuffix(e, "is still going"):
		return nui.T("Skipped: its last run was still going")
	case strings.Contains(e, " is gone"):
		return nui.T("Its agent is gone")
	case strings.Contains(e, "no such file or directory"):
		return nui.T("Its folder is missing")
	}
	return nui.T(e)
}

// WhenText is a rule's WHEN in a few words.
func WhenText(w *client.Workspace, x client.AutoWhen) string {
	switch x.Kind {
	case client.WhenSchedule:
		return cronText(x.Cron)
	case client.WhenGit:
		return nui.T("New commits on {0}", cmp.Or(x.Branch, nui.T("the current branch")))
	case client.WhenGitHub:
		if len(x.Events) == 1 && x.Events[0] == "pr_opened" {
			return nui.T("A pull request is opened")
		}
		if x.Branch != "" {
			return nui.T("CI fails on {0}", x.Branch)
		}
		return nui.T("CI fails")
	case client.WhenFiles:
		if len(x.Patterns) > 0 {
			return nui.T("Files change: {0}", strings.Join(x.Patterns, " "))
		}
		return nui.T("Files change")
	case client.WhenWebhook:
		return nui.T("A webhook is called")
	case client.WhenWatch:
		switch x.Source {
		case "pr": // "?": the editor's, before it is given
			pr := "?"
			if x.PR != 0 {
				pr = strconv.Itoa(x.PR)
			}
			return nui.T("PR #{0} changes, until it is merged", pr)
		case "ci":
			return nui.T("CI of {0} fails, until it passes", cmp.Or(x.Ref, "?"))
		}
		return nui.T("The deploy check fails, until it passes")
	case client.WhenDone:
		return nui.T("{0} finishes its work", agentName(w, x.Place))
	case client.WhenIdleQuota:
		if x.Provider != "" {
			return nui.T("{0} quota is about to expire unused", x.Provider)
		}
		return nui.T("Quota is about to expire unused")
	case client.WhenDeadline:
		if x.Deadline.IsZero() {
			return nui.T("Before a deadline")
		}
		return nui.T("Before the deadline {0}", nui.RunTime(x.Deadline, true))
	}
	return x.Kind
}

// WhereText is a rule's WHERE in a few words.
func WhereText(w *client.Workspace, x client.AutoWhere) string {
	if x.Place != "" || x.Dir == "" {
		return agentName(w, x.Place) // no folder: an agent, maybe not chosen yet
	}
	folder := path.Base(strings.TrimRight(x.Dir, "/"))
	for _, pr := range w.Projects {
		if pr.Path == x.Dir || pr.ID == x.Dir {
			folder = pr.Name
		}
	}
	return nui.T("A new {0} in {1}", shapeName(x.Shape), folder)
}

// WhatText is a rule's WHAT in a few words.
func WhatText(x client.AutoWhat) string {
	switch x.Do {
	case client.DoGoal:
		return nui.T("Set the goal")
	case client.DoHandoff:
		return nui.T("Hand over the result")
	case client.DoReview:
		return nui.T("Review")
	}
	return nui.T("Start a task")
}

func shapeName(s string) string {
	switch s {
	case client.WorkflowLeadWorkers:
		return nui.T("lead + workers")
	case client.WorkflowVersions:
		return nui.T("set of versions")
	case client.WorkflowReview:
		return nui.T("implement + review loop")
	case client.WorkflowPipeline:
		return nui.T("pipeline")
	case client.WorkflowSingle, "":
		return nui.T("single agent")
	}
	return s
}
