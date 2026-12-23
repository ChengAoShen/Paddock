package graph

// The legend: a "?" at the Graph's bottom right, beside the zoom, opens a
// small popover that says what the cards, marks and lines mean.

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// legendButton is the "?" in the corner's row (overlays.go corner).
func (g *gview) legendButton(h float32) {
	c, k, s := g.c, g.k, g.s
	label := nui.T("Legend")
	b := ui.ButtonBase(c.Key("legend-btn")).Height(h - 4).MinWidth(h - 4).Radius(6).Center().TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() || s.legend {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() { ui.Text(c, "?").FontSize(nui.FSSm).FontWeight(600) })
	if b.Clicked() {
		s.legend = !s.legend
	}
	ui.PopoverBase(c, b, &s.legend, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorTopEnd, ui.AnchorBottomEnd)
		nui.MenuGlass(c, panel.Margin(0, 0, 8, 0).Width(340).Padding(14, 16).Gap(10)).Label(label)
		g.legendBody()
	})
}

// legendBody is the legend's rows, in groups.
func (g *gview) legendBody() {
	c, k := g.c, g.k
	head := func(s string) {
		ui.Text(c, s).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).MarginTop(2)
	}
	row := func(key string, glyph func(), text string) {
		ui.Row(c.Key("lg:" + key)).Gap(10).AlignItems(ui.Center).MinHeight(20).Children(func() {
			ui.Box(c).Width(28).Height(18).Center().Shrink(0).Children(glyph)
			ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0).Wrap()
		})
	}
	mark := func(m nui.StateKind) func() { return func() { nui.StateMark(c, m, 9) } }
	icon := func(name string, col ui.Color) func() { return func() { nui.Icon(c, name, 14).TextColor(col) } }
	box := func(dashed bool, border ui.Color) func() {
		return func() {
			b := kit.Fill(ui.Box(c).Size(24, 14), k.FrostBG, 4).Border(1.5, border)
			if dashed {
				b.BorderStyle(ui.BorderDashed)
			}
		}
	}
	head(nui.T("Cards"))
	row("program", func() { nui.Mark(c, "claudecode", "Claude Code", 16) }, nui.T("The agent's program"))
	row("working", mark(nui.MarkWorking), nui.T("Working"))
	row("waiting", mark(nui.MarkWaiting), nui.T("Needs you: an approval, a question, a block"))
	row("unread", mark(nui.MarkUnread), nui.T("New, not read yet"))
	row("error", mark(nui.MarkError), nui.T("Stopped with an error"))
	row("stopped", mark(nui.MarkStopped), nui.T("Stopped half way: send a message to go on"))
	row("idle", mark(nui.MarkNone), nui.T("No mark: idle, its work is done"))
	row("draft", box(true, k.Dash), nui.T("Draft: set up, not launched"))
	head(nui.T("Roles"))
	row("lead", box(false, accentLine(k)), nui.T("Lead: hands out the work"))
	row("advisor", icon("suggest", k.Text2), nui.T("Advisor: reads and advises"))
	row("reviewer", icon("magnifyingglass", k.Text2), nui.T("Reviewer: reviews before the work is done"))
	head(nui.T("Small cards"))
	row("bg", icon("terminal", k.Text2), nui.T("A command running in the background"))
	row("sub", icon("person.crop.circle", k.Text2), nui.T("A sub-agent its program runs"))
	row("fold", func() {
		ui.Text(c, "+N").FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2)
	}, nui.T("Finished ones, folded"))
	head(nui.T("Lines and marks"))
	row("line", func() {
		ui.Box(c).Size(24, 18).Draw(func(p *ui.Painter, r ui.Rect) {
			path := &ui.Path{}
			path.MoveTo(r.X, r.Y+r.H/2).LineTo(r.X+r.W, r.Y+r.H/2)
			p.StrokePath(path, 1.5, accentLine(k))
		})
	}, nui.T("Works under: reports to the card it comes from"))
	row("report", func() {
		ui.Row(c).Gap(3).Children(func() { nui.Dot(c, k.Green, 7); nui.Dot(c, k.Red, 7) })
	}, nui.T("Its last report: done, or blocked and failed"))
	row("clip", icon("paperclip", k.Text2), nui.T("Deliverables"))
	row("merge", func() {
		ui.Row(c).Gap(2).Children(func() {
			nui.Icon(c, "branch", 13).TextColor(k.GreenFG)
			nui.Icon(c, "branch", 13).TextColor(k.OrangeFG)
		})
	}, nui.T("Its branch: merged, or waiting to be merged"))
	nui.Faint(c, nui.T("Keys: N new · Enter open · Space side card · Delete · Esc · ⌘Z undo"))
}
