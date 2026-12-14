package nui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The base controls a form is made of, beside widgets.go's Btn, Seg,
// Dropdown and Toggle: text fields, check boxes, the time field, the
// search field, the dropdown choosing several, a label beside its
// control. They know nothing of the workspace: a value comes in by
// pointer and Changed reports the person's change. What a page shows of
// the workspace (states, quotas, paths, the agent tree) is in
// widgets_board.go, widgets_lists.go and widgets_resources.go, and the
// words for numbers and times are in format.go.

// CodeBox is a command or a path to copy (.cmd): monospaced, on the well,
// wrapping anywhere.
func CodeBox(c *ui.Context, text string) ui.Element {
	k := Tok(c)
	return ui.Text(c, text).Font(Mono).FontSize(FSSm).TextColor(k.Text).Background(k.Well).
		Padding(6, 8).Radius(RTab).Selectable()
}

// MonoText is text in the monospaced family (.mono).
func MonoText(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).Font(Mono).TextColor(Tok(c).Text)
}

// TextBox is the pages' text field (.input): 32 high, the field's
// material, the accent's ring when focused. Read Changed and Submitted.
func TextBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k := Tok(c)
	in := ui.TextInput(c, value).Placeholder(placeholder).Label(placeholder).MinHeight(32).Padding(0, 10).
		Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).FontSize(FS).TextColor(k.Text).PlaceholderColor(k.Text3)
	if in.Focused() {
		in.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	return in
}

// TextAreaBox is a text area of the field's material (textarea.input).
func TextAreaBox(c *ui.Context, value *string, placeholder string) ui.Element {
	k := Tok(c)
	in := ui.TextArea(c, value).Placeholder(placeholder).Label(placeholder).Padding(8, 10).
		Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder).FontSize(FSSm).TextColor(k.Text).PlaceholderColor(k.Text3)
	if in.Focused() {
		in.BorderColor(k.Accent).Shadow(0, 0, 0, 3, k.AccentSoft)
	}
	return in
}

// CheckBox is the pages' checkbox: 16 square, the accent when on.
// Changed reports a flip.
func CheckBox(c *ui.Context, on *bool, label string) ui.Element {
	k := Tok(c)
	b := ui.CheckboxBase(c, on).Size(16, 16).Radius(4).Shrink(0).Center().Label(label)
	if *on {
		b.Background(k.Accent)
	} else {
		b.Background(k.FieldBG).Border(1, k.BtnBorder)
	}
	if b.IsDisabled() {
		b.Opacity(.4)
	}
	return b.Children(func() {
		if *on {
			Icon(c, "check", 12).TextColor(k.AccentFG)
		}
	})
}

// TimeBox is a time of day typed as 24 hours ("03:00"), whatever the
// system's regional hour cycle: ui.TimeInput follows the system's, not the
// app's language, and showed "3:00 AM" in the Chinese UI. It keeps the
// date and location of *tm; Changed reports a new time.
func TimeBox(c *ui.Context, tm *time.Time, label string) ui.Element {
	box := ui.Row(c)
	text := ui.Local(box, "text", func() string { return tm.Format("15:04") })
	var in ui.Element
	box.Children(func() {
		in = TextBox(c, text, "00:00").Label(label).Font(Mono).Width(76)
		if !in.Focused() && *text != tm.Format("15:04") {
			*text = tm.Format("15:04")
		}
		if in.Changed() {
			if h, m, ok := parseClock(*text); ok && (h != tm.Hour() || m != tm.Minute()) {
				y, mo, d := tm.Date()
				*tm = time.Date(y, mo, d, h, m, 0, 0, tm.Location())
				box.SetChanged()
			}
		}
	})
	return box
}

// parseClock reads "3", "03", "3:05", "03:05", "0305" or "3.05".
func parseClock(s string) (h, m int, ok bool) {
	s = strings.TrimSpace(strings.NewReplacer("：", ":", ".", ":").Replace(s))
	hs, ms, colon := strings.Cut(s, ":")
	if !colon && len(s) > 2 {
		hs, ms = s[:len(s)-2], s[len(s)-2:]
	}
	var err error
	if h, err = strconv.Atoi(hs); err != nil || h < 0 || h > 23 {
		return 0, 0, false
	}
	if ms != "" {
		if m, err = strconv.Atoi(ms); err != nil || m < 0 || m > 59 {
			return 0, 0, false
		}
	}
	return h, m, true
}

// SearchField is the pages' search field (.field with a magnifier): an
// input in a well, with a clear button while it holds text.
func SearchField(c *ui.Context, q *string, placeholder string) ui.Element {
	k := Tok(c)
	f := ui.Row(c).Height(32).Padding(0, 4, 0, 10).Gap(6).Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder)
	f.Children(func() {
		Icon(c, "magnifyingglass", 14).TextColor(k.Text3)
		ui.TextInput(c, q).Placeholder(placeholder).Grow(1).Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).Label(placeholder)
		if *q != "" {
			if IconBtn(c, "xmark", T("Clear"), 11).Clicked() {
				*q = ""
			}
		}
	})
	return f
}

// SquareCheck is a square check of the pages (input type=checkbox).
func SquareCheck(c *ui.Context, on *bool, label string) ui.Element {
	k := Tok(c)
	b := ui.CheckboxBase(c, on).Size(16, 16).Radius(4).Shrink(0).Center().Label(label)
	if *on {
		b.Background(k.Accent).TextColor(k.AccentFG)
	} else {
		b.Background(k.FieldBG).Border(1.5, k.BtnBorder)
	}
	return b.Children(func() {
		if *on {
			Icon(c, "check", 12)
		}
	})
}

// MultiDropdown is a Dropdown choosing several (dropdown.tsx multi): the
// button says the placeholder while none is chosen, the one chosen, or
// "3 selected", in the accent once any is; the menu has a box at each
// option and a Clear at its foot. Changed reports a change of *values.
func MultiDropdown(c *ui.Context, values *[]string, options []Option, placeholder string, o DropdownOpts) ui.Element {
	k := Tok(c)
	var names []string
	for _, v := range *values {
		name := v
		for _, opt := range options {
			if opt.Value == v {
				name = opt.Label
			}
		}
		names = append(names, name)
	}
	text := placeholder
	switch len(names) {
	case 0:
	case 1:
		text = names[0]
	default:
		text = T("{0} selected", len(names))
	}
	h, fs := float32(32), float32(FS)
	if o.Small {
		h, fs = 28, FSSm
	}
	b := Frost(c, ui.ButtonBase(c).Height(h).Padding(0, 8, 0, 12).Gap(6).Radius(RBtn).Shrink(0).MaxWidth(240))
	if o.Width > 0 {
		b.Width(o.Width)
	}
	if o.Field {
		b.Background(k.FieldBG).BorderColor(k.FieldBorder).MaxWidth(1e5).Shrink(1).MinWidth(0).Justify(ui.Start)
	}
	open := ui.Local(b, "open", func() bool { return false })
	set := len(names) > 0
	if *open || set {
		b.BorderColor(k.AccentLine)
	}
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	tip := placeholder
	if len(names) > 1 {
		tip = strings.Join(names, ", ")
	}
	b.Label(placeholder).Tooltip(tip).Children(func() {
		if o.Icon != "" {
			Icon(c, o.Icon, 13).TextColor(k.Text3)
		}
		if o.Label != "" {
			ui.Text(c, o.Label).FontSize(fs).TextColor(k.Text3).SingleLine()
		}
		t := ui.Text(c, text).FontSize(fs).SingleLine().Shrink(1)
		if o.Field {
			t.Grow(1).MinWidth(0)
		}
		if set {
			t.TextColor(k.AccentInk).FontWeight(600)
		} else {
			t.TextColor(k.Text)
		}
		Icon(c, "chevron.down", 12).TextColor(k.Text3)
	})
	if b.Clicked() {
		*open = !*open
	}
	changed := false
	ui.PopoverBase(c, b, open, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(6).Gap(1).MinWidth(200).MaxWidth(360).MaxHeight(420)
		MenuGlass(c, panel)
		Scroll(c).Shrink(1).Gap(1).Children(func() {
			for _, opt := range options {
				on := slices.Contains(*values, opt.Value)
				it := ui.ButtonBase(c.Key(opt.Value)).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(RBtn).Justify(ui.Start).Label(opt.Label)
				if it.Hovered() {
					it.Background(k.Hover)
				}
				it.Children(func() {
					box := ui.Box(c).Size(16, 16).Radius(4).Center().Shrink(0)
					if on {
						box.Background(k.Accent).TextColor(k.AccentFG).Children(func() { Icon(c, "check", 11) })
					} else {
						box.Border(1.5, k.Text3)
					}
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
				})
				if it.Clicked() {
					v := opt.Value
					if on {
						var next []string
						for _, x := range *values {
							if x != v {
								next = append(next, x)
							}
						}
						*values = next
					} else {
						*values = append(append([]string(nil), *values...), v)
					}
					changed = true
				}
			}
		})
		if len(*values) > 0 {
			ui.Row(c).Padding(6, 2, 0, 2).Margin(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
				if Btn(c, T("Clear"), "", BtnDefault, BtnXs).Clicked() {
					*values = nil
					changed = true
				}
			})
		}
	})
	if changed {
		b.SetChanged()
	}
	return b
}

// StepLabel is a numbered step's title (.label.nt-step): the number in
// an accent disc, then the label.
func StepLabel(c *ui.Context, n int, label string) ui.Element {
	k := Tok(c)
	return ui.Row(c).Gap(7).Children(func() {
		ui.Box(c).Size(17, 17).Radius(8.5).Background(k.AccentSoft).Center().Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprint(n)).FontSize(FS2xs).FontWeight(600).TextColor(k.AccentInk)
		})
		SectLabel(c, label)
	})
}

// FieldRow is a label beside its control (.nt-field): the label in a
// column 88 wide, the control after it.
func FieldRow(c *ui.Context, label string, control func()) ui.Element {
	// The label stays level with the first line of controls, however
	// many lines they wrap to (it stood centred between two).
	return ui.Row(c).Gap(10).MinHeight(30).AlignItems(ui.Start).Children(func() {
		ui.Row(c).Width(88).Shrink(0).MinHeight(32).AlignItems(ui.Center).Children(func() {
			SectLabel(c, label)
		})
		ui.Row(c).Grow(1).MinWidth(0).Gap(8).Wrap().AlignItems(ui.Center).Children(control)
	})
}

// Well is a sunken box (.well, .nt-mini-box): the well's color, rounded.
func Well(c *ui.Context) ui.Element {
	return ui.Column(c).Background(Tok(c).Well).Radius(RTile)
}
