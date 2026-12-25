package newmenu

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Row is a row of the menu's list; a page adds its own (Hooks.Typed).
type Row struct {
	Key, Icon, Logo, Label, Hint, Group, Words string
	Run                                        func()
	tpl                                        string // a saved template's id: the row has its ⋯
	stay                                       bool   // the list stays as it runs
}

// same compares what two rows show.
func (r Row) same(o Row) bool {
	return r.Key == o.Key && r.Icon == o.Icon && r.Logo == o.Logo && r.Label == o.Label && r.Hint == o.Hint && r.Group == o.Group
}

// rows are the Graph's list, for what is typed. Followed.
func (m *menu) rows() []Row {
	p, w := m.p, m.p.Workspace()
	if w == nil {
		return nil
	}
	task := func(shape string) func() { return func() { m.useShape(shape) } }
	rows := []Row{
		{Key: "task", Icon: "bubble", Label: nui.T("New task"), Hint: nui.T("Say what to do; it starts at once"),
			Words: "chat conversation session task 对话 会话 任务", Run: task(kSolo)},
		{Key: "blank", Icon: "plus", Label: nui.T("Blank Agent"), Hint: nui.T("A draft you set up, then launch"),
			Words: "agent draft blank 空白 草稿", Run: func() { m.putDrafts([]client.Draft{{}}) }},
	}
	// The templates as drafts: the four ready-made, the person's own, the
	// ones shared with them; a team grows from there.
	group := nui.T("From template")
	for _, b := range Builtins {
		rows = append(rows, Row{Key: "tpl:" + b.Key, Icon: b.Icon, Label: nui.T(b.Label), Hint: nui.T(b.Hint), Group: group,
			Words: "template team 模板 团队", Run: func() { m.putDrafts(BuiltinDrafts(b.Key)) }})
	}
	for _, t := range Templates(p.App) {
		if !t.Team || len(t.Agents) == 0 {
			continue
		}
		rows = append(rows, Row{Key: "ctpl:" + t.ID, Icon: "stars_2", Label: t.Name, Hint: templateLine(w, t), Group: group, tpl: t.ID,
			Words: "template team saved shared 模板 团队 分享 " + t.Name, Run: func() { m.putDrafts(TemplateDrafts(p.Workspace(), t)) }})
	}
	rows = append(rows, Row{Key: "tplpaste", Icon: "import", Label: nui.T("Paste a shared template…"), Hint: nui.T("A template someone sent you"), stay: true,
		Group: group, Words: "template paste import share 模板 粘贴 导入 分享", Run: func() { m.pasteTemplate() }})
	// A pipeline: stages in order, each handing over by itself (a
	// workflow, started from the task's form).
	rows = append(rows, Row{Key: "pipeline", Icon: "arrow.right", Label: nui.T("Pipeline"), Hint: nui.T("Stages in order, each handing over by itself"),
		Group: nui.T("Workflow"), Words: "pipeline workflow stages flow 流水线 流程", Run: task(kPipeline)})
	if !m.hooks.NoProjects {
		var added []Row
		for _, way := range m.np.list() {
			added = append(added, Row{Key: way.key, Icon: way.icon, Label: nui.T(way.label), Hint: nui.T(way.hint), Group: nui.T("New project"), stay: true,
				Words: "project folder open new empty git init clone url repository 项目 文件夹 新建 克隆", Run: func() {
					m.open(paneProject)
					m.np.pick(way.key)
				}})
		}
		if len(Projects(w)) == 0 {
			rows = append(added, rows...) // nothing can start without a project: they come first
		} else {
			rows = append(rows, added...)
		}
	}
	q := strings.ToLower(strings.TrimSpace(m.query.Get()))
	if q == "" {
		return rows
	}
	var out []Row
	if m.hooks.Typed != nil {
		out = m.hooks.Typed(q)
	}
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.Label+" "+r.Group+" "+r.Words), q) {
			out = append(out, r)
		}
	}
	return out
}

func (m *menu) run(r Row) {
	r.Run()
	if !r.stay && m.pane.Peek() == paneList && !m.busy.Peek() && !m.np.fp.IsOpen() {
		m.close()
	}
}

// listPane is the search box and the rows.
func (m *menu) listPane() {
	k := nui.Tok()
	type headed struct {
		Row
		at   int
		head bool // the first of its group
	}
	rows := ui.NewMemoFunc(func() []headed {
		var out []headed
		group := ""
		for i, r := range m.rows() {
			out = append(out, headed{r, i, r.Group != group && r.Group != ""})
			group = r.Group
		}
		return out
	}, func(x, y []headed) bool {
		return slices.EqualFunc(x, y, func(x, y headed) bool { return x.at == y.at && x.head == y.head && x.same(y.Row) })
	})
	cursor := nui.NewListCursor(m.query, func() int { return len(rows.Get()) }, true)
	kit.Field(ui.Row().Style(s.Height(32), s.Padding(0, 8), s.Gap(6), s.Align(s.Center), s.NoShrink(true)), nui.RBtn).Children(func() {
		nui.Icon("magnifyingglass", 14).Style(s.TextColor(k.Text3))
		ph := m.hooks.Placeholder
		if ph == "" {
			ph = nui.T("Search")
		}
		cursor.Input(ph, func(at int) { m.run(rows.Peek()[at].Row) }).Style(s.FontSize(nui.FSSm))
	})
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		nui.Faint(nui.T("No matches")).Style(s.Padding(8, 10))
	})
	ui.For(rows, func(r headed) string { return r.Key }, func(r headed) {
		if r.head {
			groupHead(r.Group)
		}
		if r.tpl == "" {
			m.row(r.Row, r.at, cursor)
			return
		}
		ui.Show(func() bool { return m.rename.Get() == r.tpl }, m.renameRow, func() {
			ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
				m.row(r.Row, r.at, cursor)
				m.templateMenu(r.tpl)
			})
		})
	})
}

func (m *menu) row(r Row, at int, cursor *nui.ListCursor) {
	on := func() bool { return cursor.At() == at }
	b := m.rowLook(r).Style(s.When(on, s.Background(nui.Tok().Hover))).OnHover(func(in bool) {
		if in {
			cursor.Set(at)
		}
	}).OnClick(func() { m.run(r) })
	if r.tpl != "" {
		b.Style(s.Grow(1)) // beside its ⋯
	}
	ui.Watch(on, func(on, was bool) {
		if on && !was && at > 0 {
			b.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

// rowLook is a row: its icon, its label, a line on it.
func (m *menu) rowLook(r Row) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(s.MinWidth(0), s.MinHeight(40), s.Padding(4, 10), s.Gap(10), s.Radius(nui.RBtn), s.Justify(s.Start), s.Align(s.Center)).
		Label(r.Label).Children(func() {
		if r.Logo != "" {
			nui.Logo(r.Logo, r.Label, 16)
		} else {
			nui.Icon(r.Icon, 16).Style(s.TextColor(k.Text2))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(r.Label).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true))
			if r.Hint != "" {
				ui.Text(r.Hint).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
			}
		})
	})
}

// pasteTemplate saves the template on the clipboard among the person's; its
// id, "" when there is none there.
func (m *menu) pasteTemplate() string {
	id, err := ImportTemplate(m.p.App, ui.Current().Clipboard().Text())
	if err != nil {
		m.p.App.Toast(err.Error())
		return ""
	}
	m.p.App.Toast(nui.T("Template added"))
	return id
}

// templateMenu is a saved template's ⋯: share it, rename it, delete it.
func (m *menu) templateMenu(id string) {
	a := m.p.App
	name := func() string {
		t, _ := TemplateByID(a, id)
		return t.Name
	}
	b := nui.IconBtn("more", func() string { return nui.T("More") + ": " + name() }, 14).Style(s.NoShrink(true))
	if m.p.Phone {
		b.Style(s.Width(44), s.Height(44)) // a finger's target (the list's rows are taller than it)
	}
	clip := ui.Current().Clipboard()
	nui.MenuButton(b, func(mm *nui.Menu) {
		if t, ok := TemplateByID(a, id); ok && t.Team {
			mm.Item(nui.T("Copy to share")).ID("share").Icon("copy").OnClick(func() {
				clip.SetText(ShareCode(t))
				a.Toast(nui.T("Copied. Whoever pastes it in ＋ New gets the same team, without your machines or secrets."))
			})
		}
		mm.Item(nui.T("Rename…")).ID("rename").Icon("rename").OnClick(func() {
			m.name.Set(name())
			m.rename.Set(id)
		})
		mm.Item(nui.T("Delete template")).ID("delete").Icon("trash").Danger().OnClick(func() {
			DeleteTemplate(a, id)
			a.Toast(nui.T("Template deleted"))
		})
	}, nui.MenuEnd)
}

// renameRow is the field that renames the template being renamed.
func (m *menu) renameRow() {
	save := func() {
		if RenameTemplate(m.p.App, m.rename.Peek(), m.name.Peek()) {
			m.rename.Set("")
		}
	}
	ui.Row().Style(s.Gap(6), s.Padding(4, 6), s.Align(s.Center)).Children(func() {
		nui.TextBox(m.name, nui.T("Template name")).OnSubmit(save).AutoFocus().Style(s.Grow(1), s.MinWidth(0)).Label(nui.T("Template name"))
		nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(func() bool { return strings.TrimSpace(m.name.Get()) == "" }).OnClick(save)
		nui.IconBtn("xmark", nui.T("Cancel"), 12).OnClick(func() { m.rename.Set("") })
	})
}
