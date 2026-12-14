package nui

import "github.com/egoist/mygo/ui"

// Info is the ⓘ by a label whose meaning is not written under it (SPEC
// §11.3): on a computer its text is the button's hover tip and a click
// keeps it open in a small panel by the button; at a phone's width, where
// nothing hovers, a tap brings it up in a sheet from the bottom. title
// heads the sheet (the label it explains); text is the explanation.
//
//	ui.Row(c).Children(func() {
//		nui.SectLabel(c, title)
//		nui.Info(c, title, meaning)
//	})
//
// It keeps a phone's 44-point target without making its row taller: the
// room around the glyph is taken back by negative margins.
func Info(c *ui.Context, title, text string) ui.Element {
	k := Tok(c)
	ww, wh := c.Size()
	phone := IsPhoneWidth(ww)
	size, pull := float32(24), float32(-5)
	if phone {
		size, pull = 44, -15
	}
	b := ui.ButtonBase(c).Size(size, size).Margin(pull, pull/2, pull, pull/2).Radius(RBtn).Center().Shrink(0).
		TextColor(k.Text3).Label(T("About {0}", title))
	if !phone {
		b.Tooltip(text)
	}
	open := ui.Local(b, "info", func() bool { return false })
	if b.Hovered() || *open {
		b.TextColor(k.Text)
	}
	b.Children(func() { Icon(c, "info.circle", 13) })
	if b.Clicked() {
		*open = !*open
	}
	if !*open {
		return b
	}
	if phone {
		GuardDialog(c, open, nil, func(backdrop, panel ui.Element, closed *bool) {
			backdrop.Background(k.Scrim)
			panel.Background(k.SheetBG).Clip().Label(title)
			PhoneSheet(c, backdrop, panel)
			panel.MaxHeight(wh * .6)
			ui.Box(c).Size(36, 5).Radius(3).Background(k.Track).AlignSelf(ui.Center).MarginTop(6).Shrink(0)
			ui.Row(c).Padding(14, 12, 4, 18).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, title).FontSize(FSH2).Bold().TextColor(k.Text).Grow(1).MinWidth(0)
				if IconBtn(c, "xmark", T("Close"), 12).Clicked() {
					*closed = true
				}
			})
			Scroll(c).Shrink(1).MinHeight(0).Children(func() {
				ui.Text(c, text).FontSize(FS).LineHeight(1.55).TextColor(k.Text2).Wrap().Padding(4, 18-ScrollGutter, 24, 18)
			})
		})
		return b
	}
	ui.PopoverBase(c, b, open, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomStart, ui.AnchorTopStart).AttachEdgeMargin(8).MarginTop(6).
			Width(min(280, ww-16)).Padding(10, 12).Radius(RTile).
			Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).
			Shadow(0, 16, 40, 0, ui.RGBA(30, 40, 80, .18)).Label(title)
		panel.Children(func() {
			ui.Text(c, text).FontSize(FSSm).LineHeight(1.5).TextColor(k.Text2).Wrap()
		})
	})
	return b
}
