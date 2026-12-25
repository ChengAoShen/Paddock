package nui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The shared pieces of the pages. Each returns its element, to add to with
// Style (`nui.Card().Style(s.Padding(14, 16))`). A text takes a string, or a
// function, signal or memo it follows. A control that changes a value takes
// what it shows and what a choice does:
//
//	nui.Toggle(func() bool { return a.Settings().Notify.Done }, func(on bool) { … })
//	nui.Toggle(open, nil) // a *ui.Signal[bool]: it sets the signal

// ── Materials ───────────────────────────────────────────────

var (
	glassLook = style.Of(style.Background(tokens.GlassBG), style.BorderWidth(1), style.BorderColor(tokens.GlassBorder),
		style.Shadow(style.BoxShadow{Y: 1, Color: tokens.GlassHighlight, Inset: true}, style.BoxShadow{Y: 8, Blur: 32, Color: tokens.GlassShadow}))
	frostLook = style.Of(style.Background(tokens.FrostBG), style.BorderWidth(1), style.BorderColor(tokens.FrostBorder))
)

// Glass styles e as theme.css's .glass: the translucent material of the
// top bar, the sidebar and the stage's panels, with its hairline rim, the
// light along its top edge and its soft shadow. Give it a Radius.
func Glass(e ui.Element) ui.Element { return e.Style(glassLook) }

// Frost styles e as theme.css's .frost: cards, segmented tracks, the
// glass buttons of the top bar.
func Frost(e ui.Element) ui.Element { return e.Style(frostLook) }

// Panel is a glass panel of the stage (.panel.glass): a column clipped to
// its rounded corners. Pages that lay out their own stage (PageDef
// OwnStage) build theirs with it.
func Panel() ui.Element {
	return Glass(ui.Column().Style(style.Radius(RPanel), style.Overflow(style.Clip), style.MinHeight(0), style.MinWidth(0)))
}

// Card is the mockups' chip material (.card): frost, a hairline rim,
// rounded 14. A column; pad it yourself or use CardList for rows.
func Card() ui.Element {
	return Frost(ui.Column().Style(style.Radius(RCard), style.Overflow(style.Clip)))
}

// CardList is a card of rows divided by hairlines (.card.list): settings
// rows, lists of items.
func CardList(rows func()) ui.Element {
	return Card().Dividers(style.Rule{Width: 1, Color: tokens.Hairline}).Children(rows)
}

// ── Headings and text ───────────────────────────────────────

// The room between a page's glass panel and what the page shows, the same
// on every page so that every title, and the content under it, starts at
// one place: PageTop above, PageSide at the left and at the right.
const (
	PageTop  = 18
	PageSide = 20
)

// PageColumn is the column a page is laid out in inside its panel, with
// the room PageTop and PageSide around it and bottom under it. The frame
// builds it for the pages in one scrolling panel; an OwnStage page that
// shows a PageHead builds its own with it. It starts at the panel's left
// (a page's MaxWidth only bounds its right).
func PageColumn(bottom float32) ui.Element {
	return ui.Column().Style(style.Padding(PageTop, PageSide, bottom, PageSide))
}

// headTitleMin is the least room a page head keeps for its title.
const headTitleMin = 220

// PageGap is the room between a page's head (its title, the line under it
// and its controls) and the first thing under it, the same on every page:
// a page whose column has a gap of its own takes the head's margin away.
const PageGap = 16

// headTitleH is the height of a page title's line (FSH1); headAround is
// the room above and below it the head's controls may take to be centred
// on it.
const (
	headTitleH = 28
	headAround = 4
)

// PageHead is a page's title (.pagehead h1), with a line under it ("" for
// none) and controls at its end (trailing may be nil).
func PageHead[V, W ui.StringValue](title V, sub W, trailing func()) ui.Element {
	line := StringOf(sub)
	return pageHead(StringOf(title), "", func() {
		shownText(line, func() ui.Element { return ui.Text(line).Style(style.TextColor(tokens.Text2)) })
	}, trailing)
}

// PageHeadBy is PageHead whose line under the title the page builds (sub,
// nil for none), for a line of several pieces. The title stays at the top
// of the head however tall trailing is. Trailing sits on the title's row,
// centred on the title (a part taller than the title and the room around
// it hangs from the head's top), and under the title only where the two
// would not fit side by side.
func PageHeadBy[V ui.StringValue](title V, sub, trailing func()) ui.Element {
	return pageHead(StringOf(title), "", sub, trailing)
}

// PageHeadTip is PageHeadBy whose explanation is the title's hover tip, not
// a grey line under it (SPEC §11.3): the line (sub, nil for none) is only
// for facts. The tip is the title's alone: hung on the whole head it showed
// in the middle of the window, far from the pointer.
func PageHeadTip[V ui.StringValue](title V, tip string, sub, trailing func()) ui.Element {
	return pageHead(StringOf(title), tip, sub, trailing)
}

func pageHead(title func() string, tip string, sub, trailing func()) ui.Element {
	// The title keeps room for a line of its own: where the trailing part
	// leaves it less, that part goes under it (Subscriptions' figures
	// stood the title up one character a line in a narrow window).
	return ui.Row().Style(style.Wrap(true), style.Align(style.Start), style.Gap(16), style.Margin(4, 0, PageGap, 0)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(headTitleMin), style.Gap(4), style.AlignSelf(style.Start)).Children(func() {
			t := ui.Text(title).Style(style.FontSize(FSH1), style.FontWeight(style.Bold), style.LetterSpacing(-0.24), style.TextColor(tokens.Text), style.AlignSelf(style.Start))
			if tip != "" {
				t.Tooltip(tip)
			}
			if sub != nil {
				sub()
			}
		})
		if trailing != nil {
			ui.Row().Style(style.MinHeight(headTitleH+2*headAround), style.Margin(-headAround, 0, 0, 0), style.Align(style.Center), style.Gap(8)).Children(trailing)
		}
	})
}

// shownText makes el while text is not "": a line that takes no room when
// there is nothing to say.
func shownText(text func() string, el func() ui.Element) {
	ui.Show(func() bool { return text() != "" }, func() { el() })
}

// GroupHead is the title over a card of settings (.ghead).
func GroupHead[V ui.StringValue](label V) ui.Element {
	return ui.Text(label).Style(style.FontSize(FSSm), style.FontWeight(500), style.TextColor(tokens.Text2), style.Padding(16, 4, 6, 4))
}

// SectLabel is a small capital-like label (.sectlabel, .label).
func SectLabel[V ui.StringValue](label V) ui.Element {
	return ui.Text(label).Style(style.FontSize(FSXs), style.FontWeight(600), style.LetterSpacing(0.44), style.TextColor(tokens.Text3))
}

// Faint is secondary small text (.faint.tiny), as a row's subtitle.
func Faint[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(FSXs), style.TextColor(tokens.Text3))
}

// Muted is text in the second label color (.muted).
func Muted[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.TextColor(tokens.Text2))
}

// ErrorText is an error said in red (.err-item): a raw one in plain words
// (PlainError), the raw text in its tooltip.
func ErrorText[V ui.StringValue](s V) ui.Element {
	get := StringOf(s)
	return ui.Text(func() string { plain, _ := PlainError(get()); return plain }).
		Style(style.FontSize(FSSm), style.TextColor(tokens.RedFG), style.Padding(8, 12), style.Radius(RBtn), style.Background(tokens.RedBG)).
		Tooltip(func() string { _, raw := PlainError(get()); return raw })
}

// ── Rows ────────────────────────────────────────────────────

// SettingRow is a row of a settings card (settings.tsx's Row): a title,
// a faint line under it ("" for none), and the control at the end.
func SettingRow[V, W ui.StringValue](title V, sub W, control func()) ui.Element {
	return settingRow(StringOf(title), StringOf(sub), "", control)
}

// SettingRowTip is SettingRow whose title has an ⓘ with tip: what the
// setting means, where a grey line would only explain it (SPEC §11.3); a
// hover tip on a computer, a sheet from a tap on a phone (Info).
func SettingRowTip[W ui.StringValue](title string, sub W, tip string, control func()) ui.Element {
	return settingRow(StringOf(title), StringOf(sub), tip, control)
}

func settingRow(title, sub func() string, tip string, control func()) ui.Element {
	return ui.Row().Style(style.MinHeight(52), style.Padding(8, 14), style.Gap(10)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			if tip != "" {
				ui.Row().Style(style.Gap(2), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					ui.Text(title).Style(style.TextColor(tokens.Text), style.Shrink(1), style.MinWidth(0)).Tooltip(tip)
					Info(ui.Untrack(title), tip)
				})
			} else {
				ui.Text(title).Style(style.TextColor(tokens.Text))
			}
			shownText(sub, func() ui.Element { return Faint(sub) })
		})
		if control != nil {
			control()
		}
	})
}

// ── Buttons ─────────────────────────────────────────────────

// BtnKind is a button's look (.btn, .btn.primary, .btn.ghost, .btn.danger).
type BtnKind int

const (
	BtnDefault BtnKind = iota
	BtnPrimary
	BtnGhost
	BtnDanger  // leads to a loss: red words
	BtnDestroy // the button that does it, in a dialog that asked: all red
)

// BtnSize is a button's height: 32 (default), 28 (.sm), 24 (.xs).
type BtnSize int

const (
	BtnMd BtnSize = iota
	BtnSm
	BtnXs
)

// InspectButton is used by the headless geometry test to read the rectangles
// of visual children, which are folded into the button's accessibility node.
var InspectButton func(label string, button, icon, text ui.Element)

var (
	btnBase  = style.Of(style.Gap(6), style.Radius(RBtn), style.NoShrink(true), style.FontWeight(500), style.TextColor(tokens.Text))
	btnSizes = [...]style.Attr{
		BtnMd: style.Of(style.Height(32), style.Padding(0, 12), style.FontSize(FSSm)),
		BtnSm: style.Of(style.Height(28), style.Padding(0, 10), style.FontSize(FSSm)),
		BtnXs: style.Of(style.Height(24), style.Padding(0, 8), style.FontSize(FSXs)),
	}
	btnRim   = style.Of(style.Background(tokens.BtnBG), style.BorderWidth(1), style.BorderColor(tokens.BtnBorder), style.Hover(style.Opacity(.92)))
	btnKinds = [...]style.Attr{
		BtnDefault: btnRim,
		BtnPrimary: style.Of(style.Background(tokens.Accent), style.TextColor(tokens.AccentFG), style.FontWeight(600), style.Hover(style.Opacity(.92))),
		BtnGhost:   style.Hover(style.Background(tokens.Hover)),
		BtnDanger:  style.Of(btnRim, style.TextColor(tokens.RedFG)),
		BtnDestroy: style.Of(style.Background(tokens.Red), style.TextColor(tokens.AccentFG), style.FontWeight(600), style.Hover(style.Opacity(.92))),
	}
)

// Btn is a button of the pages. icon names an icon before the label (""
// for none). Give it OnClick; Disabled dims it.
//
//	nui.Btn(nui.T("Retry"), "", nui.BtnDefault, nui.BtnSm).OnClick(retry)
func Btn[V, W ui.StringValue](label V, icon W, kind BtnKind, size BtnSize) ui.Element {
	b := ui.ButtonBase().Style(btnBase, btnSizes[size], btnKinds[kind]).Label(label)
	text, name := StringOf(label), StringOf(icon)
	return b.Children(func() {
		var glyph, t ui.Element
		ui.Show(func() bool { return name() != "" }, func() { glyph = Icon(name, 12) })
		ui.Show(func() bool { return text() != "" }, func() { t = ui.Text(text).Style(style.SingleLine(true)) })
		if InspectButton != nil {
			InspectButton(ui.Untrack(text), b, glyph, t)
		}
	})
}

// IconBtn is a square button showing an icon (.iconbtn): label names it
// for the tooltip and assistive technology.
func IconBtn[V, W ui.StringValue](icon V, label W, size float32) ui.Element {
	b := ui.ButtonBase().Style(style.Width(size+14), style.Height(size+14), style.Radius(RBtn), style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(tokens.Text2), style.Hover(style.Background(tokens.Hover), style.TextColor(tokens.Text))).Label(label).Tooltip(label)
	return b.Children(func() {
		glyph := Icon(icon, size)
		if InspectButton != nil {
			InspectButton(ui.Untrack(StringOf(label)), b, glyph, ui.Element{})
		}
	})
}

// ── Choices ─────────────────────────────────────────────────

// controlled is the signal of a control that shows what get says: a choice
// (the control's OnChange runs changed) goes to set, and what get says
// after it shows. A nil set writes get's own signal.
func controlled[T comparable](value any, get func() T, set func(T)) (sig *ui.Signal[T], changed func()) {
	if own, ok := value.(*ui.Signal[T]); ok && set == nil {
		return own, func() {}
	}
	sig = ui.NewSignal(ui.Untrack(get))
	ui.Watch(get, func(v, _ T) { sig.Set(v) })
	gone := false
	ui.OnCleanup(func() { gone = true })
	return sig, func() {
		if v := sig.Peek(); v != get() {
			if set != nil {
				set(v)
			}
			ui.Flush()
			if !gone { // the choice may have taken the control away
				sig.Set(get())
			}
		}
	}
}

// Option is a choice of a Seg or a Dropdown: its value and its label
// (already translated); Icon names an icon, Logo a vendor logo key.
type Option struct {
	Value, Label string
	Icon, Logo   string
	Hint         string // a faint line after the label in a dropdown
	// A dropdown's machine (MachineChoice): the light before its name, the
	// tags after it, shown in the button too; Off, it cannot be chosen.
	Dot  style.Color
	Tags [2]string
	Off  bool
}

// Opts makes options from value, label pairs.
func Opts(pairs ...string) []Option {
	o := make([]Option, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		o = append(o, Option{Value: pairs[i], Label: pairs[i+1]})
	}
	return o
}

// Seg is the segmented pills of the pages (.seg), for two to four short
// options: the one whose Value is value is on, and set runs with the one
// chosen (nil: value is a *ui.Signal[string], which it sets).
//
//	nui.Seg(theme, nui.Opts("system", nui.T("System"), "light", nui.T("Light")), nil)
func Seg[V ui.StringValue](value V, options []Option, set func(string)) ui.Element {
	return seg(value, options, set, false)
}

// SegFull is Seg across the whole width of its column, a finger high, its
// segments sharing it equally (a phone's view switches, SPEC §3, §5).
func SegFull[V ui.StringValue](value V, options []Option, set func(string)) ui.Element {
	return seg(value, options, set, true)
}

var (
	segOn    = style.Of(style.Background(tokens.SegOn), style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: tokens.SegOnShadow}), style.TextColor(tokens.Text), style.FontWeight(600))
	segOf    = style.Of(style.Height(26), style.Padding(0, 12), style.Gap(5), style.Align(style.Center), style.Radius(RTab), style.FontSize(FSSm), style.TextColor(tokens.Text2), style.Hover(style.Background(tokens.Hover)))
	segShare = style.Of(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(PhoneTap-6), style.Radius(RItem), style.FontSize(14), style.Padding(0, 4), style.Justify(style.Center))
)

// SegOn is the look of the segment chosen while on, for a list of choices
// drawn another way (Settings' directory).
func SegOn(on func() bool) style.Attr {
	return style.When(on, segOn, style.Hover(style.Background(tokens.SegOn)))
}

func seg[V ui.StringValue](value V, options []Option, set func(string), full bool) ui.Element {
	get := StringOf(value)
	index := func() int {
		v := get()
		for i, o := range options {
			if o.Value == v {
				return i
			}
		}
		return -1
	}
	if own, ok := any(value).(*ui.Signal[string]); ok && set == nil {
		set = own.Set
	}
	at, changed := controlled(nil, index, func(i int) { set(options[i].Value) })
	seg := ui.SegmentedBase(at)
	Frost(seg.Group.Style(style.Padding(3), style.Gap(2), style.Radius(10), style.NoShrink(true)))
	if full {
		seg.Group.Style(style.AlignSelf(style.Stretch), style.Width(style.Fill), style.Height(PhoneTap), style.Radius(RTile), style.Background(tokens.Well), style.BorderWidth(0))
	}
	return seg.Group.OnChange(changed).Children(func() {
		for i, o := range options {
			sg := seg.Segment().Label(o.Label).Style(segOf)
			if full {
				sg.Style(segShare)
			}
			sg.Style(SegOn(func() bool { return at.Get() == i }))
			sg.Children(func() {
				if o.Icon != "" {
					Icon(o.Icon, 13)
				}
				t := ui.Text(o.Label).Style(style.SingleLine(true))
				if full {
					t.Style(style.Shrink(1), style.MinWidth(0))
				}
			})
		}
	})
}

// DropdownOpts are a Dropdown's options beyond its choices.
type DropdownOpts struct {
	Label       string // shown before the choice in the button, faint ("Show")
	Placeholder string // the button's text when the value matches no option
	Small       bool   // 28 high (.dd.sm)
	Icon        string // an icon before the choice
	Width       float32
	// Field gives it the field's material and the width of its cell, the
	// chevron at the end (.dd.nt-dd: the member rows of a draft).
	Field bool
	// Text is shown in the button instead of the choice's label (a short
	// name in a narrow toolbar); IconOnly shows Icon and the chevron alone.
	Text     string
	IconOnly bool
}

// trigger styles a dropdown's button.
func (o DropdownOpts) trigger(b ui.Element, open func() bool) ui.Element {
	h, fs := float32(32), float32(FS)
	if o.Small {
		h, fs = 28, FSSm
	}
	Frost(b.Style(style.Height(h), style.Padding(0, 10, 0, 12), style.Gap(6), style.Radius(RBtn), style.NoShrink(true), style.MaxWidth(240), style.FontSize(fs)))
	if o.Width > 0 {
		b.Style(style.Width(o.Width))
	}
	if o.Field {
		b.Style(style.Background(tokens.FieldBG), style.BorderColor(tokens.FieldBorder), style.MaxWidth(1e5), style.Shrink(1), style.MinWidth(0), style.Justify(style.Start))
	}
	return b.Style(style.Hover(style.Shadow(style.BoxShadow{Spread: 3, Color: tokens.AccentGlow})), style.When(open, style.BorderColor(tokens.AccentLine)))
}

var (
	listPanel = style.Of(style.Padding(6), style.Gap(1), style.MinWidth(160), style.MaxWidth(360), style.MaxHeight(420), style.Overflow(style.Scroll))
	listRow   = style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Start), style.MinHeight(32), style.Padding(0, 10, 0, 6), style.Gap(8), style.Radius(RBtn), style.NoShrink(true),
		style.FontSize(FS), style.TextColor(tokens.Text), style.Hover(style.Background(tokens.Hover)), style.Focused(style.Background(tokens.Hover)))
	listPlace = ui.Placement{Offset: 4, EdgeMargin: popEdge}
)

// Dropdown is the one control for choosing from a list (dropdown.tsx): a
// frost button with the choice and a chevron, opening a glass list of the
// options with a check at the chosen one. value is the chosen Value, and
// set runs with the one chosen (nil: value is a *ui.Signal[string], which
// it sets). Segments (Seg) are for two to four short options; anything
// longer, or any list from data, is a Dropdown.
func Dropdown[V ui.StringValue, L ui.ListValue[Option]](value V, options L, o DropdownOpts, set func(string)) ui.Element {
	get, list := StringOf(value), ListOf[Option](options)
	chosen, changed := controlled(value, get, set)
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(chosen, open)
	at := func() Option {
		for _, opt := range list() {
			if opt.Value == get() {
				if opt.Icon == "" {
					opt.Icon = o.Icon
				}
				return opt
			}
		}
		none := o.Placeholder
		if none == "" {
			none = T("All")
		}
		return Option{Label: none, Icon: o.Icon}
	}
	trig := o.trigger(sel.Trigger, open.Get).Label(o.Label).OnChange(changed)
	trig.Children(func() {
		ui.DynamicOn(func() Option { c := at(); return Option{Icon: c.Icon, Logo: c.Logo, Dot: c.Dot} }, func(mark Option) {
			if mark.Dot.IsSet() {
				Dot(mark.Dot, 7)
			}
			if mark.Icon != "" {
				Icon(mark.Icon, 13).Style(style.TextColor(tokens.Text3))
			}
			if mark.Logo != "" {
				Logo(mark.Logo, "", 14)
			}
		})
		if o.Label != "" {
			ui.Text(o.Label).Style(style.TextColor(tokens.Text3), style.SingleLine(true))
		}
		if !o.IconOnly {
			t := ui.Text(func() string {
				if o.Text != "" {
					return o.Text
				}
				return at().Label
			}).Style(style.TextColor(tokens.Text), style.SingleLine(true), style.Shrink(1))
			if o.Field {
				t.Style(style.Grow(1), style.MinWidth(0))
			}
		}
		ui.DynamicOn(func() [2]string { return at().Tags }, optionTags)
		Icon("chevron.down", 12).Style(style.TextColor(tokens.Text3))
	})
	sel.Popup(func(panel ui.Element) {
		MenuGlass(panel).Style(listPanel)
		ui.For(options, func(opt Option) string { return opt.Value }, func(opt Option) {
			on := func() bool { return get() == opt.Value }
			sel.Item(opt.Value).Disabled(opt.Off).Style(listRow, style.When(on, style.FontWeight(600))).Children(func() {
				ui.Box().Style(style.Width(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.TextColor(tokens.AccentInk)).Children(func() {
					ui.Show(on, func() { Icon("check", 13) })
				})
				optionBody(opt)
			})
		})
	}, listPlace)
	return trig
}

// optionBody is an option in a list: its logo, icon, label and hint.
func optionBody(opt Option) {
	if opt.Dot.IsSet() {
		Dot(opt.Dot, 7)
	}
	if opt.Logo != "" {
		Logo(opt.Logo, opt.Label, 16)
	}
	if opt.Icon != "" {
		Icon(opt.Icon, 13)
	}
	label := ui.Text(opt.Label).Style(style.SingleLine(true))
	if opt.Off {
		label.Style(style.TextColor(tokens.Text3))
	}
	optionTags(opt.Tags)
	if opt.Hint != "" {
		Faint(opt.Hint).Style(style.SingleLine(true), style.FontWeight(400))
	}
}

func optionTags(tags [2]string) {
	for _, t := range tags {
		if t != "" {
			Chip("", t)
		}
	}
}

// Toggle is the pages' switch (ui.tsx's Toggle): 34 × 20, the accent when
// on. set runs as it is flipped (nil: on is a *ui.Signal[bool], which it
// sets).
func Toggle[V ui.BoolValue](on V, set func(bool)) ui.Element {
	sig, changed := controlled(on, BoolOf(on), set)
	move := ui.Animate(&ui.Transition{Pose: true, Colors: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}})
	sw := ui.SwitchBase(sig).Style(style.Width(34), style.Height(20), style.Radius(10), style.Padding(2), style.NoShrink(true),
		style.Background(tokens.BtnBorder), style.Checked(style.Background(tokens.Accent)), move)
	return sw.OnChange(changed).Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16), style.Radius(8), style.Background(white),
			style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, .2)}), move, style.When(sig, style.X(14), style.Background(tokens.AccentFG)))
	})
}

// Badge is a count that needs a look: approvals waiting (.badge), white
// on the badge orange. size is its height (18 in the sidebar, 16 in the
// tree, 15 on the rail). n is an int, or a function, signal or memo of it.
func Badge(n any, size float32) ui.Element {
	fs := float32(FSXs)
	if size < 17 {
		fs = FS2xs
	}
	return ui.Row().Style(style.Height(size), style.MinWidth(size), style.Padding(0, (size-8)/2), style.Radius(size/2), style.Background(tokens.Badge), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
		ui.Text(countText(n, true)).Style(style.FontSize(fs), style.FontWeight(600), style.TextColor(white))
	})
}

// Count is a quiet count (.count): how many, needing no look; nothing for
// none. n is as Badge's.
func Count(n any) ui.Element {
	return ui.Text(countText(n, false)).Style(style.FontSize(FSXs), style.TextColor(tokens.Text3), style.NoShrink(true))
}

func countText(n any, zero bool) func() string {
	get := func() int { return 0 }
	switch n := n.(type) {
	case int:
		get = func() int { return n }
	case func() int:
		get = n
	case interface{ Get() int }:
		get = n.Get
	default:
		panic(fmt.Sprintf("nui: %T is no count", n))
	}
	return func() string {
		if v := get(); v != 0 || zero {
			return fmt.Sprint(v)
		}
		return ""
	}
}

// Chip is a small tag (.chip): a faint name and its value.
func Chip[V, W ui.StringValue](name V, value W) ui.Element {
	n, v := StringOf(name), StringOf(value)
	return ui.Row().Style(style.Height(20), style.Padding(0, 7), style.Gap(5), style.Radius(RTag), style.Background(tokens.Well), style.NoShrink(true), style.FontSize(FS2xs), style.FontWeight(500)).Children(func() {
		shownText(n, func() ui.Element { return ui.Text(n).Style(style.TextColor(tokens.Text3), style.SingleLine(true)) })
		shownText(v, func() ui.Element { return ui.Text(v).Style(style.TextColor(tokens.Text2), style.SingleLine(true)) })
	})
}

// ── States ──────────────────────────────────────────────────

// Empty says there is nothing here, and what to do (ui.tsx's Empty);
// more builds what goes under the title (a sentence, a button), or nil.
func Empty[V ui.StringValue](title V, more func()) ui.Element {
	return ui.Column().Style(style.Padding(40, 20), style.Gap(4), style.Align(style.Center)).Children(func() {
		ui.Text(title).Style(style.FontWeight(600), style.TextColor(tokens.Text), style.TextAlign(style.Center))
		if more != nil {
			ui.Column().Style(style.Align(style.Center), style.Gap(8), style.TextColor(tokens.Text2), style.TextAlign(style.Center)).Children(more)
		}
	})
}

// Loading is the placeholder while data loads.
func Loading() ui.Element {
	return ui.Row().Style(style.Padding(40, 20), style.Justify(style.Center), style.Gap(8)).Children(func() {
		ui.Spinner().Style(style.Width(14), style.Height(14))
		ui.Text(T("Loading…")).Style(style.TextColor(tokens.Text3))
	})
}

// pulseEpoch is where every pulse's period starts.
var pulseEpoch = time.Unix(0, 0)

// PulseDot is a round dot of side size in col whose opacity pulses from
// lo to 1 and back every period, as a working agent's dot does. The
// drawing moves it, repainting itself alone.
//
// It steps at pulseFPS, plenty for a slow pulse, rather than at the
// display's rate. While the system asks for less motion (Reduce Motion),
// or its window is not shown (a phone's tab out of sight), the dot stays
// still and asks for no frames.
func PulseDot(size float32, col style.Color, lo float32, period time.Duration) ui.Element {
	ease := ui.Bounce(ui.EaseInOut)
	shown := ViewShown()
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Preferences().ReduceMotion || !shown() {
			p.Fill(r, col, r.W/2)
			return
		}
		t := float32(p.Now().Sub(pulseEpoch)%period) / float32(period)
		p.Fill(r, col.Alpha(lo+(1-lo)*ease(t)), r.W/2)
		p.AnimationFrameRate(pulseFPS)
	})
}

// pulseFPS is how many times a second a working dot steps.
const pulseFPS = 12

// TickText is a line of text that changes with time, as "Working for
// 4 min 42 s" or a code's 9:59: at gives the text at a moment and how long
// until it changes (0: it does not). Each change repaints the line alone,
// and lays it out again only when the text outgrew it. Out of view, or in
// a window out of sight, it asks for nothing; it draws the current text
// when it shows again. at reads signals with Peek, and a line whose start
// changes is made anew (ui.DynamicOn).
func TickText(size float32, col style.Color, font string, at func(now time.Time) (string, time.Duration)) ui.Element {
	c := ui.Current()
	look := style.FontSize(size)
	if font != "" {
		look = style.Of(look, style.Font(font))
	}
	shown := ViewShown()
	text := func(now time.Time) string { s, _ := at(now); return s }
	var el ui.Element
	el = ui.Box().Style(style.MinWidth(0), style.Shrink(1)).Label(text(c.Now())).
		Measure(func(maxW, _ float32) (float32, float32) {
			l := c.ShapeText(text(c.Now()), look, 0)
			return min(l.Width, maxW), l.Height
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			s, next := at(p.Now())
			l := p.ShapeText(s, look, 0)
			if full := el.LayoutBounds().W; l.Width > full+0.5 && r.W >= full-0.5 {
				c.Post(el.Relayout) // wider than the line: lay it out again
			}
			p.Clip(r, 0, func() { p.Text(l, r.X, r.Y+(r.H-l.Height)/2, col) })
			if next > 0 && shown() {
				p.RepaintAfter(next)
			}
		})
	return el
}

// NextSecond is how long from now until a span counted from start
// rounds to its next whole second: when a "12 s" made of now.Sub(start),
// rounded, turns "13 s".
func NextSecond(start, now time.Time) time.Duration {
	d := now.Sub(start) + time.Second/2
	if d < 0 {
		return -d%time.Second + time.Millisecond
	}
	return time.Second - d%time.Second + time.Millisecond
}
