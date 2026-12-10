package newtask

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// "Add a review" (添加审查): the rule on the team's agents
// that a reviewer looks when one reports done, its findings going back by
// themselves, at most two rounds (internal/team review.go). The reviewer
// is the advisor (when the team has one) or a new agent of a program and
// model; by default the advisor, else another vendor's program. It is on
// by default only in Executor + advisor; "Add an advisor" on another team
// does not turn it on.

// reviewWhen is the switch's state.
type reviewWhen struct {
	on, set bool   // set: the person turned it on or off
	by      string // client.ReviewByAdvisor or a program id
	model   string
}

// reviewOn says whether the team starts with the rule.
func (f *form) reviewOn() bool {
	if !f.rev.set {
		// on by default only in Executor + advisor, where the advisor is
		// the workflow; "Add an advisor" on another team leaves it as it
		// is (turning the advisor on turned this on with it)
		return f.kind() == kAdvised
	}
	return f.rev.on
}

// reviewRule is the rule the team asks for (nil: none).
func (f *form) reviewRule() *client.ReviewRuleInput {
	if !isTeam(f.kind()) || !f.reviewOn() {
		return nil
	}
	if f.rev.by == client.ReviewByAdvisor || f.rev.by == "" && f.wantsAdvisor() {
		if !f.wantsAdvisor() {
			return nil
		}
		return &client.ReviewRuleInput{By: client.ReviewBy{Session: client.ReviewByAdvisor}, Rounds: client.DefaultReviewRounds}
	}
	return &client.ReviewRuleInput{By: client.ReviewBy{Program: f.rev.by, Model: f.rev.model}, Rounds: client.DefaultReviewRounds}
}

// fillReviewer gives the switch a reviewer: the advisor when the team has
// one, else an installed program of another vendor than the lead's.
func fillReviewer(w *client.Workspace, f *form) {
	if f.rev.by == client.ReviewByAdvisor && f.wantsAdvisor() {
		return
	}
	if p := programOf(w, f.rev.by); p != nil && p.Installed {
		return
	}
	if f.wantsAdvisor() {
		f.rev.by = client.ReviewByAdvisor
		return
	}
	lead := ""
	if len(f.members) > 0 {
		lead = f.members[0].Program
	}
	prog := nth(w, 0)
	for _, p := range installed(w) {
		if p.ID != lead {
			prog = p.ID
			break
		}
	}
	f.rev.by, f.rev.model = prog, fromDefaults(w, "", prog).Model // its own default
}

// reviewWhenDone is the switch and, while on, the reviewer's row.
func reviewWhenDone(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	on := f.reviewOn()
	ui.Column(c.Key("review-when-done")).MarginTop(6).PaddingTop(8).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
		labeledToggle(c, &on, nui.T("Add a review"))
		if on != f.reviewOn() {
			f.rev.on, f.rev.set = on, true
		}
		if !on {
			return
		}
		fillReviewer(w, f)
		var opts []nui.Option
		if f.wantsAdvisor() {
			opts = append(opts, nui.Option{Value: client.ReviewByAdvisor, Label: nui.T("Advisor"), Icon: "bubble"})
		}
		for _, x := range installed(w) {
			opts = append(opts, nui.Option{Value: x.ID, Label: x.Name, Logo: x.Icon})
		}
		model := func() {
			if f.rev.by != client.ReviewByAdvisor {
				ui.Row(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					nui.ModelPicker(c.Key("rev-model"), &f.rev.model, client.RunnableModels(w, f.rev.by), "", 200).Grow(1).MaxWidth(1e5)
				})
			}
		}
		// Read-only by what it is: its mode shows, fixed.
		mode := func() {
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ro, prog := "plan", f.rev.by
				if prog == client.ReviewByAdvisor {
					prog = f.adv.spec.Program
				}
				nui.ModePicker(c.Key("rev-mode"), w, prog, &ro, nui.ModePickOpts{Fixed: nui.T("A reviewer only reads: it reports what it finds and changes nothing.")})
			})
		}
		model0 := model
		model = func() { model0(); mode() }
		thin := narrow(c, p) // a narrow window: the model on a row of its own
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			roleChip(c, nui.T("Reviewer"))
			by := f.rev.by
			if nui.Dropdown(c.Key("rev-by"), &by, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a reviewer")}).Grow(1).Basis(0).Changed() {
				f.rev.by, f.rev.model = by, ""
				if by != client.ReviewByAdvisor {
					f.rev.model = fromDefaults(w, "", by).Model
				}
			}
			if !thin {
				model()
			}
		})
		if thin {
			ui.Row(c).Gap(8).MinWidth(0).Children(model)
		}
		nui.Faint(c, nui.T("The reviewer looks when an agent reports done; its findings go back by themselves."))
	})
}
