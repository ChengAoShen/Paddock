package board

import (
	"cmp"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// The phone board's first view, Teams (SPEC §9): what needs the person,
// three rows and the way to all of it, then every project's teams, a row
// each that says what it waits for or who does what.

// needsShown is how many of what needs the person the board lists.
const needsShown = 3

// needsCard lists the first of what needs the person; nothing while there
// is none.
func (b *boardView) needsCard() {
	p := b.p
	sheet := approvals.NewNeeds(p, nil)
	ui.Show(func() bool { return len(sheet.List()) > 0 }, func() {
		nui.CardList(func() {
			kit.PhoneRow(nui.T("Needs you")).OnClick(func() { b.query(map[string]string{"view": "needs"}) }).Children(func() {
				kit.PhoneHead(nui.T("Needs you"))
				nui.Badge(func() int { return len(sheet.List()) }, 20)
				ui.Spacer()
				kit.PhoneLine(nui.T("All"))
				kit.PhoneMore()
			})
			ui.For(func() []client.AttentionItem { l := sheet.List(); return l[:min(len(l), needsShown)] },
				needKey, func(it client.AttentionItem) { approvals.NeedRow(p, it, sheet.Open) })
		})
	})
}

func needKey(it client.AttentionItem) string { return it.ID }

// phoneNeeds is all of what needs the person, a page over the board
// (/board?view=needs), and under it what agents answer for them.
func (b *boardView) phoneNeeds() {
	p := b.p
	nui.PhoneTitle(p, nui.T("Needs you"))
	sheet := approvals.NewNeeds(p, nil)
	ui.Show(func() bool { return b.w() == nil }, func() { nui.Loading() }, func() {
		ui.Show(func() bool { return len(sheet.List()) == 0 }, func() { nui.Empty(nui.T("Nothing needs you now"), nil) }, func() {
			nui.CardList(func() {
				ui.For(sheet.List, needKey, func(it client.AttentionItem) { approvals.NeedRow(p, it, sheet.Open) })
			})
		})
		approvals.AgentHandled(p, nil, true)
	})
}

// teamRow is a team's row.
type teamRow struct {
	id, lead, title, line string
	icon, program         string
	waits                 bool
	n                     int // its members, the lead too
}

type teamsCard struct {
	id, name, mark string
	rows           []teamRow
}

// teamCards are the projects and their teams, those of the projects chosen.
func teamCards(w *client.Workspace, projects []string) []teamsCard {
	needs := approvals.SortedNeeds(w)
	var out []teamsCard
	for _, pr := range nui.ProjectTrees(w) {
		if len(projects) > 0 && !slices.Contains(projects, cmp.Or(pr.ID, nui.NoProject)) {
			continue
		}
		c := teamsCard{id: pr.ID, name: pr.Name, mark: pr.Mark}
		for _, t := range pr.Teams {
			line, waits := teamLine(t, needs)
			c.rows = append(c.rows, teamRow{t.Task.ID, t.Lead.ID, cmp.Or(t.Task.Title, nui.RoleName(t.Lead)), line, t.Lead.Icon, t.Lead.ProgramName, waits, 1 + len(t.Members)})
		}
		out = append(out, c)
	}
	return out
}

// teamLine is how a team stands, in a line: what it waits for from the
// person first, else who does what, else its lead's state.
func teamLine(t nui.TeamTree, needs []client.AttentionItem) (line string, waits bool) {
	first, n := "", 0
	for _, it := range needs {
		if it.TaskID != t.Task.ID {
			continue
		}
		if n == 0 {
			first = approvals.NeedText(it)
		}
		n++
	}
	switch {
	case n > 1:
		return nui.T("{0} wait for you · {1}", n, first), true
	case n == 1:
		return nui.T("Waits for you · {0}", first), true
	}
	// A member at work before the lead: the lead mostly waits for it.
	for _, a := range append(slices.Clone(t.Members), t.Lead) {
		if a.Shown() != client.StatusRunning {
			continue
		}
		if step := client.StepOf(a); step != "" {
			return nui.T("{0}: {1}", nui.RoleName(a), step), false
		}
		return nui.RoleName(a) + " · " + nui.StatusText(client.StatusRunning), false
	}
	return nui.StatusText(t.Lead.Shown()), false
}

// teams are the projects, a card of teams each.
func (b *boardView) teams() {
	p := b.p
	cards := nui.PickList(p, func(w *client.Workspace) []teamsCard { return teamCards(w, b.filters.Get().Project) })
	ids := func() []string {
		var out []string
		for _, c := range cards.Get() {
			out = append(out, c.id)
		}
		return out
	}
	ui.Show(func() bool { return len(cards.Get()) == 0 }, func() {
		ui.Show(func() bool { return b.filters.Get().Any() }, func() { nui.Empty(nui.T("No agents match the filters."), nil) }, b.noTeams)
	}, func() {
		ui.For(ids, func(id string) string { return id }, func(id string) {
			at := func() teamsCard {
				l := cards.Get()
				if i := slices.IndexFunc(l, func(c teamsCard) bool { return c.id == id }); i >= 0 {
					return l[i]
				}
				return teamsCard{}
			}
			kit.PhoneGroup(func() string {
				c := at()
				if c.mark != "" {
					return c.name + " · " + c.mark
				}
				return c.name
			}, func() {
				ui.ForStore(func() []teamRow { return at().rows }, func(r teamRow) string { return r.id }, b.teamRow)
			})
		})
	})
}

// noTeams is a workspace with nothing in it yet.
func (b *boardView) noTeams() {
	nui.Empty(nui.T("No tasks yet"), func() {
		ui.Show(b.full, func() {
			nui.Btn(nui.T("New"), "plus", nui.BtnPrimary, nui.BtnMd).Style(s.Height(nui.PhoneTap)).OnClick(func() { b.p.App.OpenNew(nui.NewAt{}) })
		})
	})
}

func (b *boardView) teamRow(st *ui.Store[teamRow]) {
	k, p := nui.Tok(), b.p
	r := st.Peek()
	text := func(fn func(r *teamRow) string) *ui.Memo[string] { return st.Select(fn) }
	title := text(func(r *teamRow) string { return r.title })
	row := kit.PhoneRow(title).Style(s.MinHeight(60)).OnClick(func() { p.Go("/session/" + st.Peek().lead) })
	nui.ContextMenu(row, func(m *nui.Menu) {
		w := p.App.Workspace()
		if a, ok := agentByID(w, st.Peek().lead); ok {
			p.App.NodeMenu(nui.NodeOfAgent(w, a))(m)
		}
	})
	row.Children(func() {
		nui.Mark(r.icon, r.program, 28)
		kit.PhoneTwo(func() {
			kit.PhoneHead(title)
			waits := st.Select(func(r *teamRow) bool { return r.waits })
			kit.PhoneText(text(func(r *teamRow) string { return r.line }), kit.PhoneSub, func() s.Color {
				if waits.Get() {
					return k.OrangeFG
				}
				return k.Text2
			})
		})
		n := st.Select(func(r *teamRow) int { return r.n })
		ui.Show(func() bool { return n.Get() > 1 }, func() {
			ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true), s.TextColor(k.Text3)).Label(func() string { return nui.T("{0} members", n.Get()) }).Children(func() {
				nui.Icon("people", 14)
				kit.PhoneText(func() string { return strconv.Itoa(n.Get()) }, 12, k.Text3)
			})
		})
		kit.PhoneMore()
	})
}
