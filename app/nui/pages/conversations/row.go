package conversations

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// link is a chip that opens another conversation.
type link struct{ label, to string }

// entry is a line of the list: a project's head, or a conversation with
// what its row says that comes from the workspace.
type entry struct {
	head  string // the project's name ("" for a conversation)
	group string // the project's id
	n     int    // how many conversations it has
	row   client.ConversationRow
	where string // where it sits in its tree
	links []link // what it was split from, and into
	depth int    // how many of the conversations over it are in the list
	under bool   // some are under it here
}

// entries are the rows under their projects, as the sidebar has them: the
// project last worked in first, each one's conversations newest first,
// left out where the project is folded. In a project they are the tree
// they make: one under another stands right after it, a step further in,
// unless that one is folded; the tree last worked in comes first.
func entries(w *client.Workspace, rows []client.ConversationRow, folded map[string]bool) []entry {
	var ids []string
	by := map[string][]client.ConversationRow{}
	for _, r := range rows {
		if _, ok := by[r.Project]; !ok {
			ids = append(ids, r.Project)
		}
		by[r.Project] = append(by[r.Project], r)
	}
	var out []entry
	for _, id := range ids {
		l := by[id]
		out = append(out, entry{head: cmp.Or(l[0].ProjectName, nui.T("Other")), group: id, n: len(l)})
		if folded[id] {
			continue
		}
		here := map[string]bool{}
		for _, r := range l {
			here[r.ID] = true
		}
		// over is the row's parent, or the one it was forked from; "" when
		// that is not in the list (a search found only this one).
		over := func(r client.ConversationRow) string {
			for _, up := range []string{r.ParentID, r.Origin} {
				if up != r.ID && here[up] {
					return up
				}
			}
			return ""
		}
		under := map[string][]client.ConversationRow{}
		top := map[string]client.ConversationRow{}
		for _, r := range l {
			under[over(r)] = append(under[over(r)], r)
			top[r.ID] = r
		}
		seen := map[string]bool{}
		var add func(r client.ConversationRow, depth int, hidden bool)
		add = func(r client.ConversationRow, depth int, hidden bool) {
			if seen[r.ID] {
				return
			}
			seen[r.ID] = true
			if !hidden {
				e := entry{group: id, row: r, where: where(r, w), links: links(w, r), depth: depth, under: len(under[r.ID]) > 0}
				if depth > 0 && r.ParentID != "" && here[r.ParentID] && !slices.ContainsFunc(l, func(x client.ConversationRow) bool { return x.ID == r.Origin }) {
					e.where = "" // it stands under it
				}
				out = append(out, e)
			}
			for _, c := range under[r.ID] {
				add(c, depth+1, hidden || folded[r.ID])
			}
		}
		for _, r := range l { // newest first: its whole tree with it
			for range len(l) {
				up := over(r)
				if up == "" {
					break
				}
				r = top[up]
			}
			add(r, 0, false)
		}
	}
	return out
}

func links(w *client.Workspace, r client.ConversationRow) []link {
	name := func(id string, task bool) string {
		for _, a := range w.Agents {
			if a.ID != id {
				continue
			}
			if task {
				for _, t := range w.Tasks {
					if t.ID == a.TaskID {
						return t.Title
					}
				}
			}
			return a.Name
		}
		return id
	}
	var out []link
	if r.SplitFrom != "" {
		out = append(out, link{nui.T("Split from {0}", name(r.SplitFrom, false)), r.SplitFrom})
	}
	for _, id := range r.SplitTo {
		out = append(out, link{nui.T("Split out →") + " " + name(id, true), id})
	}
	return out
}

// where says where a conversation sits in its tree; "" for under the
// task its row already names beside it (登录页 Passkey… · 在 Passkey… 下面
// said the task twice).
func where(r client.ConversationRow, w *client.Workspace) string {
	name := func(id string) string {
		for _, a := range w.Agents {
			if a.ID == id {
				if a.ParentID != "" || a.Origin != "" {
					return a.Name
				}
				for _, t := range w.Tasks {
					if t.ID == a.TaskID {
						return t.Title
					}
				}
				return a.Name
			}
		}
		return id
	}
	// Origin is a conversation's id when it was forked, else how it began
	// ("handoff", "delegate", "review", "team"): that is no place to name
	// (a real list read "分叉自 handoff").
	forked := false
	for _, a := range w.Agents {
		if r.Origin != "" && a.ID == r.Origin {
			forked = true
		}
	}
	switch {
	case forked:
		return nui.T("Forked from {0}", name(r.Origin))
	case r.ParentID != "" && r.Title != "" && name(r.ParentID) == r.Title:
		return ""
	case r.ParentID != "" && r.Role == client.RoleSubagent:
		return nui.T("Sub-agent of {0}", name(r.ParentID))
	case r.ParentID != "":
		return nui.T("Under {0}", name(r.ParentID))
	case r.Children == 1:
		return nui.T("{0} conversation under it", r.Children)
	case r.Children > 1:
		return nui.T("{0} conversations under it", r.Children)
	}
	return nui.T("Independent tree")
}

// rowTip holds what the row leaves out: ids, full times, usage.
func rowTip(r client.ConversationRow) string {
	parts := []string{r.ID, nui.T("Started {0}", r.Started.Local().Format("2006-01-02 15:04")),
		nui.T("Updated {0}", r.Updated.Local().Format("2006-01-02 15:04")), nui.T("{0} msgs", r.Messages)}
	if r.Device != "" {
		parts = append(parts, r.Device)
	}
	if r.CostUSD > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", r.CostUSD))
	}
	return strings.Join(parts, "\n")
}

// title is a row's title, and whether it is one under another: then its
// own name comes first and its task's title after it.
func title(r client.ConversationRow) (text string, nested bool) {
	// A team's lead began with its team: it is the task, not one under it.
	nested = r.ParentID != "" || r.Origin != "" && r.Origin != "team"
	if nested || r.Title == "" {
		return nui.RowName(r), nested
	}
	return r.Title, false
}

// list is the conversations found, under their projects.
func (p *page) list() {
	items := nui.PickList(p.Page, func(w *client.Workspace) []entry { return entries(w, p.d.Value().rows, p.folded.Get()) })
	l := ui.List(items, func(e entry) string { return e.group + "\x00" + e.row.ID }, func(e entry, _ ui.ListRow) {
		switch {
		case e.head != "":
			p.groupHead(e)
		case p.Phone:
			p.phoneRow(e)
		default:
			p.deskRow(e)
		}
	})
	if p.Phone {
		nui.Card().Children(func() { l.MadeWhileShown(func(entry) bool { return true }) })
		return
	}
	l.Style(s.Grow(1), s.MinHeight(0), s.Padding(4, nui.ScrollGutter-4, 4, 4))
	kit.Frost(l.Element, nui.RCard)
}

// groupHead is a project's line: its name and how many it has; a press
// folds it.
func (p *page) groupHead(e entry) {
	k := nui.Tok()
	h := float32(34)
	if p.Phone {
		h = nui.PhoneTap
	}
	open := func() bool { return !p.folded.Get()[e.group] }
	ui.ButtonBase().Style(s.Height(h), s.Margin(6, 4, 0, 4), s.Padding(0, 10), s.Gap(8), s.Justify(s.Start), s.Align(s.Center), s.Radius(nui.RTile), s.Hover(s.Background(k.Hover))).
		Label(e.head).Expanded(open).OnClick(func() { p.fold(e.group) }).Children(func() {
		nui.Icon("chevron.right", 11).Style(s.TextColor(k.Text3), s.NoShrink(true), s.When(open, s.Rotate(90)))
		nui.Icon("folder", 15).Style(s.TextColor(k.Text2), s.NoShrink(true))
		ui.Text(e.head).Style(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		nui.Faint(strconv.Itoa(e.n)).Style(s.NoShrink(true))
	})
}

// row is a conversation's button, with its menu; draw builds what it says.
func (p *page) row(e entry, draw func(menu func(size float32))) ui.Element {
	r := e.row
	b := ui.ButtonBase().Style(s.Justify(s.Start), s.Gap(12))
	if r.Archived {
		b.Style(s.Opacity(.72))
	}
	menu := p.App.NodeMenu(nui.NodeOfRow(r))
	nui.ContextMenu(b, menu)
	return b.OnClick(func() {
		if !nui.Beside(p.App, r.ID) {
			p.Go("/session/" + r.ID)
		}
	}).Children(func() {
		draw(func(size float32) {
			nui.MenuButton(nui.IconBtn("more", nui.T("More"), 15).Style(s.Width(size), s.Height(size)), menu, nui.MenuEnd)
		})
	})
}

// handed is the way to the conversation that took this one's work over.
func (p *page) handed(r client.ConversationRow) {
	if r.HandedTo != "" {
		nui.Btn(nui.HandedOffText(r.HandedToName), "", nui.BtnGhost, nui.BtnSm).OnClick(func() { p.Go("/session/" + r.HandedTo) })
	}
}

// The list's widths at which a desktop row gives up room: under
// rowNarrow the statuses no longer line up; under rowTight (a narrow window
// with the sidebar open) the status is its dot, so that the title keeps a
// readable part.
const (
	rowNarrow = 640
	rowTight  = 500
)

// A desktop row's icon, and how far in each step of the tree goes: a line
// comes down from the middle of the icon above.
const (
	markSize = 28
	stepW    = 32
	foldW    = 20
	stepsMax = 4 // deeper ones stand no further in
)

// steps is what stands before a row's icon: a line for each step in, and
// the arrow that folds what is under it.
func (p *page) steps(e entry) {
	k := nui.Tok()
	ui.Row().Style(s.Height(s.Fill), s.NoShrink(true), s.Align(s.Stretch), s.Margin(0, -8, 0, 0)).Children(func() {
		for range min(e.depth, stepsMax) {
			ui.Box().Style(s.Width(stepW), s.NoShrink(true), s.Padding(0, 0, 0, foldW+markSize/2)).Children(func() {
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(k.Hairline))
			})
		}
		ui.Row().Style(s.Width(foldW), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			if !e.under {
				return
			}
			open := func() bool { return !p.folded.Get()[e.row.ID] }
			ui.ButtonBase().Style(s.Width(foldW), s.Height(24), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.Hover(s.Background(k.Hover))).
				Label(func() string {
					if open() {
						return nui.T("Collapse")
					}
					return nui.T("Expand")
				}).Expanded(open).OnClick(func() { p.fold(e.row.ID) }).Children(func() {
				nui.Icon("chevron.right", 11).Style(s.TextColor(k.Text3), s.When(open, s.Rotate(90)))
			})
		})
	})
}

func (p *page) deskRow(e entry) {
	r, k := e.row, nui.Tok()
	small := func(col s.Color, shrink float32) s.Attr {
		return s.Of(s.FontSize(nui.FSSm), s.TextColor(col), s.SingleLine(true), s.Shrink(shrink), s.MinWidth(0))
	}
	p.row(e, func(menu func(float32)) {
		p.steps(e)
		m := ui.Box().Style(s.NoShrink(true)).Children(func() { nui.Mark(r.Icon, r.ProgramName, markSize) })
		p.App.HoverCard(m, r.ID)
		ui.DynamicOn(func() int {
			switch w := p.Width(); {
			case w < rowTight:
				return rowTight
			case w < rowNarrow:
				return rowNarrow
			}
			return 0
		}, func(fold int) {
			narrow, tight := fold != 0, fold == rowTight
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					text, nested := title(r)
					nui.Highlight(text, p.search, s.Of(s.FontWeight(600), s.TextColor(k.Text))).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					if nested && e.depth == 0 {
						nui.Highlight(r.Title, p.search, s.TextColor(k.Text3)).Style(s.SingleLine(true), s.Shrink(2), s.MinWidth(0))
					}
					p.tags(e)
				})
				ui.Row().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
					who := r.ProgramName
					if r.Model != "" {
						who += " · " + r.Model
					}
					// The activity gives way first, then where it sits, then
					// the program and model (at their end): in a narrow column
					// they would otherwise run under the status. Too
					// narrow for more than a few words: a search's match alone
					// after them.
					ui.Text(who).Style(small(k.Text2, 1))
					if !tight && e.where != "" {
						ui.Text("· " + e.where).Style(small(k.Text2, 2))
					}
					if r.Snippet != "" {
						nui.Highlight("· "+r.Snippet, p.search, s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text2))).Style(s.SingleLine(true), s.Shrink(4), s.MinWidth(0))
					} else if !tight && r.Activity != "" {
						ui.Text("· " + r.Activity).Style(small(k.Text3, 4))
					}
				})
			})
			st := ui.Box().Style(s.NoShrink(true)).Children(func() {
				if tight {
					nui.StatusDot(r.Status, 7).Tooltip(nui.StatusText(r.Status))
				} else {
					nui.Status(r.Status, "")
				}
			})
			if !narrow {
				st.Style(s.Width(84)) // the statuses line up in a wide list
			}
			p.handed(r)
			ago := ui.Text(p.AgoText(r.Updated)).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true), s.TextAlign(s.End))
			if !tight {
				ago.Style(s.Width(72)) // the times line up
			}
		})
		menu(24)
	}).Style(s.Height(52), s.Padding(0, 10, 0, 8), s.Radius(nui.RTile), s.Margin(0, 4), s.Align(s.Center), s.Hover(s.Background(k.Hover))).Tooltip(rowTip(r))
}

// tags say what became of a conversation: archived, imported, split.
func (p *page) tags(e entry) {
	if e.row.Archived {
		kit.Chip(nui.T("Archived"))
	}
	if e.row.Imported != "" {
		kit.Chip(nui.T("Imported"))
	}
	k := nui.Tok()
	for _, l := range e.links {
		kit.Fill(ui.ButtonBase(), k.AccentSoft, nui.RTag).Style(s.Height(20), s.Padding(0, 7), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(l.label).Style(s.FontSize(nui.FS2xs), s.FontWeight(500), s.TextColor(k.AccentInk), s.SingleLine(true))
		}).OnClick(func() { p.Go("/session/" + l.to) })
	}
}

func (p *page) phoneRow(e entry) {
	r, k := e.row, nui.Tok()
	p.row(e, func(menu func(float32)) {
		nui.Mark(r.Icon, r.ProgramName, 30)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				text, nested := title(r)
				if nested && e.depth == 0 {
					text += " · " + r.Title
				}
				nui.Highlight(text, p.search, s.Of(s.FontWeight(600), s.TextColor(k.Text), s.FontSize(15))).Style(s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				nui.Faint(p.Ago(r.Updated)).Style(s.NoShrink(true))
			})
			if r.Snippet != "" {
				nui.Highlight(r.Snippet, p.search, s.Of(s.FontSize(nui.FSSm), s.TextColor(k.Text2))).Style(s.SingleLine(true))
			} else {
				line := r.ProgramName
				for _, part := range []string{e.where, r.Activity} {
					if part != "" {
						line += " · " + part
					}
				}
				ui.Text(line).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true))
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Status(r.Status, "")
				if r.HandedTo != "" {
					nui.Faint(nui.HandedOffText(r.HandedToName)).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0)) // its conversation has the way on
				}
				p.tags(entry{row: r})
			})
		})
		menu(nui.PhoneTap)
	}).Style(s.MinHeight(78), s.Padding(10, 8, 10, 14+18*float32(min(e.depth, 3))), s.Align(s.Start), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline))
}
