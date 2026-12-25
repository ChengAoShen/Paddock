package nui

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// What opens over the window: dialogs (GuardDialog under them all), the
// sheets of a phone, and the one floating panel (Popover).

// phoneSheetW is the widest window whose dialogs are sheets from the
// bottom.
const phoneSheetW = 500

// IsPhoneWidth reports whether a window w wide is a phone's: its dialogs
// are sheets from the bottom (kit.Drawer, kit.Sheet, Modal).
func IsPhoneWidth(w float32) bool { return w <= phoneSheetW }

// PhoneWidth is IsPhoneWidth of the window, followed.
func PhoneWidth() func() bool {
	size := ui.Current().Size()
	return func() bool { return IsPhoneWidth(size.Get().Width) }
}

// windowW and windowH are the window's size less some room, for a style
// that follows it.
func windowW(less float32) func() float32 {
	size := ui.Current().Size()
	return func() float32 { return max(size.Get().Width-less, 0) }
}

func windowH(part, less float32) func() float32 {
	size := ui.Current().Size()
	return func() float32 { return max(size.Get().Height*part-less, 0) }
}

// ── Dialogs ─────────────────────────────────────────────────

// What closes a dialog by accident: the click that brings the window to
// the front (the owner goes to the browser and comes back by clicking the
// window, and the click lands on the scrim), and a click outside a dialog
// with work in it. The dialogs of this package and of the pages go through
// GuardDialog, which keeps both from closing it.

// activationGrace is how long after the window is active again a click
// outside a dialog is the click that brought it back, not one to close it.
const activationGrace = 600 * time.Millisecond

// DialogOpt is a setting of a dialog: Busy, EscapeAsks, Locked, Wide.
type DialogOpt func(*dialogCfg)

type dialogCfg struct {
	busy, locked func() bool
	asks         func()
	wide         float32
}

// Busy marks a dialog with work in it: a sign-in waiting, a code shown,
// text typed, an import running. A click outside it does not close it; the
// Close button and Escape do.
func Busy[V ui.BoolValue](busy V) DialogOpt {
	return func(g *dialogCfg) { g.busy = BoolOf(busy) }
}

// EscapeAsks makes Escape, in a dialog marked Busy, call ask instead of
// closing it: the dialog shows its question, and closes if it is answered
// so.
func EscapeAsks(ask func()) DialogOpt { return func(g *dialogCfg) { g.asks = ask } }

// Locked keeps a dialog open until one of its own buttons closes it: no
// Close button, no click outside, and Escape only calls EscapeAsks's ask
// (a sign-in waiting, whose one way out is its Cancel).
func Locked[V ui.BoolValue](locked V) DialogOpt {
	return func(g *dialogCfg) { g.locked = BoolOf(locked) }
}

// Wide is a kit.Drawer's width where its usual one is too narrow (a page
// of details with paths and code).
func Wide(w float32) DialogOpt { return func(g *dialogCfg) { g.wide = w } }

// WidthOf is the width opts ask for (Wide), else w.
func WidthOf(opts []DialogOpt, w float32) float32 {
	if g := dialogOpts(opts); g.wide > 0 {
		return g.wide
	}
	return w
}

func dialogOpts(opts []DialogOpt) dialogCfg {
	never := func() bool { return false }
	g := dialogCfg{busy: never, locked: never}
	for _, o := range opts {
		o(&g)
	}
	return g
}

// GuardDialog is ui.DialogBase that a click bringing the window to the
// front does not close, nor, with Busy, any click outside. fn makes the
// dialog as it opens, in the panel; its buttons call done, which closes
// it. The panel has no look of its own (Modal, kit.Sheet and
// kit.Drawer have).
func GuardDialog(open *ui.Signal[bool], fn func(backdrop, panel ui.Element, done func()), opts ...DialogOpt) {
	c := ui.Current()
	g := dialogOpts(opts)
	// shown is what the toolkit closes; setting it back in the same moment
	// (the watch below) keeps the dialog, its elements and what was typed
	// as they were.
	shown := ui.NewSignal(false)
	ui.Watch(open.Get, func(on, _ bool) { shown.Set(on) })
	active := c.WindowActive()
	var back time.Time // when the window became active again
	away := false
	ui.Watch(active.Get, func(on, _ bool) {
		if on && away {
			back = c.Now()
		}
		away = !on
	})
	ui.Watch(shown.Get, func(on, _ bool) {
		if on || !open.Peek() {
			return
		}
		// A click on the scrim: Escape is the panel's own (below).
		grace := !active.Peek() || !back.IsZero() && c.Now().Sub(back) < activationGrace
		if g.busy() || g.locked() || grace {
			shown.Set(true)
			return
		}
		open.Set(false)
	})
	done := func() { open.Set(false) }
	ui.DialogBase(shown, func(backdrop, panel ui.Element) {
		phoneFit(backdrop, panel)
		panel.OverlayShortcut(0, ui.KeyEscape, func() {
			if (g.busy() || g.locked()) && g.asks != nil {
				g.asks()
			} else if !g.locked() {
				done()
			}
		})
		closers[panel.ID()] = func() {
			// A swipe down closes it as a click outside does.
			if !g.busy() && !g.locked() {
				done()
			}
		}
		ui.OnCleanup(func() { delete(closers, panel.ID()) })
		fn(backdrop, panel, done)
	})
}

// closers is what a swipe down on a dialog's panel does, by its element
// (PhoneSheet).
var closers = map[uint64]func(){}

// phoneFit keeps a dialog in a phone's window inside what the system
// leaves free (the bars, the home indicator, the keyboard; the dialogs
// draw over the whole window), and no wider than the window. fn may change
// both after (PhoneSheet does).
func phoneFit(backdrop, panel ui.Element) {
	c := ui.Current()
	size, safe := c.Size(), c.SafeArea()
	backdrop.Style(s.Padding(func() s.Edges {
		if !IsPhoneWidth(size.Get().Width) {
			return s.Pad(0)
		}
		in := safe.Get()
		return s.Pad(in.Top, in.Right, in.Bottom, in.Left)
	}))
	panel.Style(s.MaxWidth(func() float32 {
		w := size.Get().Width
		if !IsPhoneWidth(w) {
			return w
		}
		in := safe.Get()
		return w - in.Left - in.Right - 32
	}))
}

// ── A phone's sheet ─────────────────────────────────────────

// PhoneSheet makes a dialog a sheet from the bottom of a phone's window:
// the window's width, its top corners round, its background reaching the
// bottom edge and its content above what the system draws there (the home
// indicator, the keyboard), as the conversation's composer is. It closes
// with a swipe down from its top edge, as the system's do.
func PhoneSheet(backdrop, panel ui.Element) {
	c := ui.Current()
	k := Tok()
	size, safe := c.Size(), c.SafeArea()
	width := func() float32 { in := safe.Get(); return size.Get().Width - in.Left - in.Right }
	backdrop.Style(s.Justify(s.End), s.Align(s.Stretch), s.Background(k.Scrim), s.Padding(func() s.Edges {
		in := safe.Get()
		return s.Pad(in.Top, in.Right, 0, in.Left)
	}))
	panel.Style(s.Width(width), s.MaxWidth(width), s.MaxHeight(windowH(.88, 0)), s.Radius(18, 18, 0, 0),
		s.Background(k.SheetBG), s.Overflow(s.Clip), s.Padding(func() s.Edges { return s.Pad(0, 0, safe.Get().Bottom, 0) }))
	sheetGrip(panel)
}

// SheetHandle is the small bar at a sheet's top.
func SheetHandle() ui.Element {
	return ui.Box().Style(s.Width(36), s.Height(5), s.Radius(3), s.Background(Tok().Track), s.AlignSelf(s.Center), s.Margin(6, 0, 0, 0), s.NoShrink(true))
}

const (
	gripH     = 20  // the grip's height, over the panel's top edge
	gripClose = 90  // how far down a drag closes the sheet
	gripFling = 700 // how fast down (DIPs/s) a shorter drag still closes it
)

// sheetGrip makes the top edge of a sheet's panel what closes it: the
// panel follows the finger down, and past gripClose, or flung down, the
// sheet closes; short of it, it goes back. What scrolls in the sheet keeps
// its own drags.
func sheetGrip(panel ui.Element) {
	c := ui.Current()
	y := ui.NewSignal[float32](0)
	panel.Style(s.Y(y))
	var from, last, vy float32
	var at time.Time
	ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(gripH), s.ZIndex(1)).Label(T("Drag down to close")).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				from, last, vy, at = ev.Window.Y, ev.Window.Y, 0, c.Now()
			case ui.PointerMove:
				if d := c.Now().Sub(at).Seconds(); d > 0 {
					vy, at = (ev.Window.Y-last)/float32(d), c.Now()
				}
				last = ev.Window.Y
				y.Set(max(0, last-from))
			case ui.PointerRelease, ui.PointerCancel:
				d := y.Peek()
				y.Set(0)
				if ev.Kind == ui.PointerRelease && (d > gripClose || d > 12 && vy > gripFling) {
					if done := closers[panel.ID()]; done != nil {
						done()
					}
				}
			}
		})
}

// SheetHead is a sheet's or drawer's head: its title and, unless done is
// nil, its Close button.
func SheetHead(title func() string, done func()) ui.Element {
	return ui.Row().Style(s.Padding(16, 14, 8, 18), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(s.FontSize(FSH2), s.FontWeight(s.Bold), s.TextColor(Tok().Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		if done != nil {
			IconBtn("xmark", T("Close"), 12).OnClick(done)
		}
	})
}

// ── The floating panel ──────────────────────────────────────

// PopoverOpts place and size a Popover. The zero value is under the
// anchor, their left edges lined up, 290 wide (.pop).
type PopoverOpts struct {
	Side  ui.Side     // ui.SideBottom; the other side where there is no room
	Align s.Alignment // s.Start, or s.End for their right edges
	Width float32     // 0: 290; negative: its content's
	// Title heads the sheet it is on a phone; "" for none.
	Title string
	// Bare leaves the padding to body.
	Bare bool
	// MaxHeight keeps it lower than its content and the window would let
	// it be, followed: one that must not change sides as it grows.
	MaxHeight func() float32
}

// popGap is the room between an anchor and its panel; popEdge what a
// panel keeps from the window's edges.
const (
	popGap  = 6
	popEdge = 8
)

// Popover shows body in a floating panel by anchor while open (.pop): on
// the side opts say, or the other where the window has no room, moved
// along the anchor to stay inside the window and never taller than the
// room it has (it scrolls then), all from its first frame. It takes no
// room in the page. A press outside the panel and the anchor, Escape, or
// the anchor going out of view closes it. At a phone's width it is a sheet
// from the bottom instead. body gets done, which closes it.
func Popover(anchor ui.Element, open *ui.Signal[bool], opts PopoverOpts, body func(done func())) {
	k := Tok()
	done := func() { open.Set(false) }
	ui.OnCleanup(done) // left open as its page is left, it does not come back by itself
	ui.Show(PhoneWidth(), func() {
		GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
			PhoneSheet(backdrop, panel)
			SheetHandle()
			pad := s.Padding(12, 18-ScrollGutter, 20, 18)
			if opts.Title != "" {
				panel.Label(opts.Title)
				SheetHead(func() string { return opts.Title }, done)
				pad = s.Padding(4, 18-ScrollGutter, 24, 18)
			}
			Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(popText, pad).Children(func() { body(done) })
			})
		})
	}, func() {
		ui.PopoverBase(anchor, open, func(panel ui.Element) {
			panel.Style(popText, s.Padding(12, 14), s.Radius(RTile), s.Overflow(s.Scroll), s.Background(floatBG),
				s.BorderWidth(1), s.BorderColor(k.FrostBorder), popShadow, s.MaxWidth(windowW(2*popEdge)))
			switch {
			case opts.Width == 0:
				panel.Style(s.Width(290))
			case opts.Width > 0:
				panel.Style(s.Width(opts.Width))
			}
			if opts.Bare {
				panel.Style(s.Padding(0), s.Gap(0))
			}
			if opts.MaxHeight != nil {
				panel.Style(s.MaxHeight(opts.MaxHeight))
			}
			if opts.Title != "" {
				panel.Label(opts.Title)
			}
			seen := anchor.InView(ui.InViewOptions{})
			ui.Watch(seen.Get, func(in, was bool) {
				if was && !in {
					done()
				}
			})
			body(done)
		}, ui.Placement{Side: opts.Side, Align: opts.Align, Offset: popGap, EdgeMargin: popEdge})
	})
}

var (
	popText   = s.Of(s.Gap(8), s.FontSize(FSSm), s.LineHeight(1.5), s.TextColor(tokens.Text2))
	popShadow = s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(30, 40, 80, .18)})
	// floatBG is a floating panel's opaque background: the frost over the
	// sheet's color.
	floatBG = tokens.FrostBG.Over(tokens.SheetBG)
)

// Info is the ⓘ by a label whose meaning is not written under it (SPEC
// §11.3): on a computer its text is the button's hover tip and a click
// keeps it open in a small panel by the button; at a phone's width, where
// nothing hovers, a tap brings it up in a sheet from the bottom. title
// heads the sheet (the label it explains); text is the explanation.
//
//	nui.SectLabel(title)
//	nui.Info(title, meaning)
//
// It keeps a phone's 44-point target without making its row taller: the
// room around the glyph is taken back by negative margins.
func Info(title, text string) ui.Element {
	k := Tok()
	phone := PhoneWidth()
	open := ui.NewSignal(false)
	size := func() float32 {
		if phone() {
			return 44
		}
		return 24
	}
	b := ui.ButtonBase().Style(s.Width(size), s.Height(size), s.Margin(func() s.Edges {
		pull := float32(-5)
		if phone() {
			pull = -15
		}
		return s.Pad(pull, pull/2)
	}), s.Radius(RBtn), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(k.Text3), s.Hover(s.TextColor(k.Text)), s.When(open, s.TextColor(k.Text))).
		Label(T("About {0}", title)).Tooltip(func() string {
		if phone() {
			return ""
		}
		return text
	})
	b.Children(func() { Icon("info.circle", 13) }).OnClick(func() { flip(open) })
	Popover(b, open, PopoverOpts{Width: 280, Title: title}, func(func()) {
		ui.Text(text).Style(s.TextColor(k.Text2))
	})
	return b
}

// Every dialog of the app is one of four: a question (App.Confirm), a form
// (Modal), a drawer at the right (kit.Drawer), a sheet from the bottom of a
// phone (kit.Sheet; the other three are it at a phone's width). Cancel and
// the button that does it are at the right of the foot, in that order; one
// that loses something is BtnDestroy.

// Modal is a dialog over the window (.nm-modal): a sheet with its title and
// a close button, its body, and a row of buttons at its foot (DialogFoot; it
// may be nil). It shows while open; Escape or a click outside closes it,
// except the one that brings the window to the front, and any with the Busy
// option; a Locked one has no Close button. body and foot run as it opens
// and get done, which closes it. At a phone's width it is a sheet from the
// bottom.
func Modal[V ui.StringValue](open *ui.Signal[bool], title V, width float32, body, foot func(done func()), opts ...DialogOpt) {
	modal(open, StringOf(title), width, body, foot, opts)
}

func modal(open *ui.Signal[bool], title func() string, width float32, body, foot func(done func()), opts []DialogOpt) {
	k := Tok()
	locked := dialogOpts(opts).locked
	phone := PhoneWidth()
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		panel.Label(title)
		if ui.Untrack(phone) {
			PhoneSheet(backdrop, panel)
		} else {
			backdrop.Style(s.Background(k.Scrim))
			room := windowW(32)
			panel.Style(s.MaxHeight(s.Percent(90)), s.Radius(RPanel), s.Background(floatBG), s.BorderWidth(1), s.BorderColor(k.FrostBorder),
				s.Shadow(s.BoxShadow{Y: 18, Blur: 50, Color: s.RGBA(0, 0, 0, .25)}), s.Overflow(s.Clip), s.Width(func() float32 { return min(width, room()) }))
		}
		ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Padding(14, 14, 6, 20)).Children(func() {
			ui.Text(title).Style(s.FontSize(FSH2), s.FontWeight(s.Bold), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Show(func() bool { return !locked() }, func() { IconBtn("xmark", T("Close"), 12).OnClick(done) })
		})
		Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Padding(4, 20-ScrollGutter, 6, 20), s.Gap(10)).Children(func() { body(done) })
		})
		if foot != nil {
			ui.Row().Style(s.Gap(8), s.NoShrink(true), s.Padding(12, 20, 16, 20), s.Justify(s.End)).Children(func() { foot(done) })
		}
	}, opts...)
}

// DialogFoot is a dialog's foot: Cancel, then the button that does it, at
// the right; off dims it (nil: never).
func DialogFoot[V ui.StringValue](label V, kind BtnKind, off func() bool, do func()) func(done func()) {
	return func(done func()) {
		Btn(T("Cancel"), "", BtnDefault, BtnMd).OnClick(done)
		b := Btn(label, "", kind, BtnMd).OnClick(do)
		if off != nil {
			b.Disabled(off)
		}
	}
}

// Question is what App.Confirm asks.
type Question struct {
	Title string // "" shows Text alone
	Text  string
	OK    string // the button that does it
	Keep  string // the one that does not; "" is Cancel
	Safe  bool   // nothing is lost: the button is not red, and Enter presses it
	Do    func()
}

// Confirm asks before something: the one question of the app. A press
// outside, Escape and Keep leave things as they are.
func (a *App) Confirm(q Question) {
	a.OpenDialog(func(open *ui.Signal[bool]) { ConfirmDialog(open, q) })
}

// ConfirmDialog is Confirm over a view that has the question's signal.
func ConfirmDialog(open *ui.Signal[bool], q Question) {
	if q.Keep == "" {
		q.Keep = T("Cancel")
	}
	k, phone, room := Tok(), PhoneWidth(), windowW(32)
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		if ui.Untrack(phone) {
			PhoneSheet(backdrop, panel)
		} else {
			backdrop.Style(s.Background(k.Scrim))
			panel.Style(s.Width(func() float32 { return min(400, room()) }), s.Radius(RPanel), s.Background(floatBG), s.BorderWidth(1), s.BorderColor(k.FrostBorder),
				s.Shadow(s.BoxShadow{Y: 18, Blur: 50, Color: s.RGBA(0, 0, 0, .25)}))
		}
		panel.Label(firstOf(q.Title, q.Text))
		ui.Column().Style(s.Padding(20), s.Gap(8)).Children(func() {
			if q.Title != "" {
				ui.Text(q.Title).Style(s.FontSize(FSH2), s.FontWeight(s.Bold), s.TextColor(k.Text))
			}
			Para(q.Text)
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Margin(10, 0, 0, 0)).Children(func() {
				Btn(q.Keep, "", BtnDefault, BtnMd).OnClick(done)
				kind := BtnDestroy
				if q.Safe {
					kind = BtnPrimary
				}
				ok := Btn(q.OK, "", kind, BtnMd).OnClick(func() {
					done()
					q.Do()
				})
				if q.Safe {
					ok.AutoFocus()
				}
			})
		})
	})
}

// ── The App's dialogs ───────────────────────────────────────

// openDialog is a dialog OpenDialog opened: view makes it, in the window
// of router.
type openDialog struct {
	open   *ui.Signal[bool]
	router *ui.Router
	view   func(open *ui.Signal[bool])
}

// OpenDialog opens a dialog over the window the person acts in, from a
// handler anywhere (a menu, a shortcut). view makes it with Modal,
// Modal, kit.Drawer… given open; what it makes, its signals too,
// goes as the dialog closes.
//
//	a.OpenDialog(func(open *ui.Signal[bool]) {
//		name := ui.NewSignal(n.Name)
//		nui.Modal(open, nui.T("Rename"), 400, func(func()) { … }, func(done func()) { … })
//	})
func (a *App) OpenDialog(view func(open *ui.Signal[bool])) {
	d := &openDialog{open: ui.NewSignal(true), router: a.router(), view: view}
	a.dialogs.Update(func(ds []*openDialog) []*openDialog { return append(slices.Clone(ds), d) })
}

// OpenDialog is App.OpenDialog for what belongs to the page: it closes as
// the window goes to another one (a shortcut, a notification), not to stay
// open over it.
func (p *Page) OpenDialog(view func(open *ui.Signal[bool])) {
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		if p.Route != nil { // nil: a layer over the page (NewMenuLayer)
			ui.Watch(p.Route.Active, func(on, _ bool) {
				if !on {
					open.Set(false)
				}
			})
		}
		view(open)
	})
}

// dialogLayer shows the dialogs OpenDialog opened in router's window.
func (a *App) dialogLayer(router *ui.Router) {
	mine := func() []*openDialog {
		return slices.DeleteFunc(slices.Clone(a.dialogs.Get()), func(d *openDialog) bool { return d.router != router })
	}
	ui.For(mine, func(d *openDialog) *openDialog { return d }, func(d *openDialog) {
		d.view(d.open)
		ui.Watch(d.open.Get, func(on, _ bool) {
			if !on {
				a.dialogs.Update(func(ds []*openDialog) []*openDialog {
					return slices.DeleteFunc(slices.Clone(ds), func(x *openDialog) bool { return x == d })
				})
			}
		})
	})
}

// Action is something a dialog or a page does to the source: whether it
// runs, and its error, which the dialog shows itself.
type Action struct {
	a    *App
	Busy *ui.Signal[bool]
	Err  *ui.Signal[string]
}

// NewAction makes an Action.
func NewAction(a *App) *Action {
	return &Action{a: a, Busy: ui.NewSignal(false), Err: ui.NewSignal("")}
}

// Run runs fn off the main thread; then, if given, on the main thread once
// it succeeded and the workspace is being read again.
func (x *Action) Run(fn func(ctx context.Context, s client.Source) error, then func()) {
	x.Busy.Set(true)
	x.Err.Set("")
	src := x.a.b.Source()
	x.a.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := fn(ctx, src)
		cancel()
		x.a.Update(func() {
			x.Busy.Set(false)
			if err != nil {
				x.Err.Set(failText(err))
				return
			}
			x.a.reloadWorkspace()
			if then != nil {
				then()
			}
		})
	})
}

// ErrorLine shows the last error, while there is one.
func (x *Action) ErrorLine() {
	shownText(x.Err.Get, func() ui.Element { return ErrorText(x.Err) })
}
