package kit

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// What opens over a page (SPEC §0.3): nothing that opens is put in the
// page's flow, pushing what is under it down. Details and menus float by
// the button that opened them (Popover), editors slide in from the right
// (Drawer), and on a phone both come up from the bottom (Sheet).

// Side is where a popover goes from its anchor.
type Side int

const (
	Below Side = iota // under the anchor; above it where there is no room
	Above             // over the anchor; under it where there is no room
)

// Align is which edges of the popover and its anchor line up.
type Align int

const (
	AlignStart Align = iota // their left edges (right to left: right)
	AlignEnd                // their right edges
)

// PopoverOpts place and size a Popover. The zero value is below the
// anchor, its left edges lined up, 290 wide (.pop).
type PopoverOpts struct {
	Side  Side
	Align Align
	Width float32 // 0: 290
}

// popGap is the room between an anchor and its popover; popEdge the room
// a popover keeps from the window's edges.
const (
	popGap  = 6
	popEdge = 8
)

// Popover shows body in a floating panel attached to anchor while *open
// (.pop, floatAt): beside the anchor as opts say, flipped to its other
// side where the window has no room, and moved along it to stay inside the
// window. It takes no room in the page: what is under the anchor stays
// where it is. A press outside the panel and the anchor, Escape, the
// anchor scrolling out of view, or its page being left closes it; presses in it stay in it.
// Build anchor before it, in the same frame. It returns the panel, or a
// zero Element while closed. At a phone's width it is a sheet from the
// bottom instead.
func Popover(c *ui.Context, anchor ui.Element, open *bool, opts PopoverOpts, body func()) ui.Element {
	if !*open {
		return ui.Element{}
	}
	if gone(anchor) {
		*open = false
		return ui.Element{}
	}
	k := nui.Tok(c)
	w := opts.Width
	if w == 0 {
		w = 290
	}
	ww, wh := c.Size()
	if nui.IsPhoneWidth(ww) {
		// On a phone it comes up from the bottom (SPEC §9): no room by the
		// anchor for a panel, and a thumb reaches the bottom.
		return nui.GuardDialog(c, open, nil, func(backdrop, panel ui.Element, _ *bool) {
			sheetLook(c, backdrop, panel, wh)
			ui.Box(c).Size(36, 5).Radius(3).Background(k.Track).AlignSelf(ui.Center).MarginTop(6).Shrink(0)
			nui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(12, 18-nui.ScrollGutter, 20, 18).Gap(8).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text2).Children(body)
			})
		})
	}
	w = min(w, ww-2*popEdge)
	at, self := popAnchors(opts)
	return ui.PopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.AttachTo(anchor, at, self).AttachEdgeMargin(popEdge).MarginTop(popGap).
			Width(w).Padding(12, 14).Gap(8).Radius(nui.RTile).Clip().
			Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).
			Shadow(0, 16, 40, 0, ui.RGBA(30, 40, 80, .18)).
			FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text2)
		panel.Children(body)
	})
}

// popAnchors are the points of the anchor and of the panel that opts put
// together.
func popAnchors(o PopoverOpts) (at, self ui.Anchor) {
	switch {
	case o.Side == Above && o.Align == AlignEnd:
		return ui.AnchorTopEnd, ui.AnchorBottomEnd
	case o.Side == Above:
		return ui.AnchorTopStart, ui.AnchorBottomStart
	case o.Align == AlignEnd:
		return ui.AnchorBottomEnd, ui.AnchorTopEnd
	}
	return ui.AnchorBottomStart, ui.AnchorTopStart
}

// gone reports whether anchor showed nowhere in the frame before: it
// scrolled out of its scroll area (under the top bar too), or it was not
// built then (the page was left and opened again: a popover left open
// does not come back by itself). Its popover has nothing to point at.
func gone(anchor ui.Element) bool {
	r := anchor.Bounds()
	return r.W == 0 && r.H == 0 || !anchor.InView()
}

// DrawerW is a drawer's width (.drawer).
const DrawerW = 380

// Drawer slides a panel in at the window's right edge while *open
// (.drawer): its title and a Close button, body scrolling under them and
// foot's buttons at its bottom (foot may be nil). Escape, the Close button
// or a press on the dimmed page closes it, except with nui.Busy (unsaved
// input), which only Escape and Close close. On a phone it is a Sheet.
func Drawer(c *ui.Context, open *bool, title string, body, foot func(), opts ...nui.DialogOpt) ui.Element {
	k := nui.Tok(c)
	return nui.GuardDialog(c, open, opts, func(backdrop, panel ui.Element, closed *bool) {
		ww, wh := c.Size()
		if nui.IsPhoneWidth(ww) {
			sheetLook(c, backdrop, panel, wh)
		} else {
			// The backdrop is a column: the panel, the window's height, sits
			// at its right end (AlignItems), not its left.
			backdrop.Background(k.ScrimSoft).Justify(ui.Start).AlignItems(ui.End).Padding(0)
			// Opaque: at .97 the page's text showed through the form.
			panel.Width(min(DrawerW, ww-32)).Height(wh).Background(k.SheetBG).
				Shadow(-10, 0, 40, 0, ui.RGBA(30, 40, 80, .15)).Label(title)
		}
		floatBody(c, title, body, foot, closed, false)
	})
}

// Sheet shows a panel from the bottom of the window while *open: the
// phone's dialogs (SPEC §9), whatever the width. It closes as Drawer does.
func Sheet(c *ui.Context, open *bool, title string, body, foot func(), opts ...nui.DialogOpt) ui.Element {
	return nui.GuardDialog(c, open, opts, func(backdrop, panel ui.Element, closed *bool) {
		_, wh := c.Size()
		sheetLook(c, backdrop, panel, wh)
		floatBody(c, title, body, foot, closed, true)
	})
}

// sheetLook is a sheet's backdrop and panel (.scrim.sheet).
func sheetLook(c *ui.Context, backdrop, panel ui.Element, wh float32) {
	k := nui.Tok(c)
	backdrop.Background(k.Scrim)
	panel.Background(k.SheetBG).Clip()
	nui.PhoneSheet(c, backdrop, panel)
	panel.MaxHeight(wh * .88)
}

// floatBody is a drawer's or sheet's content: the head with the title and
// Close, the body scrolling, the foot.
func floatBody(c *ui.Context, title string, body, foot func(), closed *bool, sheet bool) {
	k := nui.Tok(c)
	if sheet {
		ui.Box(c).Size(36, 5).Radius(3).Background(k.Track).AlignSelf(ui.Center).MarginTop(6)
	}
	ui.Row(c).Padding(16, 14, 8, 18).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, title).FontSize(nui.FSH2).Bold().TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
		if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
			*closed = true
		}
	})
	nui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(6, 18-nui.ScrollGutter, 18, 18).Gap(12).Children(body)
	})
	if foot != nil {
		ui.Row(c).Padding(12, 18, 16, 18).Gap(8).Justify(ui.End).Shrink(0).Children(foot)
	}
}
