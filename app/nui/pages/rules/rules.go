// Package rules is the Rules page (规则): what starts work by itself. A
// rule reads as one sentence, "when [trigger], have [who] [do what]"
// (client.AutoRule; the Hub runs them). The page lists them one a row
// (a switch, the sentence, how it is doing, ⋯ with Run now, Edit,
// Duplicate and Delete; its recent runs fold under it), and edits one in
// the sentence editor (editor.go). With none, five examples fill the
// editor in one click. On a phone it is one column: read, switch, run
// now.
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
	"unicode"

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

// state is the page's: the rule being edited (nil: none), the rule
// whose Run now waits for a yes (nil: none), and the rules whose runs
// are unfolded.
type state struct {
	edit *editor
	run  *client.AutoRule
	err  string
	open map[string]bool
}

// anExample is a rule to start from, one click: the editor opens with it
// filled in and the person picks the folder or the agents.
type anExample struct {
	label string
	rule  client.AutoRule
}

// examples are the empty page's, in English.
func examples() []anExample {
	return []anExample{
		{"Every morning, run the tests and fix what fails", client.AutoRule{
			When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * *"},
			What: client.AutoWhat{Do: client.DoTask, Text: "Run the tests. Fix whatever fails, run them again, and open a PR when they pass."}}},
		{"When CI fails, have an agent fix it", client.AutoRule{
			When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"ci_failed"}},
			What: client.AutoWhat{Do: client.DoTask, Text: "CI failed. Find the cause in the log, fix it, and open a PR."}}},
		{"When a PR is opened, have a reviewer look at it", client.AutoRule{
			When: client.AutoWhen{Kind: client.WhenGitHub, Events: []string{"pr_opened"}},
			What: client.AutoWhat{Do: client.DoTask, Text: "Review the new pull request: read the change, run it, and leave comments on what should change."}}},
		{"When an agent finishes, hand its work to a reviewer", client.AutoRule{
			When: client.AutoWhen{Kind: client.WhenDone},
			What: client.AutoWhat{Do: client.DoHandoff, Text: "Review the change before it is merged."}}},
		{"When quota is about to expire, start the queued work", client.AutoRule{
			When: client.AutoWhen{Kind: client.WhenIdleQuota},
			What: client.AutoWhat{Do: client.DoTask, Text: "Quota that would go unused is about to reset. Take the next unfinished item from the project's plan or TODO and work on it."}}},
	}
}

// example is examples()[i] in the page's language.
func example(i int) client.AutoRule {
	r := examples()[i].rule
	r.What.Text = nui.T(r.What.Text)
	return r
}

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
		} else {
			st.err = nui.ErrText(err)
		}
		done(err)
	})
}

// can is what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// editable: this device makes and changes rules (a computer that may use
// the Hub in full).
func editable(p *nui.Page, w *client.Workspace) bool { return !p.Phone && can(w, "full") }

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c).Gap(16)
	st := ui.Local(root, "rules", func() state { return state{open: map[string]bool{}} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		if pageStateOf(p.App).pending != nil && editable(p, w) {
			st.edit = newEditor(w, *pageStateOf(p.App).pending)
			pageStateOf(p.App).pending = nil
		}
		if p.Phone {
			if !p.SystemBar {
				ui.Text(c, nui.T("Rules")).FontSize(26).Bold().Padding(6, 0, 4, 0).TextColor(nui.Tok(c).Text)
			}
		} else {
			nui.PageHead(c, nui.T("Rules"), "", func() {
				if st.edit == nil && editable(p, w) && nui.Btn(c, "＋ "+nui.T("New rule"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					st.edit = newEditor(w, client.AutoRule{})
				}
			}).MarginBottom(0) // the column's gap is the head's
		}
		if st.edit != nil {
			editorView(c, p, st, w)
		}
		list(c, p, st, w)
		confirmRun(c, p, st, w)
	})
}

// list is the rules, one row each, and the runs of no rule listed.
func list(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	k := nui.Tok(c)
	d := nui.Load(p.App, rulesKey, loadRules)
	runs := nui.Load(p.App, runsKey, loadRuns)
	byRule := map[string][]client.AutoRuleRun{}
	if runs.Ready && runs.Err == nil {
		for _, r := range runs.Value {
			byRule[r.Rule] = append(byRule[r.Rule], r)
		}
	}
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
				ui.Text(c, nui.T("No rules yet")).FontSize(nui.FSSm).TextColor(k.Text2)
				if !editable(p, w) {
					return // making one is the desktop's
				}
				ui.Row(c).Gap(8).Wrap().Children(func() {
					for i, x := range examples() {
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
		known := map[string]bool{}
		ui.Column(c).Dividers(1, k.Hairline).Children(func() {
			for _, r := range d.Value {
				known[r.ID] = true
				row(c, p, st, w, r, byRule[r.ID])
			}
			// Runs of no rule here: a pipeline's, or a deleted rule's.
			var other []client.AutoRuleRun
			for id, rs := range byRule {
				if !known[id] {
					other = append(other, rs...)
				}
			}
			if len(other) > 0 {
				otherRuns(c, p, st, w, other)
			}
		})
	})
}

// narrow is a column too narrow for a row's sentence beside its status
// and menu: they go under it.
func narrow(c *ui.Context, p *nui.Page) bool {
	ww, _ := c.Size()
	return p.Phone || (ww > 0 && ww < 760)
}

// ruleLabel names a rule for assistive technology and the tests.
func ruleLabel(r client.AutoRule) string { return cmp.Or(nui.T(r.Name), r.ID) }

func row(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.AutoRule, runs []client.AutoRuleRun) {
	k := nui.Tok(c)
	on := nui.Chosen(p.App, "rule-on:"+r.ID, !r.Disabled) // the switch stays where it was put while it saves
	small := narrow(c, p)
	name := ruleLabel(r)
	ui.Column(c.Key(r.ID)).Padding(10, 0).Gap(6).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			tg := nui.Toggle(c, &on).Tooltip(nui.T("On")).Label(nui.T("On") + ": " + name)
			if !can(w, "full") {
				tg.Disabled(true)
			}
			if tg.Changed() && can(w, "full") {
				id, now := r.ID, on
				doErr(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.EnableAutoRule(ctx, id, now) },
					nui.Choose(p.App, "rule-on:"+id, !now, now))
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				line := ui.Text(c, Sentence(w, r)).FontSize(nui.FS).TextColor(k.Text).MaxLines(2).Tooltip(r.What.Text)
				if r.Disabled {
					line.TextColor(k.Text3)
				}
				if r.Name != "" {
					nui.Faint(c, nui.T(r.Name)).SingleLine()
				}
				switch {
				case Blocked(w, r) != "":
					ui.Text(c, Blocked(w, r)).FontSize(nui.FSXs).TextColor(k.RedFG)
				case r.Ended != "":
					ui.Text(c, nui.T("Ended: {0}", nui.T(r.Ended))).FontSize(nui.FSXs).TextColor(k.Text3)
				case r.LastError != "":
					ui.Text(c, Reason(r.LastError)).FontSize(nui.FSXs).TextColor(k.RedFG).Tooltip(r.LastError)
				}
			})
			if !small {
				statusPill(c, r)
				foldButton(c, st, r.ID, name, len(runs))
				moreMenu(c, p, st, w, r)
			}
		})
		if small {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 0, 0, 52).Children(func() {
				statusPill(c, r)
				ui.Spacer(c)
				foldButton(c, st, r.ID, name, len(runs))
				moreMenu(c, p, st, w, r)
			})
		}
		if st.open[r.ID] {
			runList(c, p, w, runs, false)
		}
	})
}

// statusPill is how a rule is doing: running, failed or succeeded last,
// else when it runs next; grey when off.
func statusPill(c *ui.Context, r client.AutoRule) {
	text, tone, tip := nui.T("Not run yet"), nui.ToneGray, ""
	switch {
	case r.Disabled:
		text, tip = nui.T("Off"), nui.T("Off: it does not start by itself")
	case r.Ended != "":
		text = nui.T("Ended")
	case !r.LastRun.IsZero() && r.LastStatus == client.StatusRunning:
		text, tone, tip = nui.T("Running"), nui.ToneOK, nui.FullTime(r.LastRun)
	case !r.LastRun.IsZero() && r.LastStatus == client.StatusError:
		text, tone, tip = nui.T("Last run failed"), nui.ToneError, nui.FullTime(r.LastRun)
	case !r.NextRun.IsZero():
		text, tip = nui.T("Next {0}", nui.RunTime(r.NextRun, true)), nui.FullTime(r.NextRun)
		if !r.LastRun.IsZero() {
			tip = nui.T("Last run succeeded {0}", nui.AgoText(r.LastRun))
		}
	case !r.LastRun.IsZero():
		text, tip = nui.T("Last run succeeded"), nui.FullTime(r.LastRun)
	}
	pill := nui.Pill(c, text, tone).Shrink(0)
	if tip != "" {
		pill.Tooltip(tip)
	}
}

// foldButton unfolds a rule's recent runs (none: no button).
func foldButton(c *ui.Context, st *state, id, name string, n int) {
	if n == 0 {
		ui.Box(c).Width(28).Shrink(0)
		return
	}
	icon := "chevron.down"
	if st.open[id] {
		icon = "chevron.up"
	}
	if nui.IconBtn(c, icon, nui.T("Recent runs")+" ("+strconv.Itoa(n)+")", 12).Label(nui.T("Recent runs") + ": " + name).Clicked() {
		st.open[id] = !st.open[id]
	}
}

// moreMenu is a rule's ⋯: Run now, Edit, Duplicate, Delete (only Run now
// on a phone or without full use of the Hub).
func moreMenu(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, r client.AutoRule) {
	edit := editable(p, w)
	if !can(w, "approve") {
		return
	}
	menu := func(m *ui.Menu) {
		if m.Item(nui.T("Run now")).Chosen() {
			rr := r
			st.run = &rr
		}
		if !edit {
			return
		}
		if m.Item(nui.T("Edit")).Chosen() {
			st.edit = newEditor(w, r)
		}
		if m.Item(nui.T("Duplicate")).Chosen() {
			st.edit = newEditor(w, duplicate(r))
		}
		m.Separator()
		if m.Item(nui.T("Delete")).Chosen() {
			id := r.ID
			do(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.DeleteAutoRule(ctx, id) }, nil)
		}
	}
	nui.IconBtn(c, "more", nui.T("More")+": "+ruleLabel(r), 14).PopoverMenuButton(menu, nui.MenuLook(c))
}

// duplicate is a new rule like r: no id, its own webhook token, off
// until it is turned on, nothing it has done.
func duplicate(r client.AutoRule) client.AutoRule {
	out := client.AutoRule{Name: r.Name, When: r.When, Where: r.Where, What: r.What, Disabled: true}
	if out.Name != "" {
		out.Name = nui.T("{0} (copy)", nui.T(r.Name))
	}
	out.When.Token = "" // the Hub makes a new one
	out.When.Events = append([]string(nil), r.When.Events...)
	out.When.Patterns = append([]string(nil), r.When.Patterns...)
	out.Where.Members = append([]client.Member(nil), r.Where.Members...)
	return out
}

// otherRuns is the runs of no rule listed, folded in one row.
func otherRuns(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, runs []client.AutoRuleRun) {
	k := nui.Tok(c)
	const id = "-other"
	ui.Column(c.Key(id)).Padding(10, 0).Gap(6).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, nui.T("Other runs")).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).Tooltip(nui.T("Pipelines, and rules that were deleted"))
			foldButton(c, st, id, nui.T("Other runs"), len(runs))
			ui.Box(c).Width(28).Shrink(0)
		})
		if st.open[id] {
			runList(c, p, w, runs, true)
		}
	})
}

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
