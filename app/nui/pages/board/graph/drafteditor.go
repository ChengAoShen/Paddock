package graph

import (
	"context"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/newmenu"
)

// sameDraft compares what the person sets of two drafts.
func sameDraft(a, b client.Draft) bool {
	a.Created, a.Updated, a.Repo, a.Team = b.Created, b.Updated, b.Repo, b.Team
	return a == b
}

// draftForm is the editor's form: the draft as the person has it, saved
// once an edit rests, and when the editor goes (nui.Form).
func (g *gview) draftForm(id string) *nui.Form[client.Draft] {
	s, last := g.s, client.Draft{ID: id}
	save := nui.SaveForm(g.p.App, func(ctx context.Context, src client.Source, d client.Draft) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		_, err := ops.PutDraft(ctx, d)
		return err
	})
	f := nui.NewForm(nui.FormOpts[client.Draft]{Same: sameDraft,
		Remote: func() client.Draft {
			if d := g.draftOf(id); d != nil {
				last = *d
			}
			return last
		},
		Save: func(d client.Draft, done func(error)) {
			if s.leaving[id] {
				done(nil) // launched or deleted: a save would make it again
				return
			}
			save(d, done)
		}})
	s.form, s.formOf = f, id
	ui.OnCleanup(func() {
		if s.form == f {
			s.form, s.formOf = nil, ""
		}
	})
	return f
}

func draftMember(d client.Draft) client.Member {
	return client.Member{Program: d.Program, Model: d.Model, Mode: d.Mode, Effort: d.Effort, Device: d.Device}
}

// field is a labelled part of the editor.
func field(label string, body func()) {
	ui.Column().Style(style.Gap(6)).Children(func() {
		nui.SectLabel(label)
		body()
	})
}

// draftBody is a draft's editor (the side panel, or the floating card).
func (g *gview) draftBody(id string) {
	k := g.k
	ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
		panelPill(nui.T("Draft"), nui.ToneGray)
		nui.Faint(nui.T("Runs nothing and uses no quota until it is launched."))
	})
	ui.Show(g.canDraft, func() { g.draftFields(id) }, func() {
		nui.ShownLine(func() string {
			if d := g.draftOf(id); d != nil {
				return d.Duty
			}
			return ""
		}, nil, style.FontSize(nui.FSSm), style.TextColor(k.Text), style.MaxLines(4))
	})
}

func (g *gview) draftFields(id string) {
	k, p := g.k, g.p
	f := g.draftForm(id)
	field(nui.T("Name"), func() {
		in := nui.TextBox(f.Text(func(d *client.Draft) *string { return &d.Name }), func() string { return g.agent(id)().ProgramName })
		in.MaxLength(32)
		f.Watch(in)
	})
	field(nui.T("Agent program"), func() {
		newmenu.MemberRow(p, func() client.Member { return draftMember(f.Get()) }, func(m client.Member) {
			f.Edit(func(d *client.Draft) {
				d.Program, d.Model, d.Mode, d.Effort, d.Device = m.Program, m.Model, m.Mode, m.Effort, m.Device
			})
		})
	})
	under := func() string { return f.Get().Parent }
	ui.DynamicOn(under, func(parent string) {
		if parent == "" {
			g.folderField(f)
			return
		}
		a := g.agent(parent)
		type who struct{ icon, program, name string }
		field(nui.T("Works under"), func() {
			kit.Well(ui.Row().Style(style.Gap(8), style.Padding(0, 12), style.MinHeight(32)), nui.RBtn).Style(style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() who { a := a(); return who{a.Icon, a.ProgramName, nui.RoleName(a)} }, func(w who) {
					nui.Logo(w.icon, w.program, 14)
					ui.Text(w.name).Style(one, style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Shrink(1))
				})
			})
			nui.Faint(nui.T("It works in its own worktree of that agent's project."))
		})
	})
	area := func(label, hint string, most int, part func(*client.Draft) *string) {
		field(label, func() {
			in := nui.TextAreaBox(f.Text(part), hint).Lines(2, most)
			in.Style(style.FontSize(nui.FSSm))
			f.Watch(in)
		})
	}
	area(nui.T("Duty"), nui.T("What it is there for, in a sentence or two"), 5, func(d *client.Draft) *string { return &d.Duty })
	ui.Show(func() bool { return f.Get().Role != client.DraftAdvisor }, func() {
		field(nui.T("What it may do"), func() {
			sw := func(label string, on func(*client.Draft) *bool) {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(label).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
					nui.Toggle(func() bool { d := f.Get(); return *on(&d) }, func(v bool) { f.Edit(func(d *client.Draft) { *on(d) = v }) }).Label(label)
				})
			}
			sw(nui.T("May start teammates"), func(d *client.Draft) *bool { return &d.MayDelegate })
			sw(nui.T("May merge branches"), func(d *client.Draft) *bool { return &d.MayMerge })
			sw(nui.T("Read only"), func(d *client.Draft) *bool { return &d.ReadOnly })
		})
	})
	area(nui.T("First task (optional)"), nui.T("Empty: it waits for your first message"), 8, func(d *client.Draft) *string { return &d.Task })
	ui.Show(func() bool { return under() != "" }, func() {
		field(nui.T("Role"), func() {
			nui.Dropdown(func() string { d := f.Get(); return draftRoleOf(&d) }, []nui.Option{{Value: client.DraftWorker, Label: nui.T("Member")},
				{Value: client.DraftReviewer, Label: nui.T("Reviewer")}, {Value: client.DraftAdvisor, Label: nui.T("Advisor")}}, nui.DropdownOpts{Field: true}, func(role string) {
				if role == client.DraftWorker {
					role = ""
				}
				f.Edit(func(d *client.Draft) { d.Role = role })
			})
		})
	})
	ui.Row().Style(style.Gap(8), style.Wrap(true), style.Margin(2, 0, 0, 0)).Children(func() {
		nui.Btn(nui.T("Launch"), "", nui.BtnPrimary, nui.BtnSm).OnClick(func() { g.launchDrafts([]string{id}) })
		nui.Btn(nui.T("Delete draft"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { g.deleteDraft(id) })
		nui.MenuButton(nui.Btn(nui.T("More"), "more", nui.BtnDefault, nui.BtnSm), func(m *nui.Menu) { g.menuItems(m, id) })
	})
}

// folderField is where a draft that leads works: a project, or a folder.
func (g *gview) folderField(f *nui.Form[client.Draft]) {
	p := g.p
	dir := func() string { return f.Get().Dir }
	set := func(dir string) { f.Edit(func(d *client.Draft) { d.Dir = dir }) }
	field(nui.T("Project or folder"), func() {
		opts := ui.NewMemoFunc(func() []nui.Option {
			var opts []nui.Option
			for _, pr := range slices.Concat(g.w().Projects, client.DraftProjects(g.w())) {
				if pr.Path != "" {
					opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
				}
			}
			return opts
		}, slices.Equal)
		ui.Show(func() bool { return len(opts.Get()) > 0 }, func() {
			nui.Dropdown(dir, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a project")}, set)
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			in := nui.TextBox(f.Text(func(d *client.Draft) *string { return &d.Dir }), nui.T("Folder path"))
			in.Style(style.Grow(1), style.MinWidth(0))
			f.Watch(in)
			nui.NewFolderPicker(p).Buttons(func() string { return f.Get().Device }, dir, set)
		})
	})
}
