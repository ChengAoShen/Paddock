package nui

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The app's menus: a button's (MenuButton) and a right click's or long
// press's (ContextMenu), one look. On a computer a panel of the app's
// glass (MenuGlass) by the button or at the pointer; at a phone's width a
// sheet from the bottom, as kit.Sheet is (SPEC §9): a phone has no room by
// the ⋯ or the row for a panel, and a thumb reaches the bottom.

// Menu is a menu being built, by the function given to MenuButton or
// ContextMenu, which runs each time the menu opens, reading the app's
// state as it is then.
//
//	nui.MenuButton(more, func(m *nui.Menu) {
//		m.Item(nui.T("Rename…")).Icon("rename").OnClick(rename)
//		m.Separator()
//		m.Item(nui.T("Delete…")).Icon("trash").Danger().OnClick(remove)
//	})
type Menu struct {
	items    []*MenuItem
	maxWidth float32
	from     ui.Rect
}

// MenuItem is an item of a Menu. Its methods set it up and return it.
type MenuItem struct {
	label, id, icon, sub, tip, trail string
	disabled, danger, marked, on     bool
	line, head                       bool
	click                            func()
	submenu                          func(*Menu)
	content                          func()
}

// build fills the menu as it opens: with the app's state as it is then,
// read once.
func (m *Menu) build(fn func(m *Menu)) {
	ui.Untrack(func() struct{} { fn(m); return struct{}{} })
}

// Item adds an item.
func (m *Menu) Item(label string) *MenuItem {
	it := &MenuItem{label: label}
	m.items = append(m.items, it)
	return it
}

// Submenu adds an item that opens a menu of its own.
func (m *Menu) Submenu(label string, build func(m *Menu)) *MenuItem {
	it := m.Item(label)
	it.submenu = build
	return it
}

// Separator adds a line between groups of items.
func (m *Menu) Separator() { m.items = append(m.items, &MenuItem{line: true}) }

// Head adds a small label that cannot be chosen: a menu's title, or a
// group's.
func (m *Menu) Head(label string) *MenuItem {
	it := m.Item(label)
	it.head, it.disabled = true, true
	return it
}

// Group starts a group of items: a line under what is above (none for the
// first) and its label.
func (m *Menu) Group(label string) {
	if len(m.items) > 0 {
		m.Separator()
	}
	m.Head(label)
}

// MaxWidth bounds the menu's width on a computer.
func (m *Menu) MaxWidth(w float32) *Menu { m.maxWidth = w; return m }

// ID names the item for tests and automation, whatever the language.
func (it *MenuItem) ID(id string) *MenuItem { it.id = id; return it }

// Icon shows an icon before the label.
func (it *MenuItem) Icon(name string) *MenuItem { it.icon = name; return it }

// Sub is a short line under the label.
func (it *MenuItem) Sub(line string) *MenuItem { it.sub = line; return it }

// Tooltip explains the item, why it is disabled above all.
func (it *MenuItem) Tooltip(tip string) *MenuItem { it.tip = tip; return it }

// Trailing is a faint text at the item's end, as its shortcut.
func (it *MenuItem) Trailing(t string) *MenuItem { it.trail = t; return it }

// Disabled dims the item, which cannot be chosen.
func (it *MenuItem) Disabled(off bool) *MenuItem { it.disabled = off; return it }

// Danger shows it in red: it deletes something.
func (it *MenuItem) Danger() *MenuItem { it.danger = true; return it }

// Checked makes it one that is on or off, with a check when on.
func (it *MenuItem) Checked(on bool) *MenuItem { it.marked, it.on = true, on; return it }

// OnClick is what choosing it does, after the menu closed.
func (it *MenuItem) OnClick(fn func()) *MenuItem { it.click = fn; return it }

// Content makes what the item shows in place of its icon and label.
func (it *MenuItem) Content(fn func()) *MenuItem { it.content = fn; return it }

// From is where the menu was opened from, in the window: its button, or
// the element right-clicked. What an item opens beside it goes there
// (NewAt.Anchor).
func (m *Menu) From() ui.Rect { return m.from }

// MenuOpts place a MenuButton's menu, and open and close it from outside.
type MenuOpts struct {
	Placement ui.Placement
	Open      *ui.Signal[bool]
}

// MenuEnd lines a menu up with its button's end: a ⋯ at a row's end.
var MenuEnd = MenuOpts{Placement: ui.Placement{Align: s.End}}

// MenuButton makes b the button of a menu, and returns b.
func MenuButton(b ui.Element, build func(m *Menu), opts ...MenuOpts) ui.Element {
	var o MenuOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.Open == nil {
		o.Open = ui.NewSignal(false)
	}
	if o.Placement.Offset == 0 {
		o.Placement.Offset = 4
	}
	showMenu(b, b.MenuBase(o.Open), o.Open, build, o.Placement)
	return b
}

// ContextMenu gives e a menu on a right click, a long press or the menu
// key, and returns e.
func ContextMenu(e ui.Element, build func(m *Menu)) ui.Element {
	open := ui.NewSignal(false)
	showMenu(e, ui.ContextMenuBase(e, open), open, build, ui.Placement{})
	return e
}

// MenuSheet is a phone's menu with no button in the page: a button of the
// system's bar sets open.
func MenuSheet(open *ui.Signal[bool], build func(m *Menu)) {
	menuSheet(open, func() *Menu {
		m := &Menu{}
		m.build(build)
		return m
	})
}

func showMenu(from ui.Element, parts *ui.MenuParts, open *ui.Signal[bool], build func(m *Menu), place ui.Placement) {
	made := func() *Menu {
		m := &Menu{from: from.Bounds()}
		m.build(build)
		return m
	}
	ui.Show(PhoneWidth(), func() {
		menuSheet(open, made)
	}, func() {
		parts.Popup(func(panel ui.Element) { menuPanel(parts, panel, made()) }, place)
	})
}

// menuPanel fills a menu's panel on a computer.
func menuPanel(parts *ui.MenuParts, panel ui.Element, m *Menu) {
	MenuGlass(panel).Style(s.Padding(4), s.MinWidth(180), s.Overflow(s.Scroll))
	if m.maxWidth > 0 {
		panel.Style(s.MaxWidth(m.maxWidth))
	}
	marks := m.marks()
	for _, it := range m.items {
		if it.line {
			parts.Separator().Style(s.Height(1), s.Margin(4, 8), s.NoShrink(true), s.Background(Tok().BtnBorder))
			continue
		}
		if it.submenu != nil {
			sub := parts.Submenu()
			it.row(sub.Trigger, marks)
			sub.Popup(func(panel ui.Element) {
				inner := &Menu{maxWidth: m.maxWidth, from: m.from}
				inner.build(it.submenu)
				menuPanel(sub, panel, inner)
			}, ui.Placement{Side: ui.SideRight, Offset: 2})
			continue
		}
		it.row(parts.Item(), marks)
	}
}

func (m *Menu) marks() bool {
	for _, it := range m.items {
		if it.marked {
			return true
		}
	}
	return false
}

var menuRow = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Padding(6, 8), s.Radius(RBtn-1), s.NoShrink(true),
	s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)))

// menuQuiet is a row's second text, in the row's own color under the
// highlight.
var menuQuiet = s.Of(s.FontSize(FSSm), s.SingleLine(true), s.TextColor(tokens.Text2), s.GroupFocusWithin(s.TextColor(s.Palette.AccentText)))

// row fills an item's row. Its texts take the row's color, so that the
// one highlighted turns them all.
func (it *MenuItem) row(row ui.Element, marks bool, look ...s.Attr) {
	k := Tok()
	row.Group().Style(menuRow).DimDisabled(false).Label(it.label).Disabled(it.disabled)
	switch {
	case it.disabled:
		row.Style(s.TextColor(k.Text2))
	case it.danger:
		row.Style(s.TextColor(k.Red))
	default:
		row.Style(s.TextColor(k.Text))
	}
	if it.id != "" {
		row.Key(it.id)
	}
	if it.tip != "" {
		row.Tooltip(it.tip)
	}
	if it.marked {
		row.Checked(it.on)
	}
	if it.click != nil {
		row.OnClick(it.click)
	}
	quiet := menuQuiet
	if len(look) > 0 {
		quiet = look[0]
	}
	row.Children(func() { it.body(marks, quiet) })
}

func (it *MenuItem) body(marks bool, quiet s.Attr) {
	if marks {
		ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if it.on {
				Icon("check", 13)
			}
		})
	}
	switch {
	case it.content != nil:
		it.content()
	case it.head:
		ui.Text(it.label).Style(s.FontSize(FSXs), s.FontWeight(600), s.LetterSpacing(0.3), s.SingleLine(true))
	default:
		if it.icon != "" {
			Icon(it.icon, 14).Style(s.NoShrink(true))
		}
		ui.Column().Style(s.MinWidth(0), s.Shrink(1)).Children(func() {
			ui.Text(it.label).Style(s.SingleLine(true))
			if it.sub != "" {
				ui.Text(it.sub).Style(quiet)
			}
		})
	}
	if it.trail != "" || it.submenu != nil {
		ui.Spacer()
	}
	if it.trail != "" {
		ui.Text(it.trail).Style(quiet, s.NoShrink(true), s.FontSize(FS), s.Margin(0, 0, 0, 16))
	}
	if it.submenu != nil {
		Icon("chevron.right", 11).Style(s.NoShrink(true))
	}
}

// menuSheet shows a menu as a phone's sheet; a submenu takes the sheet
// over, under a row that goes back.
func menuSheet(open *ui.Signal[bool], made func() *Menu) {
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		PhoneSheet(backdrop, panel)
		panel.Role(ui.RoleMenu)
		SheetHandle()
		stack := ui.NewSignalFunc([]*Menu{made()}, nil)
		Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() int { return len(stack.Get()) }, func(n int) {
				ui.Column().Style(s.Padding(4, 10-ScrollGutter/2, 14, 10)).Children(func() {
					if n > 1 {
						back := &MenuItem{label: T("Back"), icon: "chevron.left"}
						sheetRow(back, false).OnClick(func() { stack.Update(func(m []*Menu) []*Menu { return m[:len(m)-1] }) })
					}
					m := stack.Peek()[n-1]
					marks := m.marks()
					for _, it := range m.items {
						if it.line {
							ui.Box().Style(s.Height(1), s.Margin(4, 0), s.NoShrink(true), s.Background(Tok().Hairline))
							continue
						}
						sheetRow(it, marks).OnClick(func() {
							if it.submenu != nil {
								sub := &Menu{from: m.from}
								sub.build(it.submenu)
								stack.Update(func(m []*Menu) []*Menu { return append(m[:len(m):len(m)], sub) })
								return
							}
							done()
							if it.click != nil {
								it.click()
							}
						})
					}
				})
			})
		})
	})
}

// sheetQuiet is menuQuiet on a sheet, whose rows have no highlight.
var sheetQuiet = s.Of(s.FontSize(FSSm), s.SingleLine(true), s.TextColor(tokens.Text2))

// sheetRow is an item's row in a phone's sheet: one a finger hits.
func sheetRow(it *MenuItem, marks bool) ui.Element {
	b := ui.ButtonBase().Style(s.Justify(s.Start))
	click := it.click
	it.click = nil // the sheet closes first, then runs it
	it.row(b, marks, sheetQuiet)
	it.click = click
	b.Style(s.FontSize(15), s.MinHeight(44), s.Radius(10), s.Focused(s.Background(s.Transparent), s.TextColor(Tok().Text)), s.Pressed(s.Background(Tok().Hover)))
	if it.head {
		b.Style(s.MinHeight(24))
	}
	return b
}

// MenuGlass gives a menu's or a list's panel the app's glass, which blurs
// what is under it and tones it so that text reads over anything, with the
// hairline rim, the light along the top edge and the soft large shadow of
// Glass. The caller sets its size and padding.
func MenuGlass(panel ui.Element) ui.Element {
	k := Tok()
	return panel.Material(glass.Glass{}).Style(s.Radius(RTile), s.BorderWidth(1), s.BorderColor(k.GlassBorder), s.Shadow(
		s.BoxShadow{Y: 10, Blur: 36, Color: k.GlassShadow},
		s.BoxShadow{Y: 2, Blur: 8, Color: k.GlassShadow.Alpha(.5)},
		s.BoxShadow{Y: 1, Color: k.GlassHighlight, Inset: true},
	))
}
