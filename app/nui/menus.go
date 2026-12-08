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

// menuPanel styles a menu's panel, and each submenu's, as glass.
func menuPanel(k *Tokens) func(ui.Element) {
	return func(panel ui.Element) {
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

// MenuGlass styles the panel of a popover (the model picker, a dropdown) as
// the drawn menus' panels are, so that they are one material. The caller
// sets the panel's size, padding and radius.
func MenuGlass(c *ui.Context, panel ui.Element) ui.Element {
	menuPanel(Tok(c))(panel)
	return panel
}

// menuRow rounds a row of the menu, inset from the panel's edges.
func menuRow(item ui.Element) { item.Radius(RBtn - 1) }

// MenuLook is the options of a menu button's drawn menu: glass. Pass the
// button's own options (placement, Open) to keep them.
func MenuLook(c *ui.Context, o ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var opt ui.PopoverMenuButtonOptions
	if len(o) > 0 {
		opt = o[0]
	}
	opt.Panel, opt.Item = menuPanel(Tok(c)), menuRow
	return opt
}

// ContextLook is the options of a right-click menu drawn in the window:
// glass, as MenuLook.
func ContextLook(c *ui.Context) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Panel: menuPanel(Tok(c)), Item: menuRow}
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
