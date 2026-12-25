package graph

// A team's advisor on the graph (client/advisor.go): a card of its own
// beside the lead (layout.go places it), "Advisor · model", with a quiet
// dashed line to the lead. Its menu asks it a question about the lead's
// work (the answer shows in the lead's conversation), turns its reviews on
// and off, and removes it; the lead's menu adds one to a team without.

import (
	"context"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// asking is a question to a team's advisor: the team, and the conversation
// asked about, where the answer shows.
type asking struct{ task, lead string }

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

// advisorOps says whether teams here can have an advisor.
func (g *gview) advisorOps() bool { return g.hasTeam() && g.full() }

// asksOf is what advisor a can be asked about; nil: nothing.
func (g *gview) asksOf(a client.Agent) *asking {
	t := findTask(g.w(), a.TaskID)
	if !IsAdvisor(&a) || t == nil || t.Advisor == nil || t.Lead == "" || !g.advisorOps() {
		return nil
	}
	return &asking{t.ID, t.Lead}
}

// advisorMenu is the advisor card's menu.
func (g *gview) advisorMenu(m *nui.Menu, a *client.Agent) {
	t := findTask(g.w(), a.TaskID)
	m.Item(nui.T("Open conversation")).OnClick(func() { g.act("open", a.ID) })
	if t == nil || t.Advisor == nil || !g.advisorOps() {
		return
	}
	if q := g.asksOf(*a); q != nil {
		m.Item(nui.T("Ask the advisor…")).OnClick(func() { g.askAdvisor(q) })
	}
	m.Separator()
	id, adv := t.ID, *t.Advisor
	m.Item(nui.T("Review the plan before starting")).Checked(adv.ReviewPlan).OnClick(func() { g.setAdvisor(id, adv, !adv.ReviewPlan, adv.ReviewDone) })
	m.Item(nui.T("Reviewed by {0} when done", nui.T("Advisor"))).Checked(adv.ReviewDone).OnClick(func() { g.setAdvisor(id, adv, adv.ReviewPlan, !adv.ReviewDone) })
	m.Separator()
	m.Item(nui.T("Remove the advisor")).Danger().OnClick(func() {
		g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.RemoveAdvisor(ctx, id) }, nil)
	})
}

// setAdvisor turns the advisor's reviews on or off, its caps as they are.
func (g *gview) setAdvisor(taskID string, cur client.TaskAdvisor, plan, done bool) {
	spec := client.AdvisorSpec{ReviewPlan: plan, ReviewDone: done, Cap: cur.Cap, Rounds: cur.Rounds}
	g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.SetAdvisor(ctx, taskID, spec) }, nil)
}

// canAddAdvisor says whether a's menu offers "Add an advisor…": a's the
// lead of a team without one.
func (g *gview) canAddAdvisor(a *client.Agent) bool {
	if a.Planned || IsAdvisor(a) || !g.advisorOps() {
		return false
	}
	t := findTask(g.w(), a.TaskID)
	return t != nil && t.Lead == a.ID && t.Advisor == nil
}

// addAdvisor gives the lead's team an advisor: Claude where it is
// installed, else the lead's program; the Hub picks its strongest model.
func (g *gview) addAdvisor(a *client.Agent) {
	spec, task := client.DefaultAdvisorSpec(), a.TaskID
	spec.Program = g.advisorProgram(a.Program)
	g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.AddAdvisor(ctx, task, spec) }, nil)
}

// askAdvisor is the "Ask the advisor…" prompt: one question, sent off the
// UI thread; the answer shows in the lead's conversation later.
func (g *gview) askAdvisor(to *asking) {
	if to == nil {
		return
	}
	text := ui.NewSignal("")
	typed := func() bool { return strings.TrimSpace(text.Get()) != "" }
	g.dialog(func(_ *gview, open *ui.Signal[bool]) {
		nui.Modal(open, nui.T("Ask the advisor"), 460, func(func()) {
			nui.TextAreaBox(text, nui.T("What should the advisor look at?")).Lines(3, 8).Style(style.Width(style.Fill)).AutoFocus().Label(nui.T("Question"))
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Ask"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return !typed() }).OnClick(func() {
				q := strings.TrimSpace(text.Peek())
				done()
				g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.AskAdvisor(ctx, to.task, to.lead, q) },
					func() { g.p.App.Toast(nui.T("The answer shows in the lead's conversation.")) })
			})
		}, nui.Busy(typed))
	})
}

// advisorLine is the advisor card's second row (its name has the model):
// its program, and how often it was consulted.
func (g *gview) advisorLine(a *client.Agent) string {
	line := a.ProgramName
	if t := findTask(g.w(), a.TaskID); t != nil && t.Advisor != nil {
		switch n := t.Advisor.Consults; {
		case n == 1:
			line += " · " + nui.T("Consulted once")
		case n > 1:
			line += " · " + nui.T("Consulted {0} times", n)
		}
	}
	return line
}
