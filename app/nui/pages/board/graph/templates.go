package graph

// Templates saved by the person (nui/newmenu's store):
// the "＋ New" menu makes their drafts under "From template", and a card's
// menu saves its team (itself and the agents under it, drafts or running)
// as one, by a name asked in a dialog.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

// canSaveTemplate says whether a card's team can be saved: a team's
// member, not a sub-agent, a background task or an advisor.
func (g *gview) canSaveTemplate(a *client.Agent) bool {
	return a != nil && !g.p.Phone && a.Role != client.RoleSubagent && a.BgTask == "" && !IsAdvisor(a)
}

// teamOf is the team a card heads as a template's agents: the card first,
// then the agents (and drafts) under it, a level at a time; sub-agents and
// background tasks left out, an advisor its advisor.
func (g *gview) teamOf(rootID string) ([]newmenu.TemplateAgent, *client.AdvisorSpec) {
	root := g.findAgent(rootID)
	if root == nil {
		return nil, nil
	}
	var all []*client.Agent
	for _, list := range [][]client.Agent{g.w().Agents, g.f().drafts} {
		for i := range list {
			all = append(all, &list[i])
		}
	}
	var out []newmenu.TemplateAgent
	var adv *client.AdvisorSpec
	seen := map[string]bool{root.ID: true}
	level := []*client.Agent{root}
	out = append(out, g.templateAgent(root))
	for len(level) > 0 && len(out) < 64 {
		var next []*client.Agent
		for _, p := range level {
			for _, a := range all {
				if seen[a.ID] || a.ParentID != p.ID || a.Role == client.RoleSubagent || a.BgTask != "" {
					continue
				}
				seen[a.ID] = true
				if IsAdvisor(a) {
					if adv == nil && p.ID == root.ID {
						spec := client.DefaultAdvisorSpec()
						spec.Program, spec.Model = a.Program, a.Model
						adv = &spec
					}
					continue
				}
				out = append(out, g.templateAgent(a))
				next = append(next, a)
			}
		}
		level = next
	}
	return out, adv
}

// templateAgent is an agent (or a draft) as a template keeps it.
func (g *gview) templateAgent(a *client.Agent) newmenu.TemplateAgent {
	ta := newmenu.TemplateAgent{Member: client.Member{Program: a.Program, Model: a.Model, Effort: a.Effort, Mode: a.Mode, Device: a.Device}}
	if a.Role == client.RoleReviewer {
		ta.Role = client.RoleReviewer
	}
	if d := client.DraftOf(g.w(), *a); d != nil {
		ta.Name, ta.Duty, ta.Device = d.Name, d.Duty, d.Device
	} else if a.NameSource == "user" || a.NameSource == "delegate" {
		ta.Name = a.Name
	}
	return ta
}

// askSaveTemplate asks for the name of a card's team, and saves it.
func (g *gview) askSaveTemplate(id string) {
	a := g.findAgent(id)
	if a == nil {
		return
	}
	agents, adv := g.teamOf(id)
	name := ui.NewSignal(a.Name)
	if d := client.DraftOf(g.w(), *a); d != nil {
		name.Set(nonEmptyStr(d.Name, a.Name))
	}
	summary := nui.T("{0} agents", len(agents))
	if len(agents) == 1 {
		summary = nui.T("One agent")
	}
	if adv != nil {
		summary += " · " + nui.T("an advisor")
	}
	hint := newmenu.TemplateHint(g.w(), newmenu.Template{Agents: agents, Advisor: adv})
	g.dialog(func(_ *gview, open *ui.Signal[bool]) {
		blank := func() bool { return strings.TrimSpace(name.Get()) == "" }
		save := func() {
			if blank() {
				return
			}
			newmenu.SaveTemplate(g.p.App, strings.TrimSpace(name.Peek()), agents, adv)
			open.Set(false)
			g.p.App.Toast(nui.T("Saved as template “{0}”", strings.TrimSpace(name.Peek())))
		}
		nui.Modal(open, nui.T("Save as template"), 440, func(func()) {
			nui.Faint(summary + ": " + hint)
			nui.TextBox(name, nui.T("Template name")).OnSubmit(save).AutoFocus()
			nui.Faint(nui.T("It shows under “From template” in ＋ New."))
		}, func(done func()) {
			ui.Spacer()
			nui.Btn(nui.T("Cancel"), "", nui.BtnGhost, nui.BtnSm).OnClick(done)
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(blank).OnClick(save)
		})
	})
}
