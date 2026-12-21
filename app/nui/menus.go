package nui

import (
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// The drawn menus' material. The toolkit paints a drawn menu's panel from
// the window's theme (an opaque Background, Border, Radius+2, a small
// shadow) and offers no theme field to change that: only the options of
// each PopoverMenu / PopoverMenuButton, which style the panel and its rows
// after the theme's look. MenuLook and ContextLook give them the app's glass:
// the glass plugin's material, which blurs what is under the menu (a real
// backdrop blur, GPU or CPU) and tones it so text reads over anything, with
// the hairline rim, the light along the top edge and the soft large shadow
// of Glass.

// phoneMenus is set by a phone's windows: their menus' glass is toned
// with the sheet's colour, as a phone's content is denser and more
// coloured under them (a blue Send button read as a blot through it).
var phoneMenus bool

// menuPanel styles a menu's panel, and each submenu's, as glass; at a
// phone's width, as a sheet from the bottom (phoneMenuSheet).
func menuPanel(c *ui.Context) func(ui.Element) {
	k := Tok(c)
	return func(panel ui.Element) {
		if ww, _ := c.Size(); IsPhoneWidth(ww) {
			phoneMenuSheet(c, panel)
			return
		}
		g := glass.Glass{}
		if phoneMenus {
			g.Tint = k.SheetBG.Alpha(.7)
		}
		panel.Material(g).Radius(RTile).
			Border(1, k.GlassBorder).NoShadow().
			Shadow(0, 10, 36, 0, k.GlassShadow).Shadow(0, 2, 8, 0, k.GlassShadow.Alpha(.5)).
			InsetShadow(0, 1, 0, 0, k.GlassHighlight)
	}
}

// phoneMenuSheet makes a drawn menu's panel a sheet from the bottom of
// the window, as kit.Sheet is (SPEC §9): a phone has no room by the ⋯ or
// the row for a panel, and a thumb reaches the bottom. The items and their
// groups stay the menu's own; only the panel moves. Its huge spread shadow
// is the sheet's scrim, and a tap on it closes the menu, as a press outside
// a menu does. A submenu comes up as a sheet over it.
func phoneMenuSheet(c *ui.Context, panel ui.Element) {
	k := Tok(c)
	ww, wh := c.Size()
	_, r, b, l := c.SafeArea()
	w := ww - r - l
	panel.AttachTo(c.Root(), ui.AnchorBottomStart, ui.AnchorBottomStart).AttachEdgeMargin(0).
		Width(w).MinWidth(w).MaxWidth(w).MaxHeight(wh*.88).
		Background(k.SheetBG).Border(0, ui.Transparent).Radius(18, 18, 0, 0).
		Padding(4, 10, b+14, 10).
		NoShadow().Shadow(0, 0, 0, 2*max(ww, wh), k.Scrim)
	ui.Box(c).Size(36, 5).Radius(3).Background(k.Track).AlignSelf(ui.Center).Margin(2, 0, 8, 0).Shrink(0)
	SheetGrip(c, panel, func() { menuClose = true }) // a swipe down closes it
}

// MenuGlass styles the panel of a popover (the model picker, a dropdown) as
// the drawn menus' panels are, so that they are one material. The caller
// sets the panel's size, padding and radius.
func MenuGlass(c *ui.Context, panel ui.Element) ui.Element {
	menuPanel(c)(panel)
	return panel
}

// menuRow rounds a row of the menu, inset from the panel's edges; in a
// phone's sheet it is a row a finger hits.
func menuRow(c *ui.Context) func(ui.Element) {
	return func(item ui.Element) {
		if ww, _ := c.Size(); IsPhoneWidth(ww) {
			item.MinHeight(44).Radius(10)
			return
		}
		item.Radius(RBtn - 1)
	}
}

// MenuLook is the options of a menu button's drawn menu: glass, or a sheet
// from the bottom at a phone's width. Every drawn menu takes it (or
// ContextLook), so that every ⋯ is a sheet on a phone. Pass the button's
// own options (placement, Open) to keep them.
func MenuLook(c *ui.Context, o ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var opt ui.PopoverMenuButtonOptions
	if len(o) > 0 {
		opt = o[0]
	}
	opt.Panel, opt.Item = menuPanel(c), menuRow(c)
	return opt
}

// PlainLook is the options of a menu button's drawn menu that keeps the
// toolkit's own look on a computer (the image viewer's ⋯, a message's
// long press): only at a phone's width is it the sheet MenuLook makes.
func PlainLook(c *ui.Context, o ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	if ww, _ := c.Size(); IsPhoneWidth(ww) {
		return MenuLook(c, o...)
	}
	var opt ui.PopoverMenuButtonOptions
	if len(o) > 0 {
		opt = o[0]
	}
	return opt
}

// ContextLook is the options of a right-click (or long-press) menu drawn
// in the window: glass, or a sheet on a phone, as MenuLook.
func ContextLook(c *ui.Context) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Panel: menuPanel(c), Item: menuRow(c)}
}

// MenuGroup starts a group of a menu: a hairline between it and what is
// above (none for the first), and a small label over it. The label is an
// item that cannot be chosen, as a node menu's head is.
func MenuGroup(m *ui.Menu, id, label string, first bool) {
	if !first {
		m.Separator()
	}
	m.Item(label).ID("group-" + id).Disabled(true).Content(func(x ui.MenuItemContent) {
		ui.Text(x.Context, label).FontSize(FSXs).FontWeight(600).LetterSpacing(0.3).TextColor(x.Muted).SingleLine()
	})
}

// MenuLine gives an item a small leading icon, as the node menu's items
// have, and, when sub is not "", one short line under its label.
func MenuLine(it *ui.MenuItem, icon, label, sub string) *ui.MenuItem {
	return it.Content(func(x ui.MenuItemContent) {
		c := x.Context
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			Icon(c, icon, 14).Shrink(0)
			ui.Column(c).MinWidth(0).Shrink(1).Children(func() {
				ui.Text(c, label).TextColor(x.Text).SingleLine()
				if sub != "" {
					ui.Text(c, sub).FontSize(FSSm).TextColor(x.Muted).SingleLine()
				}
			})
		})
	})
}
