package nui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Sideways scrolling. The window takes the sideways scrolls that nothing
// took before it, so that a swipe never goes back or forward by accident
// (frame.go, Leftover); and handlers see a scroll before any scroll
// container does. So a row that scrolls sideways takes the sideways
// scrolls over it itself, with Sideways: one it cannot move (its content
// fits, or is at its end that way) goes on to the handlers around it, as a
// row of columns around a code block, and else to the window's. The code
// blocks and tables of Markdown are moved by the scroll view they are in
// (sidewaysBlock). A scroll gesture keeps to one axis (scrollaxis.go): one
// down never moves them.

// ScrollX is a row that scrolls sideways (ui.ScrollHorizontal), its place
// kept in s (in a place of its own when s is nil), taking the sideways
// scrolls over it (Sideways).
func ScrollX(c *ui.Context, s *ui.ScrollState) ui.Element {
	return Sideways(ui.ScrollHorizontal(c), s)
}

// Sideways has sc, a scroll container, take the sideways scrolls over it
// while it can move that way, its place kept in s (in a place of its own
// when s is nil).
func Sideways(sc ui.Element, s *ui.ScrollState) ui.Element {
	if s == nil {
		s = ui.Local(sc, "nui.sideways", func() ui.ScrollState { return ui.ScrollState{} })
	}
	sc.TrackScroll(s)
	sc.HandleInput(func(ev ui.InputEvent) bool { return ScrollSideways(s, ev) })
	return sc
}

// ScrollSideways is a sideways container's handler (Sideways), and
// reports whether it took ev. In a sideways gesture it moves s by the
// event's sideways part, while it can; in a gesture down, where it would
// have moved, it leaves the event marked for the scroll views around it
// (Vertical), unless a scroll view inside it claimed it, and one that
// scrolls down too (ui.ScrollBoth) moves down by it itself. A mouse's
// wheel, sideways with Shift, it leaves to the toolkit, which glides it.
func ScrollSideways(s *ui.ScrollState, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || shiftedWheel(ev) {
		return false
	}
	if sidewaysGesture(ev) {
		return moveBy(&s.X, s.MaxX, ev.DX)
	}
	if ev.DX == 0 || touchOS {
		return false // the toolkit moves it down, or a finger's pan
	}
	if moveBy(&s.Y, s.MaxY, ev.DY) {
		return true
	}
	if _, claimed := downNote(ev); !claimed && canMove(s.X, s.MaxX, ev.DX) {
		noteDown(ev, false)
	}
	return false
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// SidewaysCode has the code blocks and the tables of Markdown shown with
// o scroll sideways under the pointer (sidewaysBlock, moved by the scroll
// view around the Markdown, Vertical): o builds code blocks as
// markdown.DefaultCodeBlock does, with the same theme, and tables as
// Markdown of their own (sidewaysTable).
func SidewaysCode(o *markdown.Options) {
	o.CodeBlock = func(c *ui.Context, b *markdown.CodeBlockView) { codeBlock(c, b, o.Theme) }
	if o.Block == nil {
		inner := &markdown.Options{ShareSelection: true}
		o.Block = func(c *ui.Context, d *parser.Document, i int) bool { return sidewaysTable(c, d, i, o, inner) }
	}
}

// sidewaysTable builds block i of d where it is a table: the toolkit's
// table scrolls sideways in a container of its own, which the app cannot
// reach, so the table is a view of its own Markdown (inner, with o's look
// and links, sharing the selection of the view around), as wide as it is,
// in a container that scrolls sideways (sidewaysBlock). A table in a block
// quote keeps the toolkit's.
func sidewaysTable(c *ui.Context, d *parser.Document, i int, o, inner *markdown.Options) bool {
	b := d.Block(i)
	if b.Kind != parser.Table {
		return false
	}
	src := tableSource(d.Source()[b.Start:b.End])
	if src == "" {
		return false
	}
	inner.Theme, inner.Extensions = o.Theme, o.Extensions
	inner.LinkMenu, inner.OnLink, inner.LinkIcon, inner.LinkColor = o.LinkMenu, o.OnLink, o.LinkIcon, o.LinkColor
	inner.Resolve, inner.CodeLink, inner.Preview = o.Resolve, o.CodeLink, o.Preview
	inner.LoadImage, inner.InlineMath = o.LoadImage, o.InlineMath
	sidewaysBlock(c, ui.ScrollHorizontal(c).AlignSelf(ui.Stretch)).Children(func() {
		ui.Column(c).Shrink(0).Children(func() { markdown.View(c, src, inner) })
	})
	return true
}

// tableSource is a table's Markdown from its lines in the source, without
// the indent of the list item it is in; "" in a block quote.
func tableSource(src string) string {
	lines := strings.Split(src, "\n")
	for k, l := range lines {
		l = strings.TrimLeft(l, " \t")
		if strings.HasPrefix(l, ">") {
			return ""
		}
		lines[k] = l
	}
	return strings.Join(lines, "\n")
}

// codeBlock is markdown.DefaultCodeBlock, whose code scrolls sideways
// under the pointer: a box with the language and a copy button above the
// highlighted code, in th over the window's theme.
func codeBlock(c *ui.Context, b *markdown.CodeBlockView, th *markdown.Theme) {
	def := markdown.DefaultTheme(c.Theme())
	fs, muted := def.FontSize, def.Muted
	bg, border := def.CodeBlockBackground, def.CodeBlockBorder
	radius, pad := def.CodeBlockRadius, def.CodeBlockPadding
	if th != nil {
		fs = orF(th.FontSize, fs)
		muted = orC(th.Muted, muted)
		bg, border = orC(th.CodeBlockBackground, bg), orC(th.CodeBlockBorder, border)
		radius, pad = orF(th.CodeBlockRadius, radius), orF(th.CodeBlockPadding, pad)
	}
	label := "Code"
	if b.Language != "" {
		label = "Code, " + b.Language
	}
	box := ui.Column(c).Direction(ui.LeftToRight).Background(bg).Border(1, border).Radius(radius).AlignSelf(ui.Stretch).Clip()
	box.Role(ui.RoleGroup).Label(label)
	box.Children(func() {
		head := ui.Row(c).AlignItems(ui.Center).Padding(0.35*fs, 0.4*fs, 0, pad*fs)
		head.Children(func() {
			ui.Text(c, b.Language).FontSize(0.8 * fs).TextColor(muted).Unselectable()
			ui.Spacer(c)
			b.CopyButton(c)
		})
		sidewaysBlock(c, b.Body(c))
	})
}

func orF(v, d float32) float32 {
	if v == 0 {
		return d
	}
	return v
}

func orC(v, d ui.Color) ui.Color {
	if v == (ui.Color{}) {
		return d
	}
	return v
}
