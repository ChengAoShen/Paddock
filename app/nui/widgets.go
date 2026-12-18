package nui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// The shared pieces of the pages, the native counterparts of ui.tsx,
// dropdown.tsx and the classes of styles.css. Each returns its element so
// that a call after it can adjust it (`nui.Card(c).Padding(14, 16)`), and
// takes values by pointer where the user changes them, as MyGo's own
// widgets do (`nui.Toggle(c, &on).Changed()`).

// ── Materials ───────────────────────────────────────────────

// Glass styles e as theme.css's .glass: the translucent material of the
// top bar, the sidebar and the stage's panels, with its hairline rim, the
// light along its top edge and its soft shadow. Give it a Radius.
func Glass(c *ui.Context, e ui.Element) ui.Element {
	k := Tok(c)
	return e.Background(k.GlassBG).Border(1, k.GlassBorder).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Shadow(0, 8, 32, 0, k.GlassShadow)
}

// Frost styles e as theme.css's .frost: cards, segmented tracks, the
// glass buttons of the top bar.
func Frost(c *ui.Context, e ui.Element) ui.Element {
	k := Tok(c)
	return e.Background(k.FrostBG).Border(1, k.FrostBorder)
}

// Panel is a glass panel of the stage (.panel.glass): a column clipped to
// its rounded corners. Pages that lay out their own stage (PageDef
// OwnStage) build theirs with it.
func Panel(c *ui.Context) ui.Element {
	return Glass(c, ui.Column(c).Radius(RPanel).Clip().MinHeight(0).MinWidth(0))
}

// Card is the mockups' chip material (.card): frost, a hairline rim,
// rounded 14. A column; pad it yourself or use CardList for rows.
func Card(c *ui.Context) ui.Element {
	return Frost(c, ui.Column(c).Radius(RCard).Clip())
}

// CardList is a card of rows divided by hairlines (.card.list): settings
// rows, lists of items.
func CardList(c *ui.Context, rows func()) ui.Element {
	return Card(c).Dividers(1, Tok(c).Hairline).Children(rows)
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
func PageColumn(c *ui.Context, bottom float32) ui.Element {
	return ui.Column(c).Padding(PageTop, PageSide, bottom, PageSide)
}

// A layout that follows its own width (a grid's columns, a diagram's
// room) knows that width only from the frame before: the first frame of a
// page drew a guess and the next one jumped to the real layout. Room
// gives the width at once: what the element measured last frame; else
// what it measured the last time this page was open at this window and
// sidebar width; else the page's own content width, less inset (how much
// narrower than the page's content the element is: a card's padding).
var room struct {
	page    float32 // the content width of the page being built
	window  float32 // the window's width
	windowH float32 // and its height (0 for a page built without the frame)
	state   string  // the page, the window's width and the sidebar's
	seen    map[string]float32
}

// setRoom is the frame's: the page about to be built, and its content
// width.
func setRoom(head string, window, content float32) {
	room.page, room.window, room.windowH = content, window, 0
	room.state = fmt.Sprintf("%s|%.0f|%.0f", head, window, content)
	if room.seen == nil {
		room.seen = map[string]float32{}
	}
}

// Room is e's width for laying out its children: see room. key names e
// among the page's elements.
func Room(e ui.Element, key string, inset float32) float32 {
	k := room.state + "|" + key
	if room.seen == nil { // a page built without the frame (a phone's tab, a test)
		room.seen = map[string]float32{}
	}
	if w := e.LayoutBounds().W; w > 0 {
		room.seen[k] = w
		return w
	}
	if w, ok := room.seen[k]; ok {
		return w
	}
	return max(0, room.page-inset)
}

// WindowRoom is the width of the window the page is built in (0 for a
// page built without the frame).
func WindowRoom() float32 { return room.window }

// WindowHeight is the height of the window the page is built in (0 for a
// page built without the frame, and for a phone's tab).
func WindowHeight() float32 { return room.windowH }

// PageRoom is the content width of the page being built.
func PageRoom() float32 { return room.page }

// PageHead is a page's title (.pagehead h1), with a line under it and
// controls at its end (trailing may be nil).
func PageHead(c *ui.Context, title, sub string, trailing func()) ui.Element {
	var line func()
	if sub != "" {
		line = func() { ui.Text(c, sub).TextColor(Tok(c).Text2) }
	}
	return PageHeadBy(c, title, line, trailing)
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

// PageHeadBy is PageHead whose line under the title the page builds (sub,
// nil for none), for a line of several pieces. The title stays at the top
// of the head however tall trailing is. Trailing sits on the title's row,
// centred on the title (a part taller than the title and the room around
// it hangs from the head's top), and under the title only where the two
// would not fit side by side.
func PageHeadBy(c *ui.Context, title string, sub, trailing func()) ui.Element {
	return pageHead(c, title, "", sub, trailing)
}

// PageHeadTip is PageHead whose explanation is the title's hover tip, not
// a grey line under it (SPEC §11.3): the line is only for facts.
func PageHeadTip(c *ui.Context, title, tip string, trailing func()) ui.Element {
	return pageHead(c, title, tip, nil, trailing)
}

func pageHead(c *ui.Context, title, tip string, sub, trailing func()) ui.Element {
	k := Tok(c)
	// The title keeps room for a line of its own: where the trailing part
	// leaves it less, that part goes under it (Subscriptions' figures
	// stood the title up one character a line in a narrow window).
	return ui.Row(c).Wrap().AlignItems(ui.Start).Gap(16).Margin(4, 0, PageGap, 0).Children(func() {
		ui.Column(c).Grow(1).MinWidth(headTitleMin).Gap(4).AlignSelf(ui.Start).Children(func() {
			t := ui.Text(c, title).FontSize(FSH1).Bold().LetterSpacing(-0.24).TextColor(k.Text).AlignSelf(ui.Start)
			if tip != "" {
				t.Tooltip(tip)
			}
			if sub != nil {
				sub()
			}
		})
		if trailing != nil {
			ui.Row(c).MinHeight(headTitleH + 2*headAround).MarginTop(-headAround).AlignItems(ui.Center).Gap(8).Children(trailing)
		}
	})
}

// GroupHead is the title over a card of settings (.ghead).
func GroupHead(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(FSSm).FontWeight(500).TextColor(Tok(c).Text2).Padding(16, 4, 6, 4)
}

// SectLabel is a small capital-like label (.sectlabel, .label).
func SectLabel(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(FSXs).FontWeight(600).LetterSpacing(0.44).TextColor(Tok(c).Text3)
}

// Faint is secondary small text (.faint.tiny), as a row's subtitle.
func Faint(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(FSXs).TextColor(Tok(c).Text3)
}

// Muted is text in the second label color (.muted).
func Muted(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).TextColor(Tok(c).Text2)
}

// ErrorText is an error said in red (.err-item): a raw one in plain words
// (PlainError), the raw text in its tooltip.
func ErrorText(c *ui.Context, s string) ui.Element {
	k := Tok(c)
	plain, raw := PlainError(s)
	t := ui.Text(c, plain).FontSize(FSSm).TextColor(k.RedFG).Padding(8, 12).Radius(RBtn).Background(k.RedBG)
	if raw != "" {
		t.Tooltip(raw)
	}
	return t
}

// ── Rows ────────────────────────────────────────────────────

// SettingRow is a row of a settings card (settings.tsx's Row): a title,
// a faint line under it, and the control at the end.
func SettingRow(c *ui.Context, title, sub string, control func()) ui.Element {
	return SettingRowTip(c, title, sub, "", control)
}

// SettingRowTip is SettingRow whose title has an ⓘ with tip: what the
// setting means, where a grey line would only explain it (SPEC §11.3); a
// hover tip on a computer, a sheet from a tap on a phone (Info).
func SettingRowTip(c *ui.Context, title, sub, tip string, control func()) ui.Element {
	k := Tok(c)
	return ui.Row(c).MinHeight(52).Padding(8, 14).Gap(10).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if tip != "" {
				ui.Row(c).Gap(2).AlignItems(ui.Center).MinWidth(0).Children(func() {
					ui.Text(c, title).TextColor(k.Text).Shrink(1).MinWidth(0).Tooltip(tip)
					Info(c, title, tip)
				})
			} else {
				ui.Text(c, title).TextColor(k.Text)
			}
			if sub != "" {
				Faint(c, sub)
			}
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
	BtnDanger
)

// BtnSize is a button's height: 32 (default), 28 (.sm), 24 (.xs).
type BtnSize int

const (
	BtnMd BtnSize = iota
	BtnSm
	BtnXs
)

// inspectButton is used by the headless geometry test to read the rectangles
// of visual children, which are folded into the button's accessibility node.
var inspectButton func(label string, button, icon, text ui.Element)

// Btn is a button of the pages. icon names an icon before the label (""
// for none). Read Clicked, or give OnClick; Disabled dims it.
//
//	if nui.Btn(c, nui.T("Retry"), "", nui.BtnDefault, nui.BtnSm).Clicked() { … }
func Btn(c *ui.Context, label, icon string, kind BtnKind, size BtnSize) ui.Element {
	k := Tok(c)
	h, px, fs := float32(32), float32(12), float32(FSSm)
	switch size {
	case BtnSm:
		h, px = 28, 10
	case BtnXs:
		h, px, fs = 24, 8, FSXs
	}
	b := ui.ButtonBase(c).Height(h).Padding(0, px).Gap(6).Radius(RBtn).Shrink(0)
	fg := k.Text
	switch kind {
	case BtnPrimary:
		b.Background(k.Accent)
		fg = k.AccentFG
	case BtnGhost:
		if b.Hovered() {
			b.Background(k.Hover)
		}
	default:
		b.Background(k.BtnBG).Border(1, k.BtnBorder)
		if kind == BtnDanger {
			fg = k.RedFG
		}
	}
	if b.Hovered() && kind != BtnGhost {
		b.Opacity(0.92)
	}
	b.TextColor(fg).Label(label)
	return b.Children(func() {
		var glyph, t ui.Element
		if icon != "" {
			glyph = Icon(c, icon, 12)
		}
		if label != "" {
			t = ui.Text(c, label).FontSize(fs).SingleLine()
			if kind == BtnPrimary {
				t.FontWeight(600)
			} else {
				t.FontWeight(500)
			}
		}
		if inspectButton != nil {
			inspectButton(label, b, glyph, t)
		}
	})
}

// IconBtn is a square button showing an icon (.iconbtn): label names it
// for the tooltip and assistive technology.
func IconBtn(c *ui.Context, icon, label string, size float32) ui.Element {
	k := Tok(c)
	b := ui.ButtonBase(c).Size(size+14, size+14).Radius(RBtn).Center().TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	return b.Children(func() {
		glyph := Icon(c, icon, size)
		if inspectButton != nil {
			inspectButton(label, b, glyph, ui.Element{})
		}
	})
}

// ── Choices ─────────────────────────────────────────────────

// Option is a choice of a Seg or a Dropdown: its value and its label
// (already translated); Icon names an icon, Logo a vendor logo key.
type Option struct {
	Value, Label string
	Icon, Logo   string
	Hint         string // a faint line after the label in a dropdown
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
// options; *value is the chosen option's Value. Changed reports a choice.
//
//	if nui.Seg(c, &s.Theme, nui.Opts("system", nui.T("System"), "light", nui.T("Light"))).Changed() { save() }
func Seg(c *ui.Context, value *string, options []Option) ui.Element {
	return seg(c, value, options, false)
}

// SegFull is Seg across the whole width of its column, its segments
// sharing it equally (a phone's view switches, SPEC §3, §5).
func SegFull(c *ui.Context, value *string, options []Option) ui.Element {
	return seg(c, value, options, true)
}

func seg(c *ui.Context, value *string, options []Option, full bool) ui.Element {
	k := Tok(c)
	idx := -1
	for i, o := range options {
		if o.Value == *value {
			idx = i
		}
	}
	at := idx
	seg := ui.SegmentedBase(c, &at, len(options))
	if full {
		seg.Track.AlignSelf(ui.Stretch).FillWidth()
	}
	Frost(c, seg.Track.Padding(3).Gap(2).Radius(10).Shrink(0)).Children(func() {
		for i, o := range options {
			s := seg.Segment(i).Height(26).Padding(0, 12).Gap(5).AlignItems(ui.Center).Radius(RTab).Label(o.Label)
			if full {
				s.Grow(1).Basis(0).MinWidth(0).Padding(0, 4).Justify(ui.Center)
			}
			on := i == at
			if on {
				s.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow)
			} else if s.Hovered() {
				s.Background(k.Hover)
			}
			s.Children(func() {
				if o.Icon != "" {
					Icon(c, o.Icon, 13)
				}
				t := ui.Text(c, o.Label).FontSize(FSSm).SingleLine()
				if full {
					t.Shrink(1).MinWidth(0)
				}
				if on {
					t.FontWeight(600).TextColor(k.Text)
				} else {
					t.TextColor(k.Text2)
				}
			})
		}
	})
	if at != idx && at >= 0 && at < len(options) {
		*value = options[at].Value
		seg.Track.SetChanged()
	}
	return seg.Track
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

// Dropdown is the one menu for choosing from a list (dropdown.tsx): a
// frost button with the choice and a chevron, opening a glass menu of the
// options with a check at the chosen one. *value is the chosen Value;
// Changed reports a choice. Segments (Seg) are for two to four short
// options; anything longer, or any list from data, is a Dropdown.
func Dropdown(c *ui.Context, value *string, options []Option, o DropdownOpts) ui.Element {
	k := Tok(c)
	text, logo, icon := o.Placeholder, "", o.Icon
	if text == "" {
		text = T("All")
	}
	for _, opt := range options {
		if opt.Value == *value {
			text, logo = opt.Label, opt.Logo
			if opt.Icon != "" {
				icon = opt.Icon
			}
		}
	}
	h, fs := float32(32), float32(FS)
	if o.Small {
		h, fs = 28, FSSm
	}
	chosen := *value
	sel := ui.SelectBase(c, &chosen)
	trig := Frost(c, sel.Trigger.Height(h).Padding(0, 10, 0, 12).Gap(6).Radius(RBtn).Shrink(0).MaxWidth(240))
	if o.Width > 0 {
		trig.Width(o.Width)
	}
	if o.Field {
		trig.Background(k.FieldBG).BorderColor(k.FieldBorder).MaxWidth(1e5).Shrink(1).MinWidth(0)
	}
	if sel.Open() {
		trig.BorderColor(k.AccentLine)
	} else if trig.Hovered() {
		trig.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	trig.Label(o.Label).Children(func() {
		if icon != "" {
			Icon(c, icon, 13).TextColor(k.Text3)
		}
		if logo != "" {
			Logo(c, logo, "", 14)
		}
		if o.Label != "" {
			ui.Text(c, o.Label).FontSize(fs).TextColor(k.Text3).SingleLine()
		}
		if o.Text != "" {
			text = o.Text
		}
		t := ui.Text(c, text).FontSize(fs).TextColor(k.Text).SingleLine().Shrink(1).Hidden(o.IconOnly)
		if o.Field {
			t.Grow(1).MinWidth(0)
		}
		Icon(c, "chevron.down", 12).TextColor(k.Text3)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(6).Gap(1).MinWidth(160).MaxWidth(360).MaxHeight(420)
		MenuGlass(c, panel)
		Scroll(c).Shrink(1).Children(func() {
			for _, opt := range options {
				it := sel.Item(opt.Value).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(RBtn)
				if it.Highlighted() {
					it.Background(k.Hover)
				}
				on := opt.Value == *value
				it.Children(func() {
					ui.Box(c).Width(16).Shrink(0).Center().TextColor(k.AccentInk).Children(func() {
						if on {
							Icon(c, "check", 13)
						}
					})
					if opt.Logo != "" {
						Logo(c, opt.Logo, opt.Label, 16)
					}
					if opt.Icon != "" {
						Icon(c, opt.Icon, 13)
					}
					t := ui.Text(c, opt.Label).FontSize(FS).TextColor(k.Text).SingleLine()
					if on {
						t.FontWeight(600)
					}
					if opt.Hint != "" {
						Faint(c, opt.Hint).SingleLine()
					}
				})
			}
		})
	})
	if chosen != *value {
		*value = chosen
		sel.Trigger.SetChanged()
	}
	return sel.Trigger
}

// Toggle is the pages' switch (ui.tsx's Toggle): 34 × 20, the accent when
// on. Changed reports a flip.
func Toggle(c *ui.Context, on *bool) ui.Element {
	k := Tok(c)
	sw := ui.SwitchBase(c, on).Size(34, 20).Radius(10).Padding(2).Shrink(0)
	track := k.BtnBorder
	if *on {
		track = k.Accent
	}
	knob := ui.RGB(255, 255, 255)
	if *on {
		knob = k.AccentFG
	}
	x := sw.Animate("knob", b2f(*on), 150*time.Millisecond)
	return sw.Background(track).Children(func() {
		ui.Box(c).Size(16, 16).Radius(8).Background(knob).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .2)).MarginLeft(x * 14)
	})
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// Badge is a count that needs a look: approvals waiting (.badge), white
// on the badge orange. size is its height (18 in the sidebar, 16 in the
// tree, 15 on the rail).
func Badge(c *ui.Context, n int, size float32) ui.Element {
	fs := float32(FSXs)
	if size < 17 {
		fs = FS2xs
	}
	return ui.Row(c).Height(size).MinWidth(size).Padding(0, (size-8)/2).Radius(size / 2).Background(Tok(c).Badge).
		Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, fmt.Sprint(n)).FontSize(fs).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
	})
}

// Count is a quiet count (.count): how many, needing no look.
func Count(c *ui.Context, n int) ui.Element {
	s := ""
	if n > 0 {
		s = fmt.Sprint(n)
	}
	return ui.Text(c, s).FontSize(FSXs).TextColor(Tok(c).Text3).Shrink(0)
}

// Chip is a small tag (.chip): a faint name and its value.
func Chip(c *ui.Context, name, value string) ui.Element {
	k := Tok(c)
	return ui.Row(c).Height(20).Padding(0, 7).Gap(5).Radius(RTag).Background(k.Well).Shrink(0).Children(func() {
		if name != "" {
			ui.Text(c, name).FontSize(FS2xs).FontWeight(500).TextColor(k.Text3).SingleLine()
		}
		if value != "" {
			ui.Text(c, value).FontSize(FS2xs).FontWeight(500).TextColor(k.Text2).SingleLine()
		}
	})
}

// ── States ──────────────────────────────────────────────────

// Empty says there is nothing here, and what to do (ui.tsx's Empty);
// more builds what goes under the title (a sentence, a button), or nil.
func Empty(c *ui.Context, title string, more func()) ui.Element {
	k := Tok(c)
	return ui.Column(c).Padding(40, 20).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontWeight(600).TextColor(k.Text).TextAlign(ui.Center)
		if more != nil {
			ui.Column(c).AlignItems(ui.Center).Gap(8).TextColor(k.Text2).TextAlign(ui.Center).Children(more)
		}
	})
}

// Loading is the placeholder while data loads.
func Loading(c *ui.Context) ui.Element {
	return ui.Row(c).Padding(40, 20).Justify(ui.Center).Gap(8).Children(func() {
		ui.Spinner(c).Size(14, 14)
		ui.Text(c, T("Loading…")).TextColor(Tok(c).Text3)
	})
}

// pulseEpoch is where every pulse's period starts.
var pulseEpoch = time.Now()

// PulseDot is a round dot of side size in col whose opacity pulses from
// lo to 1 and back every period, as a working agent's dot does. It moves
// as a drawing (Painter.AnimationFrameRate), not as the view: an
// Element.Loop keeps the window building its whole view at each of the
// display's refreshes for as long as the dot shows, which made typing in
// a working conversation wait on those builds.
//
// It steps at pulseFPS, plenty for a slow pulse, rather than at the
// display's rate. While the system asks for less motion (Reduce Motion),
// or its window is not shown (a phone's tab out of sight), the dot stays
// still and asks for no frames.
func PulseDot(c *ui.Context, size float32, col ui.Color, lo float32, period time.Duration) ui.Element {
	ease := ui.Bounce(ui.EaseInOut)
	shown := ViewShown()
	return ui.Box(c).Size(size, size).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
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
// 4 min 42 s" or a code's 9:59: the drawing changes it, not the view. at
// gives the text at a moment and how long until it changes (0: it does
// not). The view builds the line once, at the text's width then; each
// change repaints it alone. A text that grows wider than the line builds
// the view again, so the line takes its new width. Out of view, or in a
// window out of sight, it asks for nothing; it draws the current text
// when it shows again.
//
// The text is the element's label, as of the build.
func TickText(c *ui.Context, size float32, col ui.Color, font string, at func(now time.Time) (string, time.Duration)) ui.Element {
	s, _ := at(c.Now())
	w, h := c.MeasureText(0, ui.Span{Text: s, Size: size, Font: font})
	shown := ViewShown()
	return ui.Box(c).Width(w).Height(h).MinWidth(0).Shrink(1).Label(s).Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		s, next := at(now)
		f := ui.Font{Family: font, Size: size}
		if f.Family == "" {
			f.Family = p.Theme().Font
		}
		gs := ui.Shape(s, f)
		gw := float32(0)
		for _, g := range gs {
			gw = max(gw, g.X+g.Advance)
		}
		if gw > w+0.5 {
			c.Invalidate() // wider than the line: lay it out again
		}
		m := f.Metrics()
		y := r.Y + (r.H-(m.Ascent+m.Descent))/2 + m.Ascent
		p.Clip(r, 0, func() { p.Glyphs(gs, r.X, y, col) })
		if next > 0 && shown() {
			p.After(next)
		}
	})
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
