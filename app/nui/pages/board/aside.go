package board

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// ── The aside: approvals and team messages ──────────────────

// waiting is how many approvals wait for the person.
func (b *boardView) waiting() int { return len(approvals.Waiting(b.p.App, b.w(), nil)) }

// tab is the right panel's tab as shown: the one chosen, else the
// approvals while any wait.
func (b *boardView) tab() string {
	switch t := b.st.tab.Get(); {
	case t != "":
		return t
	case b.waiting() > 0:
		return "approvals"
	}
	return "messages"
}

func (b *boardView) aside(width func() float32, grip func() bool) {
	k, st := nui.Tok(), b.st
	var panel ui.Element
	nui.Panel().Ref(&panel).Style(style.Width(width), style.NoShrink(true), style.Padding(16), style.Gap(12)).Label(nui.T("Approvals and team messages")).Children(func() {
		// Two tabs: the approval queue (all projects; questions too) and the
		// team's messages; at the end of their row, the fold (foldedAside).
		ui.Row().Style(style.Gap(6), style.Margin(0, -6), style.NoShrink(true)).Children(func() {
			b.tabs()
			nui.IconBtn("sidebar.right", nui.T("Fold approvals and team messages"), 16).Style(style.NoShrink(true)).OnClick(func() { st.fold(b.p.App, true) })
		})
		ui.DynamicOn(b.tab, func(tab string) {
			if tab == "approvals" {
				nui.Scroll().Style(style.Grow(1), style.MinHeight(0), style.Margin(0, -6), style.Padding(2, nui.Gutter(6), 6, 6)).Children(func() {
					approvals.Queue(b.p, approvals.Opts{Keys: true})
				})
				b.remembered(func() {})
				return
			}
			live()
			b.feed(nui.Scroll().Style(style.Grow(1), style.MinHeight(0), style.Gap(10)))
			b.composer(panel)
		})
		ui.Show(grip, func() {
			x, from := float32(0), float32(0)
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Width(6), style.Cursor(style.CursorResizeEW), style.Hover(style.Background(k.AccentLine))).Label(nui.T("Resize")).
				OnPointer(func(e ui.PointerEvent) {
					switch e.Kind {
					case ui.PointerPress:
						x, from = e.Window.X, st.asideW.Peek()
					case ui.PointerMove:
						st.asideW.Set(max(300, min(380, from+x-e.Window.X)))
					default:
						st.save(b.p.App)
					}
				})
		})
	})
}

func (b *boardView) tabs() {
	nui.SegBar(b.tab, []nui.SegItem{
		{Value: "approvals", Label: nui.T("Approvals"), Count: b.waiting, Tip: nui.KeysText(nui.T("↑↓ select · ⏎ allow · ⌘⏎ always allow · ⌫ deny"))},
		{Value: "messages", Label: nui.T("Team messages")},
	}, nui.SegBarOpts{Fill: true}, b.st.tab.Set)
}

// remembered links to the rules saved by "always allow".
func (b *boardView) remembered(first func()) {
	ui.ButtonBase().Style(style.NoShrink(true), style.Justify(style.Start), style.Hover(style.Underline(true))).Label(nui.T("Remembered approvals")).Children(func() {
		ui.Text(nui.T("Remembered approvals")+" ›").Style(style.FontSize(nui.FSXs), style.TextColor(nui.Tok().AccentInk))
	}).OnClick(func() {
		first()
		b.p.Go("/settings?section=rules")
	})
}

func live() {
	ui.Row().Children(func() {
		ui.Spacer()
		nui.Faint(nui.T("Live"))
	})
}

// foldedW is the right panel folded to its edge.
const foldedW = 48

// foldedAside is the right panel folded (the person's choice, kept; it
// never folds by itself): a narrow edge with the count of approvals
// waiting, which opens it on a click.
func (b *boardView) foldedAside() {
	k := nui.Tok()
	label := nui.T("Show approvals and team messages")
	nui.Glass(ui.ButtonBase().Style(style.Width(foldedW), style.NoShrink(true), style.Radius(nui.RPanel), style.Padding(16, 0), style.Gap(12), style.Direction(style.Vertical), style.Align(style.Center), style.Justify(style.Start))).
		Style(style.Hover(style.Shadow(style.BoxShadow{Spread: 3, Color: k.AccentGlow}))).Label(label).Tooltip(label).Children(func() {
		nui.Icon("sidebar.right", 16).Style(style.TextColor(k.Text2))
		ui.Show(func() bool { return b.waiting() > 0 }, func() {
			nui.Badge(b.waiting, 20).Tooltip(func() string { return nui.T("Awaiting approval · {0}", b.waiting()) })
		})
	}).OnClick(func() { b.st.fold(b.p.App, false) })
}

// drawer is the right panel where it does not dock.
func (b *boardView) drawer() {
	kit.Drawer(b.st.drawer, nui.T("Approvals and team messages"), func(done func()) {
		ui.Row().Style(style.NoShrink(true)).Children(b.tabs)
		ui.DynamicOn(b.tab, func(tab string) {
			if tab == "approvals" {
				approvals.Queue(b.p, approvals.Opts{Keys: true})
				b.remembered(done)
				return
			}
			live()
			b.feed(ui.Column().Style(style.Gap(10)))
		})
	}, func(func()) {
		ui.Show(func() bool { return b.tab() == "messages" }, func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { b.composer(ui.Element{}) })
		})
	})
}
