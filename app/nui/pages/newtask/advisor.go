package newtask

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The advisor of a new team (client advisor.go): a strong model in a
// read-only session that the team's agents consult. The Executor +
// advisor workflow always has one; the other teams can add one.

// advisor is the form's advisor: on is "Add an advisor" on a team that is
// not Executor + advisor; spec its program, model and switches.
type advisor struct {
	on   bool
	spec client.AdvisorSpec
}

// wantsAdvisor says whether the team started has an advisor.
func (f *form) wantsAdvisor() bool {
	k := f.kind()
	return k == kAdvised || isTeam(k) && f.adv.on
}

// advisorSpec is the advisor the team asks for (nil: none).
func (f *form) advisorSpec() *client.AdvisorSpec {
	if !f.wantsAdvisor() {
		return nil
	}
	s, def := f.adv.spec, client.DefaultAdvisorSpec()
	if s.Cap <= 0 {
		s.Cap = def.Cap
	}
	if s.Rounds <= 0 {
		s.Rounds = def.Rounds
	}
	// Its done review is the rule "Add a review" (review.go).
	r := f.reviewRule()
	s.ReviewDone = r != nil && r.By.Session == client.ReviewByAdvisor
	return &s
}

// strongestFor is the strongest model the form offers for a program (the
// program's default when it offers none).
func strongestFor(w *client.Workspace, program string) string {
	var ids []string
	for _, m := range client.RunnableModels(w, program) {
		ids = append(ids, m.ID)
	}
	if s := client.StrongestModel(ids); s != "" {
		return s
	}
	return fromDefaults(w, "", program).Model
}

// fillAdvisor gives the advisor a program and model when it has none, or
// its program is not installed: Claude if installed, else the first one
// installed, on its strongest model.
func fillAdvisor(w *client.Workspace, f *form) {
	if p := programOf(w, f.adv.spec.Program); f.adv.spec.Program != "" && p != nil && p.Installed {
		return
	}
	prog := nth(w, 0)
	if p := programOf(w, "claude"); p != nil && p.Installed {
		prog = "claude"
	}
	f.adv.spec.Program, f.adv.spec.Model = prog, strongestFor(w, prog)
}

// labeledToggle is a switch with its sentence after it.
func labeledToggle(c *ui.Context, on *bool, label string) {
	k := nui.Tok(c)
	ui.Row(c).Gap(8).MinHeight(28).Children(func() {
		nui.Toggle(c, on).Label(label)
		ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
	})
}

// advisorRows are the advisor's row (program and model) and its two
// switches.
func advisorRows(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	fillAdvisor(w, f)
	s := &f.adv.spec
	var progOpts []nui.Option
	for _, x := range installed(w) {
		progOpts = append(progOpts, nui.Option{Value: x.ID, Label: x.Name, Logo: x.Icon})
	}
	program := func() {
		prog := s.Program
		if nui.Dropdown(c.Key("adv-prog"), &prog, progOpts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Agent program")}).Grow(1).
			Tooltip(nui.T("Agent program")).Changed() {
			s.Program, s.Model = prog, strongestFor(w, prog)
		}
	}
	model := func() {
		ui.Row(c).MinWidth(0).Children(func() {
			nui.ModelPicker(c.Key("adv-model"), &s.Model, client.RunnableModels(w, s.Program), "", 200).Grow(1).MaxWidth(1e5)
		})
	}
	// Read-only by what it is: its mode shows, fixed.
	mode := func() {
		ui.Row(c).Gap(8).MinWidth(0).Children(func() {
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
				ro := "plan"
				nui.ModePicker(c.Key("adv-mode"), w, s.Program, &ro, nui.ModePickOpts{Fixed: nui.T("An advisor only reads: it answers and changes nothing.")})
			})
			ui.Box(c).Grow(1).Basis(0)
		})
	}
	ui.Column(c.Key("advisor")).Gap(6).Padding(8, 0).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
		if narrow(c, p) {
			ui.Row(c).Children(func() { roleChip(c, nui.T("Advisor")) })
			ui.Row(c).Gap(8).MinWidth(0).Children(program)
			model()
			mode()
		} else {
			ui.Grid(c).ColumnTracks(ui.Fixed(116), ui.Fr(1), ui.Fr(1), ui.Fixed(28)).GapX(8).GapY(6).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Justify(ui.Start).Children(func() { roleChip(c, nui.T("Advisor")) })
				ui.Row(c).Gap(8).MinWidth(0).Children(program)
				model()
				ui.Box(c)
				ui.Box(c)
				ui.Column(c).ColumnSpan(2).MinWidth(0).Children(mode)
			})
		}
		labeledToggle(c.Key("adv-plan"), &s.ReviewPlan, nui.T("Review the plan before starting"))
	})
}

// addAdvisor is the switch that gives another team an advisor, then the
// advisor's rows while it is on.
func addAdvisor(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	ui.Column(c.Key("add-advisor")).MarginTop(6).PaddingTop(8).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
		labeledToggle(c, &f.adv.on, nui.T("Add an advisor"))
		if f.adv.on {
			advisorRows(c, p, w, f)
		}
	})
}
