package graph

// The legend: a "?" at the Graph's bottom right, beside the zoom, opens a
// small popover that says what the cards, marks and lines mean.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// legendButton is the "?" in the corner's row (overlays.go corner).
func (g *gview) legendButton(h float32) {
	k, open := g.k, g.legend
	label := nui.T("Legend")
	on := style.Of(style.Background(k.Hover), style.TextColor(k.Text))
	b := cornerButton(h).Style(style.Padding(0), style.When(open, on)).Label(label).Tooltip(label)
	b.Children(func() { ui.Text("?").Style(style.FontSize(nui.FSSm), style.FontWeight(600)) }).
		OnClick(func() { open.Set(!open.Peek()) })
	kit.Popover(b, open, kit.PopoverOpts{Side: ui.SideTop, Align: style.End, Width: 340, Title: label}, func(func()) { g.legendBody() })
}

// legendBody is the legend's rows, in groups.
func (g *gview) legendBody() {
	k := g.k
	head := func(s string) {
		ui.Text(s).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.Text3), style.Margin(2, 0, 0, 0))
	}
	row := func(glyph func(), text string) {
		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinHeight(20)).Children(func() {
			ui.Box().Style(style.Width(28), style.Height(18), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(glyph)
			ui.Text(text).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
		})
	}
	mark := func(m nui.StateKind) func() { return func() { nui.StateMark(m, 9) } }
	icon := func(name string, col style.Color) func() {
		return func() { nui.Icon(name, 14).Style(style.TextColor(col)) }
	}
	box := func(dashed bool, border style.Color) func() {
		return func() {
			b := kit.Fill(ui.Box().Style(style.Width(24), style.Height(14)), k.FrostBG, 4).Style(style.BorderWidth(1.5), style.BorderColor(border))
			if dashed {
				b.Style(style.BorderStyle(style.Dashed))
			}
		}
	}
	head(nui.T("Cards"))
	row(func() { nui.Mark("claudecode", "Claude Code", 16) }, nui.T("The agent's program"))
	row(mark(nui.MarkWorking), nui.T("Working"))
	row(mark(nui.MarkWaiting), nui.T("Needs you: an approval, a question, a block"))
	row(mark(nui.MarkUnread), nui.T("New, not read yet"))
	row(mark(nui.MarkError), nui.T("Stopped with an error"))
	row(mark(nui.MarkStopped), nui.T("Stopped half way: send a message to go on"))
	row(mark(nui.MarkNone), nui.T("No mark: idle, its work is done"))
	row(box(true, k.Dash), nui.T("Draft: set up, not launched"))
	head(nui.T("Roles"))
	row(box(false, k.AccentLine), nui.T("Lead: hands out the work"))
	row(icon("suggest", k.Text2), nui.T("Advisor: reads and advises"))
	row(icon("magnifyingglass", k.Text2), nui.T("Reviewer: reviews before the work is done"))
	head(nui.T("Small cards"))
	row(icon("terminal", k.Text2), nui.T("A command running in the background"))
	row(icon("person.crop.circle", k.Text2), nui.T("A sub-agent its program runs"))
	row(func() {
		ui.Text("+N").Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.Text2))
	}, nui.T("Finished ones, folded"))
	head(nui.T("Lines and marks"))
	row(func() {
		ui.Box().Style(style.Width(24), style.Height(18)).Draw(func(p *ui.Painter, r ui.Rect) {
			path := &ui.Path{}
			path.MoveTo(r.X, r.Y+r.H/2).LineTo(r.X+r.W, r.Y+r.H/2)
			p.StrokePath(path, 1.5, k.AccentLine)
		})
	}, nui.T("Works under: reports to the card it comes from"))
	row(func() {
		ui.Row().Style(style.Gap(3)).Children(func() { nui.Dot(k.Green, 7); nui.Dot(k.Red, 7) })
	}, nui.T("Its last report: done, or blocked and failed"))
	row(icon("paperclip", k.Text2), nui.T("Deliverables"))
	row(func() {
		ui.Row().Style(style.Gap(2)).Children(func() {
			nui.Icon("branch", 13).Style(style.TextColor(k.GreenFG))
			nui.Icon("branch", 13).Style(style.TextColor(k.OrangeFG))
		})
	}, nui.T("Its branch: merged, or waiting to be merged"))
	nui.Faint(nui.KeysText(nui.T("Keys: N new · Enter open · Space side card · Delete · Esc · ⌘Z undo")))
}
