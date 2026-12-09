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
	"context"
	"errors"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "rules", Title: "Rules", MaxWidth: 1080, View: view})
}

const (
	rulesKey = "auto-rules"
	runsKey  = "auto-rule-runs"
)

// state is the page's: the rule being edited (nil: none).
type state struct {
	edit *editor
	err  string
}

// pending is a rule another page asked to edit (Edit).
var pending *client.AutoRule

// Edit opens the editor on r (a new rule when r.ID is empty) the next
// time the Rules page shows.
func Edit(r client.AutoRule) { pending = &r }

func source(s client.Source) (client.AutoRules, error) {
	r, ok := s.(client.AutoRules)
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
func do(p *nui.Page, st *state, act func(ctx context.Context, r client.AutoRules) error, after func()) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		r, err := source(s)
		if err != nil {
			return err
		}
		return act(ctx, r)
	}, func() {
		st.err = ""
		p.App.Reload(rulesKey)
		p.App.Reload(runsKey)
		if after != nil {
			after()
		}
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
		if pending != nil && !p.Phone {
			st.edit = newEditor(w, *pending)
			pending = nil
		}
		if p.Phone {
			if !p.SystemBar {
				ui.Text(c, nui.T("Rules")).FontSize(26).Bold().Padding(6, 0, 4, 0).TextColor(nui.Tok(c).Text)
			}
		} else {
			nui.PageHead(c, nui.T("Rules"), nui.T("Work that starts by itself, on the Hub: at a time, on an event, or when an agent finishes."), func() {
				if st.edit == nil && nui.Btn(c, "＋ "+nui.T("New rule"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					st.edit = newEditor(w, client.AutoRule{})
				}
			})
		}
		if st.edit != nil {
			editorView(c, p, st, w)
		}
		list(c, p, st, w)
		runsView(c, p, w)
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
				msg = nui.T("This Hub cannot keep rules yet: update Paddock on the Hub.")
			}
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10, 0)
			return
		case len(d.Value) == 0:
			ui.Text(c, nui.T("No rules yet. A rule starts work at a time, on an event, or when an agent finishes.")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10, 0)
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
	on := !r.Disabled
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
			do(p, st, func(ctx context.Context, x client.AutoRules) error { return x.DeleteAutoRule(ctx, id) }, nil)
		}
	}
	ui.Row(c.Key(r.ID)).Gap(12).Padding(10, 0).AlignItems(ui.Start).Children(func() {
		if nui.Toggle(c, &on).Tooltip(nui.T("On")).Label(nui.T("On") + ": " + r.Name).Changed() {
			id, now := r.ID, on
			do(p, st, func(ctx context.Context, x client.AutoRules) error { return x.EnableAutoRule(ctx, id, now) }, nil)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			name := ui.Text(c, nui.T(r.Name)).FontSize(nui.FSSm).Bold().TextColor(k.Text).SingleLine()
			if r.Disabled {
				name.TextColor(k.Text3)
			}
			ui.Text(c, WhenText(w, r.When)+"  →  "+WhereText(w, r.Where)+"  →  "+WhatText(r.What)).FontSize(nui.FSXs).TextColor(k.Text2)
			if t := strings.TrimSpace(r.What.Text); t != "" {
				nui.Faint(c, firstLine(t)).SingleLine()
			}
			switch {
			case r.Ended != "":
				ui.Text(c, nui.T("Ended: {0}", nui.T(r.Ended))).FontSize(nui.FSXs).TextColor(k.Text3)
			case r.LastError != "":
				ui.Text(c, nui.T(r.LastError)).FontSize(nui.FSXs).TextColor(k.RedFG)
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
			nui.StatusDot(c, nonEmpty(r.LastStatus, client.StatusDone), 7)
			ui.Text(c, statusText(r.LastStatus)+" · "+nui.AgoText(r.LastRun)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Tooltip(nui.FullTime(r.LastRun))
		})
	} else {
		ui.Text(c, nui.T("Not run yet")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
	}
	if !r.NextRun.IsZero() && !r.Disabled {
		ui.Text(c, nui.T("Next {0}", nui.RunTime(r.NextRun, true))).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(nui.FullTime(r.NextRun))
	}
}

func runNow(c *ui.Context, p *nui.Page, st *state, r client.AutoRule) {
	if nui.Btn(c, nui.T("Run now"), "", nui.BtnDefault, nui.BtnXs).Tooltip(nui.T("As if its time or event had come")).Label(nui.T("Run now") + ": " + r.Name).Clicked() {
		id := r.ID
		p.App.Do(func(ctx context.Context, s client.Source) error {
			x, err := source(s)
			if err != nil {
				return err
			}
			if err := x.RunAutoRule(ctx, id); err != nil {
				return err
			}
			return nil
		}, func() {
			p.App.Reload(rulesKey)
			p.App.Reload(runsKey)
		})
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
					name := nui.T(nonEmpty(r.RuleName, runKind(r.Kind)))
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

func nonEmpty[T ~string](xs ...T) T {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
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
	for _, a := range w.Agents {
		if a.ID != id {
			continue
		}
		if a.Role == client.RoleLead {
			if t := taskTitle(w, a.TaskID); t != "" {
				return t
			}
		}
		return a.Name
	}
	return nui.T("An agent that is gone")
}

// agentLabel is an agent in the picker: its name and its team's.
func agentLabel(w *client.Workspace, a client.Agent) string {
	if t := taskTitle(w, a.TaskID); t != "" && t != a.Name {
		return a.Name + " · " + t
	}
	return a.Name
}

func taskTitle(w *client.Workspace, id string) string {
	for _, t := range w.Tasks {
		if t.ID == id {
			return t.Title
		}
	}
	return ""
}

// WhenText is a rule's WHEN in a few words.
func WhenText(w *client.Workspace, x client.AutoWhen) string {
	switch x.Kind {
	case client.WhenSchedule:
		return cronText(x.Cron)
	case client.WhenGit:
		return nui.T("New commits on {0}", nonEmpty(x.Branch, nui.T("the current branch")))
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
		case "pr":
			return nui.T("PR #{0} changes, until it is merged", x.PR)
		case "ci":
			return nui.T("CI of {0} fails, until it passes", x.Ref)
		}
		return nui.T("The deploy check fails, until it passes")
	case client.WhenDone:
		return nui.T("{0} finishes its work", agentName(w, x.Place))
	}
	return x.Kind
}

// WhereText is a rule's WHERE in a few words.
func WhereText(w *client.Workspace, x client.AutoWhere) string {
	if x.Place != "" {
		return agentName(w, x.Place)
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
		return nui.T("Review (not available yet)")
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
