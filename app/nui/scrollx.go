package nui

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Sideways scrolling. The window takes every sideways scroll that nothing
// took before it, so that a swipe never goes back or forward by accident
// (frame.go); and handlers see a scroll before any scroll container does.
// So a container that scrolls sideways takes the sideways scrolls over it
// itself, with Sideways: one it cannot move (its content fits, or is at
// its end that way) goes on to the handlers around it, as a row of
// columns around a code block, and else to the window's.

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

// ScrollSideways moves s by a sideways scroll, for a container's own
// handler (Sideways), and reports whether it took ev: a scroll more
// sideways than down that moves it.
func ScrollSideways(s *ui.ScrollState, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || absf(ev.DX) <= absf(ev.DY) {
		return false
	}
	x := min(max(s.X+ev.DX, 0), s.MaxX)
	if x == s.X {
		return false
	}
	s.X = x
	return true
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// SidewaysCode has the code blocks of Markdown shown with o scroll
// sideways under the pointer (Sideways): o builds them as
// markdown.DefaultCodeBlock does, with the same theme.
func SidewaysCode(o *markdown.Options) {
	o.CodeBlock = func(c *ui.Context, b *markdown.CodeBlockView) { codeBlock(c, b, o.Theme) }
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
		Sideways(b.Body(c), nil)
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
