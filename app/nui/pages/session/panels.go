package session

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The panels beside a conversation, their switches in one place: the
// changes (or a deliverable of the conversation in their place), one
// choice for every conversation of the App; and the side question, each
// conversation's own (it is that conversation's thread). They dock beside
// the conversation where there is room (desktop), else show over it.

// panels is the App's side panel.
type panels struct {
	// side is what it shows: "" closed, sideChanges, or a deliverable's id.
	side *ui.Signal[string]
	// width is how wide the person dragged the panels beside the
	// conversation, kept between launches; 0: not yet.
	width *ui.Signal[float32]
}

const sideWidthPref = "session:side-width"

const sideChanges = "\x00changes"

func newPanels(a *nui.App) *panels {
	var w float32
	a.LoadPref(sideWidthPref, &w)
	return &panels{side: ui.NewSignal(""), width: ui.NewSignal(w)}
}

// sideGrip is the gap before a docked panel, its edge to drag. width is the
// panel's now, most the widest there is room for.
func sideGrip(a *nui.App, width, most func() float32) {
	k, w := nui.Tok(), panelsOf(a).width
	var x, from float32
	ui.Row().Group().Style(s.Width(nui.Gap), s.NoShrink(true), s.Justify(s.Center), s.Cursor(s.CursorResizeEW)).Label(nui.T("Resize")).Children(func() {
		ui.Box().Style(s.Width(3), s.Height(s.Fill), s.Margin(nui.RPanel, 0), s.Radius(2), s.GroupHover(s.Background(k.AccentLine)))
	}).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			x, from = e.Window.X, ui.Untrack(width)
		case ui.PointerMove:
			w.Set(max(sideMin, min(ui.Untrack(most), from+x-e.Window.X)))
		default:
			a.SavePref(sideWidthPref, w.Peek())
		}
	})
}

func panelsOf(a *nui.App) *panels { return pageStateOf(a).panels }

// sideOpen says, followed, whether the side panel is open.
func sideOpen(a *nui.App) bool { return panelsOf(a).side.Get() != "" }

// closeSide closes the side panel (the changes or a deliverable).
func closeSide(a *nui.App) { panelsOf(a).side.Set("") }

// toggleChanges is the header's Changes button: it opens the panel, shuts
// it, or (a deliverable in it) shows the changes in its place.
func toggleChanges(a *nui.App) {
	side := panelsOf(a).side
	if side.Peek() == sideChanges {
		side.Set("")
		return
	}
	side.Set(sideChanges)
}

// openDeliverableBeside shows a deliverable of the conversation in the side
// panel, in the deliverables viewer.
func openDeliverableBeside(p *nui.Page, id string) { panelsOf(p.App).side.Set(id) }

// openInChanges shows a file's diff in the Changes panel (a sheet on
// a phone, the panel or its drawer on a desktop).
func (cv *convo) openInChanges(path string) {
	cv.st.chg.file.Set(path)
	if cv.p.Phone {
		cv.st.changesOpen.Set(true)
	} else {
		panelsOf(cv.app).side.Set(sideChanges)
	}
}

// openSide opens the side question's panel, toggleSide opens or shuts it.
func openSide(st *state) {
	st.btwOpen.Set(true)
	st.btw.err.Set("")
}

func toggleSide(st *state) {
	if st.btwOpen.Peek() {
		st.btwOpen.Set(false)
	} else {
		openSide(st)
	}
}

// panelHead is the head of a panel beside the conversation: what it is (tip
// says more), what buttons adds, and its Close button.
func panelHead(icon, title, tip, closes string, done, buttons func()) {
	k := nui.Tok()
	ui.Row().Style(s.Padding(12, 12, 8, 16), s.Gap(8), s.NoShrink(true), s.Align(s.Center), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		nui.Icon(icon, 15).Style(s.TextColor(k.AccentInk))
		// What it is, in the title's tooltip (SPEC §11.3: no grey line under
		// it).
		ui.Text(title).Style(s.FontSize(nui.FS), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Tooltip(tip)
		if buttons != nil {
			buttons()
		}
		nui.IconBtn("xmark", closes, 12).OnClick(done)
	})
}

// panelOver shows a panel over the page while open, where it has no room
// beside the conversation: from the right, w wide, in a narrow window or a
// column, a sheet from the bottom on a phone (its input above the home
// indicator and the keyboard). body has its own head.
func panelOver(p *nui.Page, open *ui.Signal[bool], label string, w float32, body func(done func()), opts ...nui.DialogOpt) {
	k, size := nui.Tok(), ui.Current().Size()
	nui.GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		if p.Phone {
			nui.PhoneSheet(backdrop, panel)
			panel.Style(s.Height(func() float32 { return size.Get().Height * .8 }))
		} else {
			backdrop.Style(s.Background(k.ScrimSoft), s.Justify(s.Start), s.Align(s.End), s.Padding(nui.BarH+nui.InsetPx, nui.InsetPx, nui.InsetPx, nui.InsetPx))
			kit.DialogPanel(panel.Style(s.Width(w), s.Height(func() float32 { return size.Get().Height - nui.BarH - 2*nui.InsetPx }), s.MaxHeight(1e5)), nui.RPanel)
		}
		panel.Style(s.Overflow(s.Clip)).Label(label).Children(func() { body(done) })
	}, opts...)
}

// shownWhile is a signal of a dialog open while on says so; closed runs as
// the dialog itself closes.
func shownWhile(on func() bool, closed func()) *ui.Signal[bool] {
	open := ui.NewSignal(false)
	ui.Watch(on, func(v, _ bool) { open.Set(v) })
	ui.Watch(open.Get, func(v, was bool) {
		if was && !v && ui.Untrack(on) {
			closed()
		}
	})
	return open
}
