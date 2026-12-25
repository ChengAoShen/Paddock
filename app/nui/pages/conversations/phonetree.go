package conversations

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The phone's conversations (SPEC §9): grouped as the computer's sidebar
// is, project → task → member (nui.ProjectTrees). A search, a filter or
// Archived shows the flat list instead.

// treeRow is a line of a project's card: a task, by its lead, or a member
// under it.
type treeRow struct {
	id, title     string
	icon, program string
	member        bool
	mark          nui.StateKind
}

type treeCard struct {
	id, name string
	rows     []treeRow
}

func (p *page) treeCards(w *client.Workspace) []treeCard {
	var out []treeCard
	for _, pr := range nui.ProjectTrees(w) {
		c := treeCard{id: pr.ID, name: pr.Name}
		if pr.Mark != "" {
			c.name += " · " + pr.Mark
		}
		row := func(a client.Agent, title string, member bool) {
			c.rows = append(c.rows, treeRow{a.ID, title, a.Icon, a.ProgramName, member, p.App.MarkOf(a)})
		}
		for _, t := range pr.Teams {
			row(t.Lead, cmp.Or(t.Task.Title, nui.RoleName(t.Lead)), false)
			for _, m := range t.Members {
				row(m, nui.RoleName(m), true)
			}
		}
		out = append(out, c)
	}
	return out
}

// tree draws it: a card a project, of its tasks, each task's members
// indented under it.
func (p *page) tree() {
	cards := nui.PickList(p.Page, p.treeCards)
	ids := func() []string {
		var out []string
		for _, c := range cards.Get() {
			out = append(out, c.id)
		}
		return out
	}
	ui.Show(func() bool { return len(cards.Get()) == 0 }, noneYet, func() {
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.For(ids, func(id string) string { return id }, func(id string) {
				at := func() treeCard {
					l := cards.Get()
					if i := slices.IndexFunc(l, func(c treeCard) bool { return c.id == id }); i >= 0 {
						return l[i]
					}
					return treeCard{}
				}
				kit.PhoneGroup(func() string { return at().name }, func() {
					ui.ForStore(func() []treeRow { return at().rows }, func(r treeRow) string { return r.id }, p.treeRow)
				})
			})
		})
	})
}

// treeRow is a task (its lead's program, its title) or a member under it,
// and how it is doing; a tap opens the conversation.
func (p *page) treeRow(st *ui.Store[treeRow]) {
	r := st.Peek()
	title := st.Select(func(r *treeRow) string { return r.title })
	b := kit.PhoneRow(title).OnClick(func() { p.Go("/session/" + r.id) })
	size := float32(20)
	if r.member {
		b.Style(s.Padding(6, 14, 6, 54))
	} else {
		b.Style(s.MinHeight(52))
		size = 28
	}
	nui.ContextMenu(b, func(m *nui.Menu) {
		w := p.App.Workspace()
		if i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == r.id }); i >= 0 {
			p.App.NodeMenu(nui.NodeOfAgent(w, w.Agents[i]))(m)
		}
	})
	b.Children(func() {
		nui.Mark(r.icon, r.program, size)
		kit.PhoneTwo(func() {
			if r.member {
				kit.PhoneText(title, kit.PhoneTitle, nui.Tok().Text)
			} else {
				kit.PhoneHead(title)
			}
		})
		// In a box of one width, for the states to line up.
		ui.Row().Style(s.Width(14), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(st.Select(func(r *treeRow) nui.StateKind { return r.mark }).Get, func(m nui.StateKind) { nui.StateMark(m, 8) })
		})
	})
}
