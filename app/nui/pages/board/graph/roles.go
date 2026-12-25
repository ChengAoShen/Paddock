package graph

import (
	"context"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// roleItems are a running agent's "Set as lead / member / reviewer": a role
// asks first.
func (g *gview) roleItems(m *nui.Menu, a *client.Agent) {
	if !g.full() || a.Role == client.RoleSubagent || IsAdvisor(a) || a.Planned {
		return
	}
	reviewer := g.reviews(a.ID) != ""
	cur := client.DraftWorker
	switch {
	case reviewer:
		cur = client.DraftReviewer
	case a.ParentID == "" || a.Role == client.RoleLead:
		cur = client.DraftLead
	}
	can := g.hasTeam()
	m.Separator()
	for _, r := range []struct {
		role, label string
		ok          bool
	}{
		{client.DraftLead, "Set as lead", can && client.CanDetach(g.w(), a.ID)},
		{client.DraftWorker, "Set as member", can && (cur == client.DraftLead || reviewer)},
		{client.DraftReviewer, "Set as reviewer", can && a.ParentID != "" && !reviewer},
	} {
		m.Item(nui.T(r.label)).Checked(cur == r.role).Disabled(!r.ok && cur != r.role).OnClick(func() {
			if cur != r.role {
				g.askRole(a.ID, r.role)
			}
		})
	}
}

// reviews is the agent id reviews by a rule (its session), or "".
func (g *gview) reviews(id string) string {
	for _, t := range g.w().Tasks {
		for _, r := range t.Reviews {
			if r.By == id && r.Of != "" {
				return r.Of
			}
		}
	}
	return ""
}

// askRole asks before a running agent's role changes, and changes it.
func (g *gview) askRole(id, role string) {
	a := agentByID(g.w(), id)
	if a == nil {
		return
	}
	name := nui.RoleName(*a)
	var title, what string
	switch {
	case role == client.DraftLead:
		title, what = nui.T("Make {0} a lead?", name), nui.T("It leaves its team with the agents under it and leads them as a team of its own. Both agents are told.")
	case role == client.DraftReviewer:
		pn := ""
		if p := agentByID(g.w(), a.ParentID); p != nil {
			pn = nui.RoleName(*p)
		}
		title, what = nui.T("Make {0} a reviewer?", name), nui.T("When {0} reports done, {1} reviews its changes first.", pn, name)
	case g.reviews(id) != "":
		title, what = nui.T("Make {0} a member?", name), nui.T("It no longer reviews before the work is reported done.")
	default:
		title, what = nui.T("Make {0} a member?", name), nui.T("Choose the agent it works under next.")
	}
	g.dialog(func(d *gview, open *ui.Signal[bool]) {
		nui.Modal(open, title, 440, func(func()) {
			ui.Text(what).Style(style.FontSize(nui.FSSm), style.TextColor(d.k.Text))
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Change"), "", nui.BtnPrimary, nui.BtnMd).OnClick(func() {
				done()
				g.applyRole(*a, role)
			})
		})
	})
}

func (g *gview) applyRole(a client.Agent, role string) {
	review := func(of string) func(ctx context.Context, ops client.TeamAPI) error {
		return func(ctx context.Context, ops client.TeamAPI) error {
			return ops.SetReviewRule(ctx, of, client.ReviewRuleInput{By: client.ReviewBy{Session: a.ID}, Rounds: client.DefaultReviewRounds})
		}
	}
	drop := func(of string) func(ctx context.Context, ops client.TeamAPI) error {
		return func(ctx context.Context, ops client.TeamAPI) error { return ops.DropReviewRule(ctx, of) }
	}
	of := g.reviews(a.ID)
	switch {
	case role == client.DraftLead:
		g.detach(a.ID)
	case role == client.DraftReviewer:
		g.pushUndo(nui.T("Role"), func(g *gview) { g.team(drop(a.ParentID), nil) })
		g.team(review(a.ParentID), nil)
	case of != "":
		g.pushUndo(nui.T("Role"), func(g *gview) { g.team(review(of), nil) })
		g.team(drop(of), nil)
	default:
		g.moveUnder(a.ID)
	}
}
