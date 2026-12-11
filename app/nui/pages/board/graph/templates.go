package graph

// Templates saved by the person (newtask's store, the start page's too):
// the "＋ New" menu makes their drafts under "From template", and a card's
// menu saves its team (itself and the agents under it, drafts or running)
// as one, by a name asked in a dialog.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/newtask"
)

// tplSave is the "Save as template" dialog.
type tplSave struct {
	open bool
	root string // the card whose team is saved
	name string
}

// customTemplateRows are the menu's rows of the saved team templates.
func (g *gview) customTemplateRows(at newWhere) []nmRow {
	var rows []nmRow
	for _, t := range newtask.Templates(g.p.App) {
		if !t.Team || len(t.Agents) == 0 {
			continue
		}
		tt := t
		rows = append(rows, nmRow{key: "ctpl:" + t.ID, icon: "stars_2", label: t.Name, hint: g.templateHint(t), group: nui.T("From template"),
			words: "template team saved 模板 团队 " + t.Name, run: func() { g.putDrafts(at, newtask.TemplateDrafts(g.w, tt), "", false) }})
	}
	return rows
}

// templateHint lists a template's agents: their names, else programs.
func (g *gview) templateHint(t newtask.Template) string {
	var names []string
	for _, a := range t.Agents {
		names = append(names, nonEmptyStr(a.Name, programName(g.w, a.Program)))
	}
	if t.Advisor != nil {
		names = append(names, nui.T("Advisor"))
	}
	return strings.Join(names, " · ")
}

func programName(w *client.Workspace, id string) string {
	for _, p := range w.Programs {
		if p.ID == id && p.Name != "" {
			return p.Name
		}
	}
	return id
}

// canSaveTemplate says whether a card's team can be saved: a team's
// member, not a sub-agent, a background task or an advisor.
func (g *gview) canSaveTemplate(a *client.Agent) bool {
	return a != nil && !g.p.Phone && a.Role != client.RoleSubagent && a.BgTask == "" && !IsAdvisor(a)
}

// askSaveTemplate opens the dialog for a card's team.
func (g *gview) askSaveTemplate(a *client.Agent) {
	name := a.Name
	if d := client.DraftOf(g.w, *a); d != nil {
		name = nonEmptyStr(d.Name, a.Name)
	}
	g.s.ts = tplSave{open: true, root: a.ID, name: name}
}

// teamOf is the team a card heads as a template's agents: the card first,
// then the agents (and drafts) under it, a level at a time; sub-agents and
// background tasks left out, an advisor its advisor.
func (g *gview) teamOf(rootID string) ([]newtask.TemplateAgent, *client.AdvisorSpec) {
	root := g.findAgent(rootID)
	if root == nil {
		return nil, nil
	}
	all := make([]*client.Agent, 0, len(g.w.Agents)+len(g.drafts))
	for i := range g.w.Agents {
		all = append(all, &g.w.Agents[i])
	}
	for i := range g.drafts {
		all = append(all, &g.drafts[i])
	}
	var out []newtask.TemplateAgent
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
func (g *gview) templateAgent(a *client.Agent) newtask.TemplateAgent {
	ta := newtask.TemplateAgent{Member: client.Member{Program: a.Program, Model: a.Model, Effort: a.Effort, Mode: a.Mode, Device: a.Device}}
	if a.Role == client.RoleReviewer {
		ta.Role = client.RoleReviewer
	}
	if d := client.DraftOf(g.w, *a); d != nil {
		ta.Name, ta.Duty, ta.Device = d.Name, d.Duty, d.Device
	} else if a.NameSource == "user" || a.NameSource == "delegate" {
		ta.Name = a.Name
	}
	return ta
}

// saveTemplateView is the dialog, while open.
func (g *gview) saveTemplateView() {
	c, s := g.c, g.s
	if !s.ts.open {
		return
	}
	agents, adv := g.teamOf(s.ts.root)
	if len(agents) == 0 {
		s.ts.open = false
		return
	}
	save := func() {
		name := strings.TrimSpace(s.ts.name)
		if name == "" {
			return
		}
		newtask.SaveTemplate(g.p.App, name, agents, adv)
		s.ts.open = false
		g.p.App.Toast(nui.T("Saved as template “{0}”", name))
	}
	summary := nui.T("{0} agents", len(agents))
	if len(agents) == 1 {
		summary = nui.T("One agent")
	}
	if adv != nil {
		summary += " · " + nui.T("an advisor")
	}
	nui.Modal(c.Key("tpl-save"), &s.ts.open, nui.T("Save as template"), 440, func() {
		nui.Faint(c, summary+": "+g.templateHint(newtask.Template{Agents: agents, Advisor: adv}))
		in := nui.TextBox(c.Key("tpl-name"), &s.ts.name, nui.T("Template name")).AutoFocus()
		if in.Submitted() {
			save()
		}
		nui.Faint(c, nui.T("It shows under “From template” in ＋ New and on the start page."))
	}, func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
			s.ts.open = false
		}
		if nui.Btn(c.Key("tpl-save-ok"), nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(strings.TrimSpace(s.ts.name) == "").Clicked() {
			save()
		}
	})
}
