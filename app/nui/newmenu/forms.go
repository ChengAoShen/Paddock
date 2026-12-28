package newmenu

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// taskPane is the task's form: where, what, how and who; the rest is under
// More.
func (m *menu) taskPane() {
	p := m.p
	nui.SectLabel(nui.T("Project"))
	ProjectField(p, m.proj.Get, m.np, func(dir string) { m.proj.Set(dir) })
	// A pipeline's agents go by their stages.
	ui.Show(func() bool { return m.x.shape() != kPipeline }, m.nameField)
	nui.SectLabel(nui.T("What to do"))
	nui.TextAreaBox(m.prompt, func() string {
		if !alone(m.x.shape()) {
			return nui.T("What should it do? Say it in a sentence") // these need it
		}
		return nui.T("What should the agent do? You can leave it empty")
	}).OnPaste(m.x.ats.Paste(p.App)).AutoFocus().Style(s.MinHeight(72))
	nui.SectLabel(nui.T("How"))
	m.howField()
	ui.Show(func() bool { return len(Installed(p.Workspace())) == 0 }, func() { noProgram(p) }, func() {
		ui.Show(m.x.ownAgents, func() {
			nui.SectLabel(func() string {
				if m.x.shape() == kSolo {
					return nui.T("Program and model")
				}
				return nui.T("The lead's program and model")
			})
			seatRow(p, m.member.Get, m.member.Set)
		})
	})
	m.moreOptions()
	errLine(m.err)
	m.startRow(func() bool { return m.proj.Get() == "" || m.member.Get().Program == "" }, func() { m.startConv(m.started) })
}

// nameField is what the agent is called in every list, if the person says.
func (m *menu) nameField() {
	nui.TextBox(m.called, nui.T("Name (optional)")).MaxLength(40).Label(nui.T("Name (optional)"))
}

// underPane: a teammate under the agent the panel was opened for.
func (m *menu) underPane() {
	p, tall := m.p, float32(72)
	if p.Phone {
		tall = 52 // as low as it goes (menu.body)
	}
	nui.Faint(func() string {
		name := m.at.Parent
		if a, ok := ParentOf(p.Workspace(), name); ok {
			name = nui.RoleName(a)
		}
		return nui.T("It works under {0} and reports to it", name)
	})
	MemberRow(p, m.member.Get, m.member.Set)
	m.nameField()
	nui.TextAreaBox(m.prompt, nui.T("What should it do? Say it in a sentence")).AutoFocus().Label(nui.T("What to do")).Style(s.MinHeight(tall))
	errLine(m.err)
	m.startRow(func() bool { return strings.TrimSpace(m.prompt.Get()) == "" || m.member.Get().Program == "" }, m.startUnder)
}

// projectPane is the three ways to a new project.
func (m *menu) projectPane() {
	m.np.ways()
	if m.hooks.Put != nil {
		nui.Faint(nui.T("It shows as a project with a draft agent in it; launch it when it is set up."))
	} else {
		nui.Faint(nui.T("Then say what to do in it: a project shows once an agent works in it."))
	}
}

// templatePane is the templates: one chosen fills the task's form.
func (m *menu) templatePane() {
	p := m.p
	for _, h := range hows {
		if h.shape != kSolo {
			m.choice(Row{Icon: h.icon, Label: nui.T(h.label), Hint: nui.T(h.hint), Run: func() { m.useShape(h.shape) }})
		}
	}
	type saved struct{ id, name, line string }
	mine := func() []saved {
		var out []saved
		for _, t := range Templates(p.App) {
			out = append(out, saved{t.ID, t.Name, templateLine(p.Workspace(), t)})
		}
		return out
	}
	ui.Show(func() bool { return len(Templates(p.App)) > 0 }, func() { groupHead(nui.T("Your templates")) })
	ui.For(mine, func(t saved) string { return t.id }, func(t saved) {
		ui.Show(func() bool { return m.rename.Get() == t.id }, m.renameRow, func() {
			ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
				m.choice(Row{Icon: "stars_2", Label: t.name, Hint: t.line, Run: func() { m.useTemplate(t.id) }}).Style(s.Grow(1))
				m.templateMenu(t.id)
			})
		})
	})
	m.choice(Row{Icon: "import", Label: nui.T("Paste a shared template…"), Hint: nui.T("A template someone sent you"), Run: func() {
		if id := m.pasteTemplate(); id != "" {
			m.useTemplate(id)
		}
	}})
}

// templateLine says who is in a template, and that it came from someone.
func templateLine(w *client.Workspace, t Template) string {
	line := TemplateHint(w, t)
	if t.Shared {
		line = strings.TrimSuffix(nui.T("Shared")+" · "+line, " · ")
	}
	return line
}

func groupHead(text string) {
	ui.Text(text).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(nui.Tok().Text3), s.Padding(8, 10, 2, 10))
}

// useShape fills the task's form with one of the ways to do it.
func (m *menu) useShape(shape string) {
	m.x.edit(func(x *more) { x.how(shape) })
	m.open(paneTask)
}

// useTemplate fills the task's form with the template saved as id: its
// team, its lead's program, model and mode, its advisor.
func (m *menu) useTemplate(id string) {
	m.setTemplate(id)
	m.open(paneTask)
}

func (m *menu) setTemplate(id string) {
	p := ui.Untrack(func() *preset { return findPreset(m.p.App, id) })
	if p == nil {
		return
	}
	if len(p.Members) > 0 {
		m.member.Set(templateMembers(p, m.p.Workspace(), m.member.Peek())[0])
	}
	m.x.edit(func(x *more) {
		x.how(kSolo)
		x.tpl = id
		if p.Advisor != nil {
			x.advisor, x.advProg = true, p.Advisor.Program
		}
	})
}

// choice is a row that does one thing: its icon, what it is, a line on it.
func (m *menu) choice(r Row) ui.Element {
	k := nui.Tok()
	return m.rowLook(r).Style(s.Hover(s.Background(k.Hover))).OnClick(r.Run)
}

// startRow is the form's one Start, at its right; ⌘⏎ presses it. off dims
// it, as a start under way does.
func (m *menu) startRow(off func() bool, start func()) {
	dim := func() bool { return m.working() || off() }
	startRow(dim, start)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if !ui.Untrack(dim) {
			start()
		}
	})
}
