package graph

// A team's advisor on the graph (client/advisor.go): a card of its own
// beside the lead (layout.go places it), "Advisor · model", with a quiet
// dashed line to the lead. Its menu asks it a question about the lead's
// work (the answer shows in the lead's conversation), turns its reviews on
// and off, and removes it; the lead's menu adds one to a team without.

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// askDlg is the "Ask the advisor…" prompt.
type askDlg struct {
	open bool
	task string // the team
	lead string // the conversation asked about, where the answer shows
	text string
}

// AdvisorName is an advisor's card name: its role and its model.
func AdvisorName(a client.Agent) string {
	m := a.Model
	if m == "" {
		m = a.ProgramName
	}
	if m == "" {
		return nui.T("Advisor")
	}
	return nui.T("Advisor") + " · " + m
}

// CardName is an agent's name on the board's cards and lanes: an
// advisor's role and model, else nui.RoleName.
func CardName(a client.Agent) string {
	if a.Role == client.RoleAdvisor {
		return AdvisorName(a)
	}
	return nui.RoleName(a)
}

func findTask(w *client.Workspace, id string) *client.Task {
	for i := range w.Tasks {
		if w.Tasks[i].ID == id {
			return &w.Tasks[i]
		}
	}
	return nil
}

// advisorOps is the source's, when its teams can have an advisor.
func (g *gview) advisorOps() bool {
	_, ok := g.p.App.Backend().Source().(client.AdvisorOps)
	return ok && g.canFull
}

// advisorMenu is the advisor card's menu.
func (g *gview) advisorMenu(m *ui.Menu, a *client.Agent) {
	t := findTask(g.w, a.TaskID)
	if m.Item(nui.T("Open conversation")).Chosen() {
		g.act("open", a.ID)
	}
	if t == nil || t.Advisor == nil || !g.advisorOps() {
		return
	}
	if t.Lead != "" && m.Item(nui.T("Ask the advisor…")).Chosen() {
		g.s.ask = askDlg{open: true, task: t.ID, lead: t.Lead}
	}
	m.Separator()
	adv := *t.Advisor
	if m.Item(nui.T("Review the plan before starting")).Checked(adv.ReviewPlan).Chosen() {
		g.setAdvisor(t.ID, adv, !adv.ReviewPlan, adv.ReviewDone)
	}
	if m.Item(nui.T("Reviewed by {0} when done", nui.T("Advisor"))).Checked(adv.ReviewDone).Chosen() {
		g.setAdvisor(t.ID, adv, adv.ReviewPlan, !adv.ReviewDone)
	}
	m.Separator()
	if m.Item(nui.T("Remove the advisor")).Danger().Chosen() {
		id := t.ID
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.AdvisorOps)
			if !ok {
				return errUnsupported
			}
			return ops.RemoveAdvisor(ctx, id)
		}, nil)
	}
}

// setAdvisor turns the advisor's reviews on or off, its caps as they are.
func (g *gview) setAdvisor(taskID string, cur client.TaskAdvisor, plan, done bool) {
	spec := client.AdvisorSpec{ReviewPlan: plan, ReviewDone: done, Cap: cur.Cap, Rounds: cur.Rounds}
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.AdvisorOps)
		if !ok {
			return errUnsupported
		}
		return ops.SetAdvisor(ctx, taskID, spec)
	}, nil)
}

// canAddAdvisor says whether a's menu offers "Add an advisor…": a's the
// lead of a team without one.
func (g *gview) canAddAdvisor(a *client.Agent) bool {
	if a.Planned || IsAdvisor(a) || !g.advisorOps() {
		return false
	}
	t := findTask(g.w, a.TaskID)
	return t != nil && t.Lead == a.ID && t.Advisor == nil
}

// addAdvisor gives the lead's team an advisor: Claude where it is
// installed, else the lead's program; the Hub picks its strongest model.
func (g *gview) addAdvisor(a *client.Agent) {
	prog := a.Program
	for _, pr := range g.w.Programs {
		if pr.ID == "claude" && pr.Installed {
			prog = "claude"
		}
	}
	spec := client.DefaultAdvisorSpec()
	spec.Program = prog
	task := a.TaskID
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.AdvisorOps)
		if !ok {
			return errUnsupported
		}
		return ops.AddAdvisor(ctx, task, spec)
	}, nil)
}

// askDialog is the "Ask the advisor…" prompt: one question, sent off the
// UI thread; the answer shows in the lead's conversation later.
func (g *gview) askDialog() {
	c, s := g.c, g.s
	d := &s.ask
	if !d.open {
		return
	}
	send := func() {
		q := strings.TrimSpace(d.text)
		if q == "" {
			return
		}
		task, lead := d.task, d.lead
		*d = askDlg{}
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.AdvisorOps)
			if !ok {
				return errUnsupported
			}
			return ops.AskAdvisor(ctx, task, lead, q)
		}, func() { g.p.App.Toast(nui.T("The answer shows in the lead's conversation.")) })
	}
	nui.Modal(c, &d.open, nui.T("Ask the advisor"), 460, func() {
		ui.TextArea(c, &d.text).Lines(3, 8).FillWidth().AutoFocus().Label(nui.T("Question")).Placeholder(nui.T("What should the advisor look at?"))
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*d = askDlg{}
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Ask"), "", nui.BtnPrimary, nui.BtnMd).Disabled(strings.TrimSpace(d.text) == "").Clicked() {
			send()
		}
	}, nui.Busy(strings.TrimSpace(d.text) != ""))
	if !d.open {
		*d = askDlg{}
	}
}

// advisorLine is the advisor card's second row (its name has the model):
// its program, and how often it was consulted.
func (g *gview) advisorLine(a *client.Agent) string {
	line := a.ProgramName
	if t := findTask(g.w, a.TaskID); t != nil && t.Advisor != nil {
		switch n := t.Advisor.Consults; {
		case n == 1:
			line += " · " + nui.T("Consulted once")
		case n > 1:
			line += " · " + nui.T("Consulted {0} times", n)
		}
	}
	return line
}
