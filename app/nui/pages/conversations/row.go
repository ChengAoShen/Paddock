package conversations

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// link is a chip that opens another conversation.
type link struct{ label, to string }

// entry is a line of the list: a day's head, or a conversation with what
// its row says that comes from the workspace.
type entry struct {
	head  string
	row   client.ConversationRow
	where string // where it sits in its tree
	links []link // what it was split from, and into
}

// entries are the rows under their days.
func entries(w *client.Workspace, rows []client.ConversationRow) []entry {
	var out []entry
	last := ""
	for _, r := range rows {
		if b := bucket(r.Updated); b != last {
			out = append(out, entry{head: b})
			last = b
		}
		out = append(out, entry{row: r, where: where(r, w), links: links(w, r)})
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

// bucket groups by when a conversation last moved.
func bucket(t time.Time) string {
	now := time.Now()
	day := func(x time.Time) time.Time {
		y, m, d := x.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	diff := int(day(now).Sub(day(t)).Hours()/24 + 0.5)
	switch {
	case diff <= 0:
		return "Today"
	case diff == 1:
		return "Yesterday"
	case diff < 7:
		return "This week"
	}
	return "Earlier"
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

// projectTag is the project a row names beside its title, "" when the
// title is it: a team started without a title is called after its
// project, and its rows read "Frontend · Paddock" with "Paddock" again
// after the status.
func projectTag(r client.ConversationRow) string {
	if r.ProjectName == "" {
		return nui.T("Other")
	}
	if strings.TrimSpace(r.Title) == r.ProjectName {
		return ""
	}
	return r.ProjectName
}

// title is a row's title, and whether it is one under another: then its
// own name comes first and its task's title after it.
func title(r client.ConversationRow) (text string, nested bool) {
	nested = r.ParentID != "" || r.Origin != ""
	if nested || r.Title == "" {
		return nui.RowName(r), nested
	}
	return r.Title, false
}

// list is the conversations found, under their days.
func (p *page) list() {
	items := nui.PickList(p.Page, func(w *client.Workspace) []entry { return entries(w, p.d.Value().rows) })
	l := ui.List(items, func(e entry) string { return e.head + "\x00" + e.row.ID }, func(e entry, _ ui.ListRow) {
		switch {
		case e.head != "":
			nui.SectLabel(nui.T(e.head)).Style(s.Padding(12, 14, 4, 14))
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

// row is a conversation's button, with its menu; draw builds what it says.
func (p *page) row(r client.ConversationRow, draw func(menu func(size float32))) ui.Element {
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
// rowNarrow the project chip goes in the title's line and the statuses
// no longer line up; under rowTight (a narrow window with the sidebar
// open) the project joins the line under the title and the status is its
// dot, so that the title keeps a readable part.
const (
	rowNarrow = 640
	rowTight  = 500
)

func (p *page) deskRow(e entry) {
	r, k := e.row, nui.Tok()
	project := projectTag(r)
	small := func(col s.Color, shrink float32) s.Attr {
		return s.Of(s.FontSize(nui.FSSm), s.TextColor(col), s.SingleLine(true), s.Shrink(shrink), s.MinWidth(0))
	}
	p.row(r, func(menu func(float32)) {
		m := ui.Box().Style(s.NoShrink(true)).Children(func() { nui.Mark(r.Icon, r.ProgramName, 28) })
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
			chip := func() {
				if !tight && project != "" {
					kit.Chip(project).Style(s.MaxWidth(140), s.NoShrink(true))
				}
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					text, nested := title(r)
					nui.Highlight(text, p.search, s.Of(s.FontWeight(600), s.TextColor(k.Text))).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					if nested {
						nui.Highlight(r.Title, p.search, s.TextColor(k.Text3)).Style(s.SingleLine(true), s.Shrink(2), s.MinWidth(0))
					}
					p.tags(e)
					if narrow {
						chip()
					}
				})
				ui.Row().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
					who := r.ProgramName
					if r.Model != "" {
						who += " · " + r.Model
					}
					if tight && project != "" {
						who = project + " · " + who
					}
					// The activity gives way first, then where it sits, then
					// the program and model (at their end): in a narrow column
					// they would otherwise run under the project chip. Too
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
			if !narrow {
				chip()
			}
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
	}).Style(s.Height(52), s.Padding(0, 10, 0, 14), s.Radius(nui.RTile), s.Margin(0, 4), s.Align(s.Center), s.Hover(s.Background(k.Hover))).Tooltip(rowTip(r))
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
	p.row(r, func(menu func(float32)) {
		nui.Mark(r.Icon, r.ProgramName, 30)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				text, nested := title(r)
				if nested {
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
				if name := projectTag(r); name != "" {
					nui.Faint(name).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
				p.tags(entry{row: r})
			})
		})
		menu(nui.PhoneTap)
	}).Style(s.MinHeight(78), s.Padding(10, 8, 10, 14), s.Align(s.Start), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline))
}
