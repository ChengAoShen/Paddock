// Package rules is the Rules page (规则): what starts work by itself. A
// rule is WHEN → WHERE → WHAT (client.AutoRule; the Hub runs them). The
// page lists them (when · where · what, a switch, the last run and the
// next, Run now, Edit, Delete), edits one in a plain form of three parts
// (editor.go), and lists the recent runs with the conversation each
// started. On a phone it is one column: read, switch, run now.
//
// Another page opens the editor filled in with Edit(r) before it goes to
// "/rules" (the new-task page's "Automatic rule" card).
package rules

import (
	"cmp"
	"context"
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "rules", Title: "Rules", View: view})
}

const (
	rulesKey = "auto-rules"
	runsKey  = "auto-rule-runs"
)

// state is the page's: the rule being edited (nil: none), and the rule
// whose Run now waits for a yes (nil: none).
type state struct {
	edit *editor
	run  *client.AutoRule
	err  string
}

// examples are rules to start from, one click each: the editor opens
// with them filled in and the person picks the folder or the agents.
var examples = []struct {
	label string
	rule  client.AutoRule
}{
	{"Update dependencies every night at 3 and open a PR", client.AutoRule{
		When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 3 * * *"},
		What: client.AutoWhat{Do: client.DoTask, Text: "Update the dependencies, run the tests, and open a PR if they pass."}}},
	{"When CI fails on main, have an agent fix it", client.AutoRule{
		When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"ci_failed"}, Branch: "main"},
		What: client.AutoWhat{Do: client.DoTask, Text: "CI failed on main. Find the cause in the log, fix it, and open a PR."}}},
	{"When an agent finishes, hand its work to a security review", client.AutoRule{
		When: client.AutoWhen{Kind: client.WhenDone},
		What: client.AutoWhat{Do: client.DoHandoff, Text: "Review the change for security problems before it is merged."}}},
}

// example is examples[i] in the page's language.
func example(i int) client.AutoRule {
	r := examples[i].rule
	r.What.Text = nui.T(r.What.Text)
	return r
}

// pending is a rule another page asked to edit (Edit).

// Edit opens the editor on r (a new rule when r.ID is empty) the next
// time the Rules page shows.
func Edit(a *nui.App, r client.AutoRule) { pageStateOf(a).pending = &r }

func source(s client.Source) (client.WorkspaceAPI, error) {
	r, ok := s.(client.WorkspaceAPI)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return r, nil
}

func loadRules(ctx context.Context, s client.Source) ([]client.AutoRule, error) {
	r, err := source(s)
	if err != nil {
		return nil, err
	}
	return r.AutoRules(ctx)
}

func loadRuns(ctx context.Context, s client.Source) ([]client.AutoRuleRun, error) {
	r, err := source(s)
	if err != nil {
		return nil, err
	}
	return r.AutoRuleRuns(ctx, "")
}

// do runs an action on the rules, then reads them again.
func do(p *nui.Page, st *state, act func(ctx context.Context, r client.WorkspaceAPI) error, after func()) {
	doErr(p, st, act, func(err error) {
		if err == nil && after != nil {
			after()
		}
	})
}

// doErr is do for an action whose caller hears of a failure too.
func doErr(p *nui.Page, st *state, act func(ctx context.Context, r client.WorkspaceAPI) error, done func(error)) {
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		r, err := source(s)
		if err != nil {
			return err
		}
		return act(ctx, r)
	}, func(err error) {
		if err == nil {
			st.err = ""
			p.App.Reload(rulesKey)
			p.App.Reload(runsKey)
		}
		done(err)
	})
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c).Gap(16)
	st := ui.Local(root, "rules", func() state { return state{} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		if pageStateOf(p.App).pending != nil && !p.Phone {
			st.edit = newEditor(w, *pageStateOf(p.App).pending)
			pageStateOf(p.App).pending = nil
		}
		if p.Phone {
			if !p.SystemBar {
				ui.Text(c, nui.T("Rules")).FontSize(26).Bold().Padding(6, 0, 4, 0).TextColor(nui.Tok(c).Text)
			}
		} else {
			nui.PageHead(c, nui.T("Rules"), nui.T("A rule gives an agent work by itself: when something happens (a time, an event, an agent finishing), the agent you chose starts the work you wrote down. Rules run on the Hub."), func() {
				if st.edit == nil && nui.Btn(c, "＋ "+nui.T("New rule"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					st.edit = newEditor(w, client.AutoRule{})
				}
			}).MarginBottom(0) // the column's gap is the head's
		}
		if st.edit != nil {
			editorView(c, p, st, w)
		}
		list(c, p, st, w)
		runsView(c, p, w)
		confirmRun(c, p, st, w)
	})
}

// list is the rules, one row each.
func list(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	d := nui.Load(p.App, rulesKey, loadRules)
	nui.Card(c).Padding(6, 16).Children(func() {
		switch {
		case !d.Ready:
			ui.Text(c, nui.T("Loading…")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10, 0)
			return
		case d.Err != nil:
			msg := nui.ErrText(d.Err)
			if errors.Is(d.Err, client.ErrUnsupported) || errors.Is(d.Err, client.ErrOldHub) {
				msg = nui.T("This Hub's version has no rules yet; they work once it is updated.")
			}
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10, 0)
			return
		case len(d.Value) == 0:
			ui.Column(c).Gap(10).Padding(12, 0).Children(func() {
				ui.Text(c, nui.T("No rules yet. A rule starts work at a time, on an event, or when an agent finishes.")).FontSize(nui.FSSm).TextColor(k.Text2)
				if p.Phone {
					return // making one is the desktop's
				}
				nui.Faint(c, nui.T("Start from an example; you pick the folder or the agents:"))
				ui.Row(c).Gap(8).Wrap().Children(func() {
					for i, x := range examples {
						if nui.Btn(c.Key(x.label), nui.T(x.label), "", nui.BtnDefault, nui.BtnSm).Clicked() {
							st.edit = newEditor(w, example(i))
						}
					}
				})
			})
			return
		}
		if st.err != "" {
			ui.Text(c, st.err).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(8, 0, 0, 0)
		}
		ui.Column(c).Dividers(1, k.Hairline).Children(func() {
			for _, r := range d.Value {
				row(c, p, st, w, r)
			}
		})
	})
}

// narrow is a column too narrow for a row's text beside its run and
// buttons: they go under the text.
func narrow(c *ui.Context, p *nui.Page) bool {
	ww, _ := c.Size()
	return p.Phone || (ww > 0 && ww < 900)
}

func row(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.AutoRule) {
	k := nui.Tok(c)
	on := nui.Chosen(p.App, "rule-on:"+r.ID, !r.Disabled) // the switch stays where it was put while it saves
	small := narrow(c, p)
	buttons := func() {
		runNow(c, p, st, r)
		if p.Phone {
			return // editing is the desktop's
		}
		if nui.Btn(c, nui.T("Edit"), "", nui.BtnDefault, nui.BtnXs).Label(nui.T("Edit") + ": " + r.Name).Clicked() {
			st.edit = newEditor(w, r)
		}
		if nui.Btn(c, nui.T("Delete"), "", nui.BtnDefault, nui.BtnXs).Label(nui.T("Delete") + ": " + r.Name).Clicked() {
			id := r.ID
			do(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.DeleteAutoRule(ctx, id) }, nil)
		}
	}
	ui.Row(c.Key(r.ID)).Gap(12).Padding(10, 0).AlignItems(ui.Start).Children(func() {
		if nui.Toggle(c, &on).Tooltip(nui.T("On")).Label(nui.T("On") + ": " + r.Name).Changed() {
			id, now := r.ID, on
			doErr(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.EnableAutoRule(ctx, id, now) },
				nui.Choose(p.App, "rule-on:"+id, !now, now))
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			name := ui.Text(c, nui.T(r.Name)).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine()
			if r.Disabled {
				name.TextColor(k.Text3)
			}
			ui.Text(c, Sentence(w, r)).FontSize(nui.FSXs).TextColor(k.Text2)
			if t := strings.TrimSpace(r.What.Text); t != "" {
				nui.Faint(c, firstLine(t)).SingleLine().Tooltip(t)
			}
			switch {
			case Blocked(w, r) != "":
				ui.Text(c, Blocked(w, r)).FontSize(nui.FSXs).TextColor(k.RedFG)
			case r.Ended != "":
				ui.Text(c, nui.T("Ended: {0}", nui.T(r.Ended))).FontSize(nui.FSXs).TextColor(k.Text3)
			case r.LastError != "":
				ui.Text(c, Reason(r.LastError)).FontSize(nui.FSXs).TextColor(k.RedFG).Tooltip(r.LastError)
			}
			if small {
				ui.Row(c).Gap(8).PaddingTop(4).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() { lastRun(c, r) })
					ui.Row(c).Gap(6).Shrink(0).Children(buttons)
				})
			}
		})
		if small {
			return
		}
		ui.Column(c).Width(150).Shrink(0).Gap(3).Children(func() { lastRun(c, r) })
		ui.Row(c).Gap(6).Shrink(0).Children(buttons)
	})
}

// lastRun is how the rule's last run went, and when it runs next.
func lastRun(c *ui.Context, r client.AutoRule) {
	k := nui.Tok(c)
	if !r.LastRun.IsZero() {
		ui.Row(c).Gap(6).Children(func() {
			nui.StatusDot(c, cmp.Or(r.LastStatus, client.StatusDone), 7)
			ui.Text(c, statusText(r.LastStatus)+" · "+nui.AgoText(r.LastRun)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Tooltip(nui.FullTime(r.LastRun))
		})
	} else {
		ui.Text(c, nui.T("Not run yet")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
	}
	if r.Disabled {
		ui.Text(c, nui.T("Off: it does not start by itself")).FontSize(nui.FSXs).TextColor(k.Text3)
	} else if !r.NextRun.IsZero() {
		ui.Text(c, nui.T("Next {0}", nui.RunTime(r.NextRun, true))).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(nui.FullTime(r.NextRun))
	}
}

// runNow asks first (confirmRun): running a rule sets a real agent to
// work.
func runNow(c *ui.Context, p *nui.Page, st *state, r client.AutoRule) {
	if nui.Btn(c, nui.T("Run now"), "", nui.BtnDefault, nui.BtnXs).Tooltip(nui.T("As if its time or event had come")).Label(nui.T("Run now") + ": " + r.Name).Clicked() {
		st.run = &r
	}
}

// confirmRun says what Run now will start, and starts it on a yes.
func confirmRun(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	if st.run == nil {
		return
	}
	r, open := *st.run, true
	k := nui.Tok(c)
	nui.Modal(c, &open, nui.T("Run “{0}” now?", nui.T(r.Name)), 460, func() {
		ui.Text(c, nui.T("This starts the work now, as if its time or event had come:")).FontSize(nui.FSSm).TextColor(k.Text2)
		ui.Text(c, WhereText(w, r.Where)+"  →  "+WhatText(r.What)+detail(r.What)).FontSize(nui.FSSm).TextColor(k.Text)
	}, func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() || c.Shortcut(0, ui.KeyEscape) {
			open = false
		}
		if nui.Btn(c, nui.T("Run"), "", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Run") + ": " + r.Name).Clicked() {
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

// runsView is the recent runs of every rule (and pipeline), each with
// the conversation it started.
func runsView(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	d := nui.Load(p.App, runsKey, loadRuns)
	if !d.Ready || d.Err != nil || len(d.Value) == 0 {
		return
	}
	nui.GroupHead(c, nui.T("Recent runs"))
	nui.Card(c).Padding(6, 16).Children(func() {
		ui.Column(c).Dividers(1, k.Hairline).Children(func() {
			for i, r := range d.Value {
				if i >= 20 {
					break
				}
				ui.Row(c.Key(r.ID)).Gap(10).Padding(9, 0).Children(func() {
					nui.StatusDot(c, r.Status, 7)
					when := ui.Text(c, nui.RunTime(r.Started, true)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(nui.FullTime(r.Started))
					when.Width(96).Shrink(0)
					name := nui.T(cmp.Or(r.RuleName, runKind(r.Kind)))
					if narrow(c, p) {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
							if r.Summary != "" {
								nui.Faint(c, nui.T(r.Summary)).SingleLine()
							}
						})
					} else {
						ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Width(220).Shrink(0)
						ui.Text(c, nui.T(r.Summary)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0)
					}
					if r.Session != "" && hasAgent(w, r.Session) {
						id := r.Session
						if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
							p.App.Go("/session/" + id)
						}
					}
				})
			}
		})
	})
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

// Sentence is a rule in one line: when → where → what, as the list and
// the editor's foot say it.
func Sentence(w *client.Workspace, r client.AutoRule) string {
	return WhenText(w, r.When) + "  →  " + WhereText(w, r.Where) + "  →  " + WhatText(r.What)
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
